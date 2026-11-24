# Repository Guidelines

## Architecture Documentation

Read [ARCHITECTURE.md](ARCHITECTURE.md) before making changes. Update it in the same change whenever you add functionality. Describe the affected components, API routes, database tables or migrations, and user workflows as applicable. Update existing sections when behavior changes.

## Project Structure

The Go server and storage code live in the repository root. React source and styles live in `frontend/src/`. Vite builds into `frontend/dist/`, and the server stores local data in `data/shop.sqlite3`. See [README.md](README.md) for prerequisites and startup instructions.

## Build, Test, and Development

- `npm --prefix frontend ci` installs frontend dependencies.
- `npm --prefix frontend run build` builds the React interface.
- `go run .` starts the local Go server from the repository root.
- `npm --prefix frontend run dev` starts Vite for frontend development with the Go server running separately.
- `go test ./...` runs Go tests. For documentation-only changes, run `git diff --check`.

## Coding Style and Testing

Format Go files with `gofmt` and follow the existing two-space indentation in JSX and CSS. Use descriptive names for files and components. Go tests use the standard `testing` package in `*_test.go` files. Add focused regression coverage when changing storage, migrations, or order history.

## Commits and Pull Requests

The history contains one commit, `Initial commit`. Use short, imperative subjects for future commits, such as `Document local setup`. In each pull request, explain what changed and why, summarize verification, link the issue if one exists, and include screenshots when the change affects a user interface.
