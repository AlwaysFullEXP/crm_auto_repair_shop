import React, { useState } from 'react';
import { request } from './shared.js';
import { BookingFields, bookingValues } from './booking-fields.jsx';

export function OrderFields({ order, fields, onSave, formRef, onDirty, onBusy, includeBooking = false }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    const values = Object.fromEntries(new FormData(event.currentTarget));
    if (includeBooking) Object.assign(values, bookingValues(values));
    if (values.mileage) values.mileage = String(Number(values.mileage));
    setBusy(true);
    onBusy?.(true);
    setError('');
    setSaved(false);
    try {
      onSave(await request('/api/orders/' + order.id + '/details', 'PATCH', values));
      setSaved(true);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось сохранить данные заказа.' : err.message);
    } finally {
      setBusy(false);
      onBusy?.(false);
    }
  }

  return <form className="stack order-fields" ref={formRef} onSubmit={submit} onChange={() => {
    setSaved(false);
    onDirty?.();
  }}>
    {includeBooking && <BookingFields booking={order} busy={busy} />}
    <div className="fields">{fields.map(({ name, label, type, ...attributes }) =>
      <label className={type === 'textarea' ? 'wide-field' : undefined} key={name}>{label}{type === 'textarea'
        ? <textarea name={name} rows={3} defaultValue={order[name]} readOnly={busy} {...attributes} />
        : <input name={name} type={type} defaultValue={order[name]} readOnly={busy} {...attributes} />}</label>)}</div>
    {error && <p className="error" role="alert">{error}</p>}
    <div className="actions"><button className="primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить'}</button>{saved && <span role="status">Сохранено</span>}</div>
  </form>;
}
