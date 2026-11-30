import React, { useState } from 'react';
import { BackupSettings } from './backups.jsx';
import { downloadFile, localDateValue } from './shared.js';

const feedbackKey = 'shop-feedback-draft';
const feedbackKinds = { problem: 'Проблема', improvement: 'Предложение по доработке' };
const textFileType = 'text/plain';

function readDraft() {
  try {
    const draft = JSON.parse(localStorage.getItem(feedbackKey));
    if (Object.hasOwn(feedbackKinds, draft?.kind) && typeof draft.text === 'string') return draft;
  } catch {
    // Fall back to an empty draft when browser storage is unavailable.
  }
  return { kind: 'problem', text: '' };
}

function Feedback() {
  const [draft, setDraft] = useState(readDraft);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [sharing, setSharing] = useState(false);
  const [canShare] = useState(() => typeof navigator.share === 'function' &&
    navigator.canShare?.({ files: [new File([''], 'feedback.txt', { type: textFileType })] }));

  function updateDraft(field, value) {
    const next = { ...draft, [field]: value };
    setDraft(next);
    setMessage('');
    setError('');
    try {
      localStorage.setItem(feedbackKey, JSON.stringify(next));
    } catch {
      // Download and sharing work without browser storage.
    }
  }

  function makeFile() {
    const day = localDateValue(new Date());
    return new File(['\ufeff', 'MPD Service · ', feedbackKinds[draft.kind], '\r\n', day, '\r\n\r\n', draft.text.trim(), '\r\n'],
      'mpd-feedback-' + day + '.txt', { type: textFileType });
  }

  function save(event) {
    event.preventDefault();
    if (!draft.text.trim()) return;
    const file = makeFile();
    downloadFile(file, file.name);
    setError('');
    setMessage('Файл передан браузеру для скачивания. Его можно приложить к сообщению разработчику.');
  }

  async function share() {
    setSharing(true);
    setMessage('');
    setError('');
    try {
      await navigator.share({ files: [makeFile()] });
    } catch (err) {
      if (err.name !== 'AbortError') setError('Не удалось поделиться файлом. Скачайте его и приложите к сообщению.');
    } finally {
      setSharing(false);
    }
  }

  return <section className="panel feedback-panel" aria-labelledby="feedback-title">
    <form className="stack" onSubmit={save}>
      <h2 id="feedback-title">Обратная связь</h2>
      <label>Тип обращения<select value={draft.kind} onChange={event => updateDraft('kind', event.target.value)}>
        {Object.entries(feedbackKinds).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select></label>
      <label>Описание<textarea value={draft.text} rows={7} required placeholder="Что произошло или что нужно доработать?"
        onChange={event => updateDraft('text', event.target.value)} /></label>
      <div className="actions">
        <button type="submit" className="primary" disabled={!draft.text.trim()}>Скачать .txt</button>
        {canShare && <button type="button" disabled={sharing || !draft.text.trim()} onClick={share}>Поделиться файлом</button>}
      </div>
      {message && <p role="status">{message}</p>}
      {error && <p className="error" role="alert">{error}</p>}
    </form>
  </section>;
}

export function Settings(props) {
  const [tab, setTab] = useState('backups');
  return <div className="stack">
    <div className="heading workspace-heading"><h1>Настройки</h1></div>
    <div className="view-switcher" role="group" aria-label="Разделы настроек">
      <button type="button" aria-pressed={tab === 'backups'} onClick={() => setTab('backups')}>Резервные копии</button>
      <button type="button" aria-pressed={tab === 'feedback'} onClick={() => setTab('feedback')}>Обратная связь</button>
    </div>
    <div hidden={tab !== 'backups'}><BackupSettings {...props} /></div>
    <div hidden={tab !== 'feedback'}><Feedback /></div>
  </div>;
}
