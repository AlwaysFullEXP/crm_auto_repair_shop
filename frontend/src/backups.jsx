import React, { useEffect, useState } from 'react';

const storageKey = 'shop-backup-reminder';
const day = 24 * 60 * 60 * 1000;
const backupDate = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium', timeStyle: 'short' });
const frequencies = [
  [0, 'Выключены'],
  [1, 'Каждый день'],
  [3, 'Каждые 3 дня'],
  [7, 'Раз в неделю'],
  [14, 'Раз в две недели'],
  [30, 'Каждые 30 дней'],
];

function readReminder() {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey));
    if (frequencies.some(([days]) => days === saved?.days)) {
      return { days: saved.days, lastBackup: Number(saved.lastBackup) || 0 };
    }
  } catch {
    // Use the default when browser storage is unavailable.
  }
  return { days: 7, lastBackup: 0 };
}

export function useBackupReminder() {
  const [reminder, setReminder] = useState(readReminder);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const tick = () => setNow(Date.now());
    const sync = event => {
      if (event.key === storageKey || event.key === null) setReminder(readReminder());
    };
    const timer = setInterval(tick, 60_000);
    window.addEventListener('focus', tick);
    window.addEventListener('storage', sync);
    return () => {
      clearInterval(timer);
      window.removeEventListener('focus', tick);
      window.removeEventListener('storage', sync);
    };
  }, []);

  function update(changes) {
    const next = { ...readReminder(), ...changes };
    localStorage.setItem(storageKey, JSON.stringify(next));
    setReminder(next);
  }

  return {
    ...reminder,
    due: reminder.days > 0 && (!reminder.lastBackup || now - reminder.lastBackup >= reminder.days * day),
    update,
  };
}

async function backupRequest(options) {
  const response = await fetch('/api/backups', options);
  if (!response.ok) {
    const data = await response.json().catch(() => null);
    throw new Error(data?.error || 'Не удалось выполнить операцию с резервной копией.');
  }
  return response;
}

export function BackupSettings({ reminder, onRestored, restored }) {
  const [busy, setBusy] = useState('');
  const [message, setMessage] = useState(restored ? 'База восстановлена.' : '');
  const [error, setError] = useState('');
  const [file, setFile] = useState(null);

  async function run(operation, action) {
    setBusy(operation);
    setMessage('');
    setError('');
    try {
      await action();
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
    } finally {
      setBusy('');
    }
  }

  function download() {
    run('download', async () => {
      const response = await backupRequest();
      const url = URL.createObjectURL(await response.blob());
      const link = document.createElement('a');
      link.href = url;
      link.download = response.headers.get('Content-Disposition')?.match(/filename="([^"]+)"/)?.[1] || 'shop-backup.sqlite3';
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
      setMessage('Резервная копия передана браузеру для скачивания.');
      try {
        reminder.update({ lastBackup: Date.now() });
      } catch {
        setError('Браузер не сохранил дату резервного копирования.');
      }
    });
  }

  function restore(event) {
    event.preventDefault();
    if (!file || !window.confirm('Заменить текущую базу данными из копии? Все изменения после создания выбранной копии будут потеряны.')) return;
    run('restore', async () => {
      await backupRequest({ method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file });
      onRestored();
    });
  }

  function changeFrequency(event) {
    setError('');
    try {
      reminder.update({ days: Number(event.target.value) });
    } catch {
      setError('Браузер не сохранил настройки напоминаний.');
    }
  }

  return <>
    <div className="heading"><h1>Настройки</h1></div>
    <div className="layout">
      <section className="panel stack">
        <h2>Резервные копии</h2>
        <div className="actions">
          <button className="primary" type="button" disabled={!!busy} onClick={download}>
            {busy === 'download' ? 'Подготовка копии…' : 'Скачать копию'}
          </button>
        </div>
        <form className="backup-restore stack" onSubmit={restore}>
          <h3>Восстановление базы</h3>
          <p>Файл копии заменит текущую базу. Выберите файл резервной копии SQLite размером до 256 МБ.</p>
          <label>Файл SQLite<input type="file" required disabled={!!busy} accept=".sqlite3,.sqlite,.db"
            onChange={event => setFile(event.target.files[0] ?? null)} /></label>
          <div className="actions">
            <button disabled={!file || !!busy}>{busy === 'restore' ? 'Восстановление…' : 'Восстановить из копии'}</button>
          </div>
        </form>
        {message && <p role="status">{message}</p>}
        {error && <p className="error" role="alert">{error}</p>}
      </section>
      <section className="panel stack">
        <h2>Напоминания о бэкапах</h2>
        <label>Периодичность<select value={reminder.days} onChange={changeFrequency}>
          {frequencies.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
        </select></label>
        <p className="muted">{reminder.lastBackup ? 'Последняя выгрузка ' + backupDate.format(reminder.lastBackup) :
          'В этом браузере ещё не скачивали резервную копию.'}</p>
        <p className="muted">Напоминания появляются в открытой CRM. Настройка сохраняется в этом браузере.</p>
      </section>
    </div>
  </>;
}
