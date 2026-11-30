import React, { useRef, useState } from 'react';
import { request } from './shared.js';
import { BookingFields, bookingValues } from './booking-fields.jsx';
import { RecommendationFields, recommendationValues } from './recommendations.jsx';

export function OrderFields({ order, fields = [], onSave, formRef, onDirty, onBusy, includeBooking = false, includeRecommendations = false }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);
  const recommendationsVersion = useRef(order.recommendationsVersion);

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    const formData = new FormData(event.currentTarget);
    const recommendations = includeRecommendations ? recommendationValues(formData) : null;
    const values = Object.fromEntries(formData);
    if (includeRecommendations) Object.assign(values, {
      recommendationItems: recommendations, recommendationsVersion: recommendationsVersion.current,
    });
    if (includeBooking) Object.assign(values, bookingValues(values));
    if (values.mileage) values.mileage = String(Number(values.mileage));
    setBusy(true);
    onBusy?.(true);
    setError('');
    setSaved(false);
    try {
      const updated = await request('/api/orders/' + order.id + '/details', 'PATCH', values);
      recommendationsVersion.current = updated.recommendationsVersion;
      onSave(updated);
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
    {includeRecommendations && <RecommendationFields items={order.recommendationItems} busy={busy} onDirty={() => {
      setSaved(false);
      onDirty?.();
    }} />}
    {fields.length > 0 && <div className="fields">{fields.map(({ name, label, type, ...attributes }) =>
      <label className={type === 'textarea' ? 'wide-field' : undefined} key={name}>{label}{type === 'textarea'
        ? <textarea name={name} rows={3} defaultValue={order[name]} readOnly={busy} {...attributes} />
        : <input name={name} type={type} defaultValue={order[name]} readOnly={busy} {...attributes} />}</label>)}</div>}
    {error && <p className="error" role="alert">{error}</p>}
    <div className="actions"><button className="primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить'}</button>{saved && <span role="status">Сохранено</span>}</div>
  </form>;
}
