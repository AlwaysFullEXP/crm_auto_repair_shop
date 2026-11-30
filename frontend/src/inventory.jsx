import React, { useEffect, useState } from 'react';
import { money, request } from './shared.js';

function useInventory() {
  const [parts, setParts] = useState(null);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    let active = true;
    request('/api/inventory').then(data => {
      if (active) setParts(data);
    }).catch(() => {
      if (active) setError('Не удалось загрузить склад.');
    });
    return () => { active = false; };
  }, [revision]);

  function reload() {
    setError('');
    setParts(null);
    setRevision(value => value + 1);
  }

  return { parts, setParts, error, reload };
}

export function InventoryPicker({ onAdd, disabled }) {
  const { parts, error, reload } = useInventory();
  const [selected, setSelected] = useState('');
  const part = parts?.find(item => String(item.id) === selected);
  return <div className="stack">
    <label>Запчасть со склада<select value={selected} disabled={!parts || disabled}
      onChange={event => setSelected(event.target.value)}>
      <option value="">{parts ? 'Выберите запчасть' : error || 'Загрузка…'}</option>
      {parts?.map(item => <option key={item.id} value={item.id} disabled={item.available === 0}>
        {item.sku} · {item.name} · доступно {item.available} шт.
      </option>)}
    </select></label>
    <div className="actions">
      <button type="button" disabled={!part?.available || disabled} onClick={() => {
        onAdd({ stockId: part.id, kind: 'part', name: part.name, quantity: 1, price: part.price / 100,
          cost: part.cost == null ? '' : part.cost / 100 });
        setSelected('');
      }}>Добавить со склада</button>
      <button type="button" onClick={reload}>Обновить остатки</button>
    </div>
  </div>;
}

export function Inventory() {
  const { parts, setParts, error, reload } = useInventory();
  const [selected, setSelected] = useState(0);
  const [query, setQuery] = useState('');
  const part = parts?.find(item => item.id === selected);
  const search = query.trim().toLowerCase();
  const visible = parts?.filter(item => [item.sku, item.name].some(value => value.toLowerCase().includes(search)));
  return <>
    <div className="heading"><h1>Склад запчастей</h1></div>
    <div className="layout">
      <section className="panel stack">
        <label>Поиск по артикулу или названию<input value={query} onChange={event => setQuery(event.target.value)} /></label>
        <div className="actions">
          <button type="button" onClick={() => setSelected(0)}>Новая запчасть</button>
          <button type="button" onClick={reload}>Обновить остатки</button>
        </div>
        {error ? <p className="error" role="alert">{error}</p> : !visible ? <p>Загрузка…</p> :
          visible.length === 0 ? <p>{search ? 'Запчасти не найдены.' : 'На складе пока нет позиций.'}</p> :
            <ul className="orders">{visible.map(item => <li key={item.id}>
              <button type="button" aria-pressed={selected === item.id} onClick={() => setSelected(item.id)}>
                <span><strong>{item.name}</strong><small>{item.sku} · {money.format(item.price / 100)}</small></span>
                <span>{item.available} шт.</span>
              </button>
            </li>)}</ul>}
      </section>
      {parts && <InventoryForm key={part ? part.id + '/' + part.available : 'new'} part={part} onSave={saved => {
        setParts(previous => [...previous.filter(item => item.id !== saved.id), saved]
          .sort((a, b) => a.name.localeCompare(b.name, 'ru') || a.sku.localeCompare(b.sku, 'ru')));
        setSelected(saved.id);
      }} />}
    </div>
  </>;
}

function InventoryForm({ part, onSave }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    const available = Number(fields.available);
    setBusy(true);
    setError('');
    setSaved(false);
    try {
      const result = await request('/api/inventory', part ? 'PUT' : 'POST', {
        id: part?.id ?? 0, sku: fields.sku, name: fields.name, available,
        price: Math.round(Number(fields.price) * 100),
        cost: fields.cost === '' ? null : Math.round(Number(fields.cost) * 100),
        ...(part && available !== part.available && { previousAvailable: part.available }),
      });
      setSaved(true);
      onSave(result);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться со складом.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return <form className="panel form" onSubmit={submit} onChange={() => setSaved(false)}>
    <h2>{part ? 'Карточка запчасти' : 'Новая запчасть'}</h2>
    <div className="fields">
      <label>Артикул<input name="sku" required maxLength={60} defaultValue={part?.sku} /></label>
      <label>Название<input name="name" required maxLength={150} defaultValue={part?.name} /></label>
      <label>Доступный остаток, шт.<input name="available" type="number" required min="0" max="1000000000"
        step="1" defaultValue={part?.available ?? 0} /></label>
      <label>Цена продажи, ₽<input name="price" type="number" required min="0" max="1000000" step="0.01"
        defaultValue={part ? part.price / 100 : ''} /></label>
      <label>Цена закупки, ₽<input name="cost" type="number" min="0" max="1000000" step="0.01"
        defaultValue={part?.cost == null ? '' : part.cost / 100} /></label>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {saved && <p role="status">Запчасть сохранена.</p>}
    <div className="actions"><button className="primary" disabled={busy}>Сохранить запчасть</button></div>
  </form>;
}
