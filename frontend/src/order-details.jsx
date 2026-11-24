import React, { useState } from 'react';
import { request } from './shared.js';

export function OrderFields({ order, fields, onSave }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit(event) {
    event.preventDefault();
    const values = Object.fromEntries(new FormData(event.currentTarget));
    if (values.mileage) values.mileage = String(Number(values.mileage));
    setBusy(true);
    setError('');
    try {
      onSave(await request('/api/orders/' + order.id + '/details', 'PATCH', values));
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось сохранить данные заказа.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return <form className="stack order-fields" onSubmit={submit}>
    <div className="fields">{fields.map(({ name, label, type, ...attributes }) =>
      <label key={name}>{label}{type === 'textarea'
        ? <textarea name={name} rows={3} defaultValue={order[name]} {...attributes} />
        : <input name={name} type={type} defaultValue={order[name]} {...attributes} />}</label>)}</div>
    {error && <p className="error" role="alert">{error}</p>}
    <div className="actions"><button disabled={busy}>Сохранить</button></div>
  </form>;
}
