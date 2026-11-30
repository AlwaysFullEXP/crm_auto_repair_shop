import React, { useEffect, useRef, useState } from 'react';
import { BookingFields, bookingValues } from './booking-fields.jsx';
import { calendarDate, localDateValue, request } from './shared.js';

const hours = Array.from({ length: 24 }, (_, hour) => hour);
const posts = [1, 2];
const minutesPerDay = 24 * 60;
const resizeStep = 15;
const quarterHours = [0, 15, 30, 45];

function addMinutes(timestamp, minutes) {
  return new Date(Date.parse(timestamp + 'Z') + minutes * 60_000).toISOString().slice(0, 16);
}

function timeAt(day, minutes) {
  return addMinutes(day + 'T00:00', minutes);
}

function clockMinutes(time) {
  return Number(time.slice(11, 13)) * 60 + Number(time.slice(14, 16));
}

function saveBooking(orderId, booking) {
  return request('/api/orders/' + orderId + '/details', 'PATCH', booking);
}

function AppointmentEditor({ order, onClose, onSave, onOrder }) {
  const dialog = useRef(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => { dialog.current.showModal(); }, []);

  async function save(booking) {
    setBusy(true);
    setError('');
    try {
      onSave(await saveBooking(order.id, booking));
      onClose();
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось сохранить запись.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return <dialog className="draft-dialog appointment-dialog" ref={dialog} aria-labelledby="appointment-title" onCancel={event => {
    event.preventDefault();
    if (!busy) onClose();
  }}>
    <h2 id="appointment-title">Запись № {order.id}</h2>
    <p>{order.car} · {order.customer}{order.phone && ' · ' + order.phone}</p>
    <form className="stack" onSubmit={event => {
      event.preventDefault();
      if (!busy) save(bookingValues(Object.fromEntries(new FormData(event.currentTarget))));
    }}>
      <BookingFields booking={{ ...order, visitEndAt: order.visitEndAt || addMinutes(order.visitAt, 60) }} required busy={busy} />
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions">
        <button type="submit" className="primary" disabled={busy}>{busy ? 'Сохранение…' : 'Сохранить запись'}</button>
        <button type="button" disabled={busy} onClick={() => onOrder(order.id)}>Открыть заказ</button>
        <button type="button" disabled={busy} onClick={onClose}>Закрыть</button>
      </div>
      <div className="actions"><button type="button" disabled={busy} onClick={() => {
        if (window.confirm('Убрать визит из календаря? Заказ-наряд сохранится.')) {
          save({ visitAt: '', visitEndAt: '', workPost: 0 });
        }
      }}>Убрать из календаря</button></div>
    </form>
  </dialog>;
}

export function Calendar({ orders, day, onDay, loading, loadError, onCreate, onOrder, onSave }) {
  const [selected, setSelected] = useState(null);
  const [preview, setPreview] = useState(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const scroller = useRef(null);
  const drag = useRef(null);
  const dayStart = timeAt(day, 0);
  const dayEnd = timeAt(day, minutesPerDay);
  const today = localDateValue(new Date());
  const booked = orders.filter(order => order.status !== 'cancelled' && order.workPost && order.visitAt < dayEnd && order.visitEndAt > dayStart);
  const unassigned = orders.filter(order => order.status !== 'cancelled' && !order.workPost && order.visitAt?.startsWith(day + 'T'))
    .sort((a, b) => a.visitAt.localeCompare(b.visitAt));
  const appointment = orders.find(order => order.id === selected);
  const firstHour = Math.min(8, ...booked.map(order => order.visitAt < dayStart ? 0 : Math.floor(clockMinutes(order.visitAt) / 60)));

  useEffect(() => {
    if (scroller.current) scroller.current.scrollTop = firstHour * 60;
  }, [day, firstHour, loading]);

  function changeDay(value) {
    if (!value || value.length !== 10 || value < '0001-01-01' || value > '9999-12-30') return;
    setError('');
    onDay(value);
  }

  function createAt(post, minute) {
    const visitAt = timeAt(day, minute);
    const proposedEnd = timeAt(day, minute + 60);
    const visitEndAt = booked.reduce((end, order) => order.workPost === post && order.visitAt > visitAt && order.visitAt < end
      ? order.visitAt : end, proposedEnd);
    onCreate({ visitAt, visitEndAt, workPost: post });
  }

  function resizedEnd(order, minutes) {
    const start = order.visitAt < dayStart ? 0 : clockMinutes(order.visitAt) + 1;
    return timeAt(day, Math.min(minutesPerDay, Math.max(start, minutes)));
  }

  async function resize(order, visitEndAt) {
    setPreview(null);
    if (visitEndAt === order.visitEndAt) return;
    setSaving(true);
    setError('');
    try {
      onSave(await saveBooking(order.id, { visitEndAt }));
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось изменить время записи.' : err.message);
    } finally {
      setSaving(false);
    }
  }

  function renderAppointment(order) {
    const start = order.visitAt <= dayStart ? 0 : clockMinutes(order.visitAt);
    const endAt = preview?.id === order.id ? preview.endAt : order.visitEndAt;
    const end = endAt >= dayEnd ? minutesPerDay : clockMinutes(endAt);
    const canResize = order.visitEndAt <= dayEnd && order.visitEndAt > dayStart;
    const label = (start === 0 ? '00:00' : order.visitAt.slice(11)) + '–' + (end === minutesPerDay ? '24:00' : endAt.slice(11));
    return <article key={order.id} className="calendar-appointment" style={{ top: start, height: end - start }}>
      <button type="button" className="calendar-appointment-open" title={label + ' · ' + order.car + ' · ' + order.customer}
        disabled={saving} onClick={() => setSelected(order.id)}>
        <small>{label}</small><strong>{order.car}</strong><span>{order.customer}</span>
      </button>
      {canResize && <button type="button" className="calendar-resize" title="Изменить длительность"
        aria-label={'Изменить длительность заказа № ' + order.id} disabled={saving}
        onPointerDown={event => {
          if (event.button !== 0) return;
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = { y: event.clientY, scroll: scroller.current.scrollTop, minutes: end, endAt: order.visitEndAt };
        }} onPointerMove={event => {
          if (!drag.current || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
          const distance = event.clientY - drag.current.y + scroller.current.scrollTop - drag.current.scroll;
          const endAt = resizedEnd(order, drag.current.minutes + Math.round(distance / resizeStep) * resizeStep);
          drag.current.endAt = endAt;
          setPreview({ id: order.id, endAt });
        }} onPointerUp={event => {
          if (!drag.current || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
          const endAt = drag.current.endAt;
          drag.current = null;
          resize(order, endAt);
        }} onLostPointerCapture={() => {
          drag.current = null;
          setPreview(null);
        }} onKeyDown={event => {
          if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
          event.preventDefault();
          resize(order, resizedEnd(order, end + (event.key === 'ArrowUp' ? -resizeStep : resizeStep)));
        }} onClick={event => { if (event.detail === 0) setSelected(order.id); }} />}
    </article>;
  }

  return <>
    <div className="heading workspace-heading"><h1>Календарь записей</h1></div>
    <section className="panel stack">
      <div className="calendar-toolbar actions">
        <button type="button" aria-label="Предыдущий день" disabled={saving}
          onClick={() => changeDay(timeAt(day, -minutesPerDay).slice(0, 10))}>←</button>
        <label>Дата<input type="date" min="0001-01-01" max="9999-12-30" value={day} disabled={saving}
          onChange={event => changeDay(event.target.value)} /></label>
        <button type="button" aria-label="Следующий день" disabled={saving}
          onClick={() => changeDay(dayEnd.slice(0, 10))}>→</button>
        <button type="button" disabled={saving} onClick={() => changeDay(today)}>Сегодня</button>
      </div>
      <h2 className="calendar-date">{calendarDate.format(new Date(day + 'T00:00:00'))}</h2>
      {loadError ? <p className="error" role="alert">Не удалось загрузить записи.</p> : loading ? <p role="status">Загрузка записей…</p> : <>
        {error && <p className="error" role="alert">{error}</p>}
        <p className="muted">Выберите свободное время. Чтобы изменить длительность записи, перетащите нижний край или откройте запись.</p>
        <div className="calendar-scroll" ref={scroller}>
          <div className="calendar-columns">
            <div className="calendar-column-title">Время</div>
            {posts.map(post => <div key={post} className="calendar-column-title">Пост {post}</div>)}
            <div className="calendar-hours" aria-hidden="true">{hours.map(hour => <div key={hour}>{String(hour).padStart(2, '0')}:00</div>)}</div>
            {posts.map(post => {
              const visits = booked.filter(order => order.workPost === post);
              return <section className="calendar-lane" key={post} aria-label={'Расписание поста ' + post}>
                {hours.map(hour => {
                  const freeMinutes = quarterHours.map(offset => hour * 60 + offset).filter(minute => {
                    const start = timeAt(day, minute);
                    return !visits.some(order => order.visitAt <= start && order.visitEndAt > start);
                  });
                  const start = timeAt(day, freeMinutes[0] ?? hour * 60);
                  return <button type="button" key={hour} className="calendar-slot" disabled={!freeMinutes.length || saving}
                    aria-label={'Записать на ' + start.slice(11) + ', пост ' + post} onClick={event => {
                      const top = event.currentTarget.getBoundingClientRect().top;
                      const clickedMinute = event.detail ? hour * 60 + Math.floor((event.clientY - top) / resizeStep) * resizeStep : freeMinutes[0];
                      createAt(post, freeMinutes.find(minute => minute >= clickedMinute) ?? freeMinutes.at(-1));
                    }}>+</button>;
                })}
                {visits.map(renderAppointment)}
              </section>;
            })}
          </div>
        </div>
      </>}
      {unassigned.length > 0 && <section className="stack">
        <h3>Визиты без поста</h3>
        <ul className="orders">{unassigned.map(order => <li key={order.id}>
          <button type="button" onClick={() => setSelected(order.id)}>
            <span>{order.visitAt.slice(11)} · {order.car}<small>{order.customer} · заказ № {order.id}</small></span>
            <span>Назначить пост</span>
          </button>
        </li>)}</ul>
      </section>}
    </section>
    {appointment && <AppointmentEditor key={appointment.id} order={appointment} onClose={() => setSelected(null)} onOrder={onOrder}
      onSave={updated => {
        onSave(updated);
        if (updated.visitAt && updated.visitAt.slice(0, 10) !== appointment.visitAt.slice(0, 10)) changeDay(updated.visitAt.slice(0, 10));
      }} />}
  </>;
}
