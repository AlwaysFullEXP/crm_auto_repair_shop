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

export function InventoryPicker({ items, originalItems, onAdd, disabled }) {
  const { parts, error, reload } = useInventory();
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(null);
  const [quantity, setQuantity] = useState('1');
  const search = query.trim().toLocaleLowerCase('ru');
  const matching = parts?.filter(part => [part.sku, part.name].some(value =>
    value.toLocaleLowerCase('ru').includes(search)));
  const part = parts?.find(item => item.id === selected);
  const quantityFor = (items, id) => items.reduce((sum, item) => sum + (item.stockId === id ? Number(item.quantity) || 0 : 0), 0);
  const available = item => Math.max(0, item.available + quantityFor(originalItems, item.id) - quantityFor(items, item.id));
  const remaining = part ? available(part) : 0;
  const canAdd = !disabled && Number.isInteger(Number(quantity)) && Number(quantity) >= 1 && Number(quantity) <= Math.min(remaining, 10000);

  function addSelected() {
    if (!canAdd) return;
    onAdd({ stockId: part.id, kind: 'part', name: part.name, quantity: Number(quantity), price: part.price / 100,
      cost: part.cost == null ? '' : part.cost / 100 });
    setSelected(null);
    setQuantity('1');
  }

  return <div className="stock-picker stack" onKeyDown={event => {
    if (event.key === 'Enter' && event.target.tagName === 'INPUT') {
      event.preventDefault();
      if (event.target.inputMode === 'numeric') addSelected();
    }
  }}>
    <label>Поиск запчасти<input autoFocus type="search" placeholder="Название или артикул" value={query}
      onChange={event => { setQuery(event.target.value); setSelected(null); }} /></label>
    {error ? <p className="error" role="alert">{error}</p> : !matching ? <p role="status">Загрузка склада…</p> :
      matching.length === 0 ? <p>{search ? 'Запчасти не найдены.' : 'На складе пока нет запчастей.'}</p> :
        <ul className="orders stock-results">{matching.slice(0, 12).map(item => <li key={item.id}>
          <button type="button" aria-pressed={item.id === selected} disabled={disabled || available(item) === 0}
            onClick={() => { setSelected(item.id); setQuantity('1'); }}>
            <span><strong>{item.name}</strong><small>{item.sku} · {available(item)} шт. доступно</small></span>
            <span>{money.format(item.price / 100)}</span>
          </button>
        </li>)}</ul>}
    {matching?.length > 12 && <p className="muted">Показаны первые 12 из {matching.length}. Уточните поиск.</p>}
    {part && <div className="actions stock-quantity">
      <label>Количество, шт.<input inputMode="numeric" value={quantity} disabled={disabled}
        onChange={event => setQuantity(event.target.value)} /></label>
      <button type="button" className="primary" disabled={!canAdd} onClick={addSelected}>Добавить в заказ</button>
      {!canAdd && !disabled && <small>Доступно для добавления: {Math.min(remaining, 10000)} шт.</small>}
    </div>}
    {error && <div className="actions"><button type="button" onClick={reload}>Повторить загрузку</button></div>}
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
