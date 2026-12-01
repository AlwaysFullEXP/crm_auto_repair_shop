import React, { useRef, useState } from 'react';

const statuses = { pending: 'К выполнению', done: 'Выполнено', deferred: 'Отложено' };

export function recommendationValues(formData) {
  const texts = formData.getAll('recommendationText');
  const states = formData.getAll('recommendationStatus');
  formData.delete('recommendationText');
  formData.delete('recommendationStatus');
  return texts.map((text, index) => ({ text, status: states[index] }));
}

export function RecommendationFields({ items = [], busy, onDirty }) {
  const [rows, setRows] = useState(() => items.map((item, id) => ({ ...item, id })));
  const nextId = useRef(items.length);
  const newRow = useRef(null);

  function addItem() {
    const id = nextId.current++;
    newRow.current = id;
    setRows(previous => [...previous, { id, text: '', status: 'pending' }]);
    onDirty();
  }

  return <div className="stack recommendations-editor">
    {rows.length === 0 && <p className="muted">Рекомендаций пока нет.</p>}
    {rows.length > 0 && <ol className="recommendation-fields stack">{rows.map((item, index) => <li key={item.id}>
      <label>Рекомендация {index + 1}<textarea name="recommendationText" rows={2} required maxLength={8000}
        autoFocus={item.id === newRow.current} readOnly={busy} defaultValue={item.text} /></label>
      <label>Статус<select name="recommendationStatus" defaultValue={item.status} disabled={busy}>
        {Object.entries(statuses).map(([value, label]) => <option value={value} key={value}>{label}</option>)}
      </select></label>
      <button type="button" disabled={busy} aria-label={'Удалить рекомендацию ' + (index + 1)} onClick={() => {
        setRows(previous => previous.filter(row => row.id !== item.id));
        onDirty();
      }}>Удалить</button>
    </li>)}</ol>}
    <div className="actions"><button type="button" disabled={busy || rows.length >= 50} onClick={addItem}>+ Добавить рекомендацию</button></div>
  </div>;
}

export function RecommendationList({ items, showStatus = true }) {
  return <ul className="recommendation-list">{items.map((item, index) => <li key={index}>
    <span className="order-concern">{item.text}</span>
    {showStatus && <span className={'recommendation-state ' + item.status}>{statuses[item.status]}</span>}
  </li>)}</ul>;
}
