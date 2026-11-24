import React, { useEffect, useState } from 'react';
import { calendarDate, localDateValue, request } from './shared.js';

export function Service({ orders, loading, loadError, onOrder }) {
  const [contacts, setContacts] = useState(null);
  const [contactError, setContactError] = useState('');
  const [busy, setBusy] = useState(null);
  const [includeContacted, setIncludeContacted] = useState(false);
  const today = localDateValue(new Date());

  useEffect(() => {
    request('/api/service-contacts').then(setContacts).catch(() => setContactError('Не удалось загрузить даты контактов.'));
  }, []);

  const latest = new Map();
  for (const order of orders) {
    if (order.status === 'cancelled' || !order.serviceOn) continue;
    const key = order.vehicleId || 'order-' + order.id;
    if (!latest.has(key) || latest.get(key).id < order.id) latest.set(key, order);
  }
  const due = [...latest.values()].filter(order => order.serviceOn <= today)
    .sort((a, b) => a.serviceOn.localeCompare(b.serviceOn));
  const contactDates = new Map((contacts ?? []).map(contact => [contact.customerId, contact.contactedOn]));
  const visible = due.filter(order => includeContacted || (contactDates.get(order.customerId) ?? '') < order.serviceOn);

  async function markContact(customerId) {
    setBusy(customerId);
    setContactError('');
    try {
      const saved = await request('/api/service-contacts', 'PUT', { customerId, contactedOn: today });
      setContacts(previous => [...previous.filter(contact => contact.customerId !== customerId), saved]);
    } catch (error) {
      setContactError(error instanceof TypeError ? 'Не удалось сохранить дату контакта.' : error.message);
    } finally {
      setBusy(null);
    }
  }

  return <>
    <div className="heading"><h1>Напоминания о ТО</h1></div>
    <section className="panel stack">
      <label className="check-filter"><input type="checkbox" checked={includeContacted} onChange={event => setIncludeContacted(event.target.checked)} /> Показывать клиентов, с которыми уже связались</label>
      {(loadError || contactError) && <p className="error" role="alert">{loadError ? 'Не удалось загрузить заказы.' : contactError}</p>}
      {loading || contacts === null ? (!loadError && !contactError && <p>Загрузка…</p>) :
        visible.length === 0 ? <p>Нет клиентов, которым пора напомнить о ТО.</p> :
          visible.map(order => <article key={order.id} className="history-order stack">
            <strong>{order.customer}{order.phone && ' · ' + order.phone}</strong>
            <p>{order.car}{order.plate && ' · ' + order.plate} · ТО до {calendarDate.format(new Date(order.serviceOn + 'T00:00:00'))}</p>
            {order.mileage && <p>Пробег на визите {Number(order.mileage).toLocaleString('ru-RU')} км</p>}
            {contactDates.has(order.customerId) && <p>Последний контакт {calendarDate.format(new Date(contactDates.get(order.customerId) + 'T00:00:00'))}</p>}
            <div className="actions">
              <button type="button" onClick={() => onOrder(order.id)}>Заказ № {order.id}</button>
              <button type="button" disabled={busy !== null || contactDates.get(order.customerId) === today}
                onClick={() => markContact(order.customerId)}>Связались сегодня</button>
            </div>
          </article>)}
    </section>
  </>;
}
