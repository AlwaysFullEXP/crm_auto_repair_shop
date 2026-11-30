package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/mattn/go-sqlite3"
)

const maxBackupSize = 256 << 20

// These definitions were used before inventory_parts. Their presence depends
// on which releases the database has seen, and their rows travel with it.
const legacyStockTable = `CREATE TABLE stock_moves (
 request_id TEXT PRIMARY KEY NOT NULL,
 part_id INTEGER NOT NULL REFERENCES parts(id),
 order_id INTEGER REFERENCES orders(id),
 quantity INTEGER NOT NULL,
 created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((order_id IS NULL AND quantity > 0) OR (order_id IS NOT NULL AND quantity < 0))
)`

const legacyStockIndex = `CREATE INDEX stock_moves_part ON stock_moves(part_id, order_id)`

func copySQLite(ctx context.Context, destination, source *sql.DB) error {
	src, err := source.Conn(ctx)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := destination.Conn(ctx)
	if err != nil {
		return err
	}
	defer dst.Close()

	return src.Raw(func(sourceDriver any) error {
		return dst.Raw(func(destinationDriver any) error {
			backup, err := destinationDriver.(*sqlite3.SQLiteConn).Backup(
				"main", sourceDriver.(*sqlite3.SQLiteConn), "main")
			if err != nil {
				return err
			}
			defer func() {
				if backup != nil {
					backup.Finish()
				}
			}()
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				done, err := backup.Step(-1)
				if err != nil {
					return err
				}
				if done {
					err := backup.Finish()
					backup = nil
					return err
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(25 * time.Millisecond):
				}
			}
		})
	})
}

func backupSignature(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT sql FROM sqlite_schema WHERE sql IS NOT NULL ORDER BY type, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var definitions []string
	for rows.Next() {
		var definition string
		if err := rows.Scan(&definition); err != nil {
			return nil, err
		}
		if definition == legacyStockTable || definition == legacyStockIndex {
			continue
		}
		definitions = append(definitions, definition)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	migrations, err := db.QueryContext(ctx, "SELECT name FROM migrations ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer migrations.Close()
	for migrations.Next() {
		var name string
		if err := migrations.Scan(&name); err != nil {
			return nil, err
		}
		definitions = append(definitions, "migration: "+name)
	}
	return definitions, migrations.Err()
}

func validateBackup(ctx context.Context, db *sql.DB, expected []string) error {
	if _, err := db.ExecContext(ctx, "PRAGMA trusted_schema = OFF"); err != nil {
		return err
	}
	// The upload is still isolated. Only allow ordinary tables and indexes before
	// applying migrations, then compare the resulting schema with the live CRM.
	var coreTables int
	var unsupportedObjects bool
	err := db.QueryRowContext(ctx, `SELECT
		count(CASE WHEN type = 'table' AND name IN ('customers', 'orders', 'order_items', 'migrations') THEN 1 END),
		COALESCE(max(type NOT IN ('table', 'index') OR (type = 'table' AND sql NOT LIKE 'CREATE TABLE %')), 0)
		FROM sqlite_schema`).Scan(&coreTables, &unsupportedObjects)
	if err != nil {
		return err
	}
	if coreTables != 4 || unsupportedObjects {
		return errors.New("backup is not an ordinary CRM database")
	}
	if err := (&store{db: db}).initializeSchema(); err != nil {
		return err
	}
	actual, err := backupSignature(ctx, db)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, expected) {
		return errors.New("backup schema differs from the current database")
	}
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return fmt.Errorf("backup integrity: %s", integrity)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("backup has broken foreign keys")
	}
	return rows.Err()
}

func (s *store) backups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		s.downloadBackup(w, r)
	case http.MethodPost:
		s.restoreBackup(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
	}
}

func (s *store) downloadBackup(w http.ResponseWriter, r *http.Request) {
	file, err := os.CreateTemp("", "shop-backup-*.sqlite3")
	if err != nil {
		internalError(w, err)
		return
	}
	path := file.Name()
	defer os.Remove(path)
	defer file.Close()
	snapshotURL := url.URL{Scheme: "file", Path: path}
	snapshot, err := sql.Open("sqlite3", snapshotURL.String())
	if err != nil {
		internalError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	err = copySQLite(ctx, snapshot, s.db)
	closeErr := snapshot.Close()
	if err != nil {
		internalError(w, err)
		return
	}
	if closeErr != nil {
		internalError(w, closeErr)
		return
	}
	info, err := file.Stat()
	if err != nil {
		internalError(w, err)
		return
	}
	name := "shop-backup-" + time.Now().Format("2006-01-02_15-04-05") + ".sqlite3"
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, time.Time{}, io.NewSectionReader(file, 0, info.Size()))
}

func (s *store) restoreBackup(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		fail(w, http.StatusUnsupportedMediaType, "Загрузите файл резервной копии SQLite.")
		return
	}
	if r.ContentLength > maxBackupSize {
		fail(w, http.StatusRequestEntityTooLarge, "Размер резервной копии превышает 256 МБ.")
		return
	}
	dir, err := os.MkdirTemp("", "shop-restore-*")
	if err != nil {
		internalError(w, err)
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "shop.sqlite3")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		internalError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupSize)
	_, err = io.Copy(file, r.Body)
	closeErr := file.Close()
	var limitErr *http.MaxBytesError
	if errors.As(err, &limitErr) {
		fail(w, http.StatusRequestEntityTooLarge, "Размер резервной копии превышает 256 МБ.")
		return
	}
	if err != nil || closeErr != nil {
		if err == nil {
			err = closeErr
		}
		internalError(w, err)
		return
	}

	sourceURL := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_foreign_keys=on"}
	incoming, err := sql.Open("sqlite3", sourceURL.String())
	if err != nil {
		internalError(w, err)
		return
	}
	defer incoming.Close()
	incoming.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	expected, err := backupSignature(ctx, s.db)
	if err != nil {
		internalError(w, err)
		return
	}
	if err := validateBackup(ctx, incoming, expected); err != nil {
		log.Printf("backup validation: %v", err)
		fail(w, http.StatusBadRequest, "Файл повреждён или несовместим. Выберите резервную копию базы этой CRM.")
		return
	}
	if err := copySQLite(ctx, s.db, incoming); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
