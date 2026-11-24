import React, { useEffect, useRef, useState } from 'react';
import { request } from './shared.js';

export function Stock({ onOrder }) {
  const [parts, setParts] = useState(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const pending = useRef(null);

  useEffect(() => {
    request('/api/stock').then(setParts).catch(() => setError('Не удалось загрузить склад.'));
  }, []);

  async function save(event, name, orderId) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    const move = { name: name ?? String(fields.get('name')).trim(), orderId, quantity: Number(fields.get('quantity')) };
    if (!pending.current || Object.keys(move).some(key => pending.current[key] !== move[key])) {
      pending.current = { ...move, id: crypto.randomUUID() };
    }
    setBusy(true);
    setError('');
    try {
      await request('/api/stock', 'POST', pending.current);
      setParts(await request('/api/stock'));
      pending.current = null;
      form.reset();
    } catch (err) {
      setError(err instanceof TypeError ? 'Связь с сервером прервалась. Повторите операцию.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return <>
    <div className="heading"><h1>Склад</h1></div>
    <form className="panel stack" onSubmit={event => save(event, null, 0)}>
      <h2>Приход запчастей</h2>
      <div className="fields">
        <label>Запчасть<input name="name" list="stock-parts" required maxLength={150} /></label>
        <label>Количество<input name="quantity" type="number" min="1" max="1000000" required /></label>
      </div>
      <datalist id="stock-parts">{parts?.map(part => <option key={part.id} value={part.name} />)}</datalist>
      <div className="actions"><button disabled={busy}>Записать приход</button></div>
    </form>
    {error && <p className="panel error" role="alert">{error}</p>}
    <section className="panel stack">
      <h2>Остатки и резервы</h2>
      {parts === null ? (!error && <p>Загрузка…</p>) : parts.length === 0 ? <p>Запчастей пока нет.</p> :
        parts.map(part => {
          const reserved = part.orders.reduce((sum, order) => sum + order.reserved, 0);
          const shortage = part.orders.reduce((sum, order) => sum + order.needed - order.reserved, 0);
          return <details key={part.id} className="history-order">
            <summary>{part.name} · На складе {part.onHand} · Свободно {part.onHand - reserved}
              {shortage > 0 && <strong className="error"> · Заказать {shortage}</strong>}</summary>
            {part.orders.length === 0 ? <p>Открытых заказов на запчасть нет.</p> : part.orders.map(order =>
              <div key={order.orderId} className="order-payments stack">
                <div className="actions"><button type="button" onClick={() => onOrder(order.orderId)}>Заказ № {order.orderId}</button></div>
                <p>В резерве {order.reserved} · Под заказ {order.needed - order.reserved}</p>
                {order.reserved > 0 && <form className="fields" onSubmit={event => save(event, part.name, order.orderId)}>
                  <label>Количество к выдаче<input name="quantity" type="number" min="1" max={order.reserved} defaultValue={order.reserved} required /></label>
                  <div className="actions"><button disabled={busy}>Выдать со склада</button></div>
                </form>}
              </div>)}
          </details>;
        })}
    </section>
  </>;
}
