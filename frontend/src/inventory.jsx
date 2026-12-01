import React, { useEffect, useState } from 'react';
import { money, quantityLabel, quantityValue, request } from './shared.js';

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
  const quantityFor = (items, id) => items.reduce((sum, item) => sum +
    (item.stockId === id ? Math.round(quantityValue(item.quantity) * 1000) || 0 : 0), 0);
  const available = item => Math.max(0, Math.round(item.available * 1000) + quantityFor(originalItems, item.id) - quantityFor(items, item.id)) / 1000;
  const remaining = part ? available(part) : 0;
  const amount = quantityValue(quantity);
  const canAdd = !disabled && amount > 0 && (part?.unit === 'l' || Number.isInteger(amount)) && amount <= Math.min(remaining, 10000);

  function addSelected() {
    if (!canAdd) return;
    onAdd({ stockId: part.id, kind: 'part', name: part.name, unit: part.unit, quantity: amount, price: part.price / 100,
      cost: part.cost == null ? '' : part.cost / 100 });
    setSelected(null);
    setQuantity('1');
  }

  return <div className="stock-picker stack" onKeyDown={event => {
    if (event.key === 'Enter' && event.target.tagName === 'INPUT') {
      event.preventDefault();
      if (event.target.inputMode === 'numeric' || event.target.inputMode === 'decimal') addSelected();
    }
  }}>
    <label>Поиск запчасти<input autoFocus type="search" placeholder="Название или артикул" value={query}
      onChange={event => { setQuery(event.target.value); setSelected(null); }} /></label>
    {error ? <p className="error" role="alert">{error}</p> : !matching ? <p role="status">Загрузка склада…</p> :
      matching.length === 0 ? <p>{search ? 'Запчасти не найдены.' : 'На складе пока нет запчастей.'}</p> :
        <ul className="orders stock-results">{matching.slice(0, 12).map(item => <li key={item.id}>
          <button type="button" aria-pressed={item.id === selected} disabled={disabled || available(item) === 0}
            onClick={() => { setSelected(item.id); setQuantity('1'); }}>
            <span><strong>{item.name}</strong><small>{item.sku} · доступно {quantityLabel(available(item), item.unit)}</small></span>
            <span>{money.format(item.price / 100)} / {item.unit === 'l' ? 'л' : 'шт.'}</span>
          </button>
        </li>)}</ul>}
    {matching?.length > 12 && <p className="muted">Показаны первые 12 из {matching.length}. Уточните поиск.</p>}
    {part && <div className="actions stock-quantity">
      <label>{part.unit === 'l' ? 'Объём, л' : 'Количество, шт.'}<input inputMode={part.unit === 'l' ? 'decimal' : 'numeric'} value={quantity} disabled={disabled}
        onChange={event => setQuantity(event.target.value)} /></label>
      <button type="button" className="primary" disabled={!canAdd} onClick={addSelected}>Добавить в заказ</button>
      {!canAdd && !disabled && <small>Доступно для добавления {quantityLabel(Math.min(remaining, 10000), part.unit)}</small>}
    </div>}
    {error && <div className="actions"><button type="button" onClick={reload}>Повторить загрузку</button></div>}
  </div>;
}

export function Inventory({ onDelete }) {
  const { parts, setParts, error, reload } = useInventory();
  const [selected, setSelected] = useState(null);
  const [query, setQuery] = useState('');
  const [saved, setSaved] = useState(false);
  const part = parts?.find(item => item.id === selected);
  const search = query.trim().toLowerCase();
  const visible = parts?.filter(item => [item.sku, item.name].some(value => value.toLowerCase().includes(search)));
  return <>
    <div className="heading">
      <h1>Склад запчастей</h1>
      <button type="button" className="primary" onClick={() => { setSelected(0); setSaved(false); }}>+ Новая запчасть</button>
    </div>
    <div className="layout">
      <section className="panel stack">
        <div className="fields inventory-controls">
          <label>Поиск запчастей<input type="search" placeholder="Артикул или название" value={query}
            onChange={event => setQuery(event.target.value)} /></label>
          <button type="button" onClick={() => { setSaved(false); reload(); }}>Обновить остатки</button>
        </div>
        {error ? <p className="error" role="alert">{error}</p> : !visible ? <p>Загрузка…</p> :
          visible.length === 0 ? <p>{search ? 'Запчасти не найдены.' : 'На складе пока нет позиций.'}</p> :
            <ul className="orders">{visible.map(item => <li key={item.id}>
              <button type="button" aria-pressed={selected === item.id} onClick={() => { setSelected(item.id); setSaved(false); }}>
                <span><strong>{item.name}</strong><small>{item.sku} · {money.format(item.price / 100)}</small></span>
                <span className={item.available === 0 ? 'muted' : undefined}>{item.available === 0 ? 'Нет в наличии' : quantityLabel(item.available, item.unit)}</span>
              </button>
            </li>)}</ul>}
      </section>
      {parts && selected !== null && <InventoryForm key={part ? JSON.stringify(part) : 'new'} part={part}
        saved={saved} onDelete={id => {
          setParts(previous => previous.filter(item => item.id !== id));
          setSelected(null);
          onDelete(id);
        }} onCancel={() => setSelected(null)} onChange={() => setSaved(false)} onSave={updated => {
        setParts(previous => [...previous.filter(item => item.id !== updated.id), updated]
          .sort((a, b) => a.name.localeCompare(b.name, 'ru') || a.sku.localeCompare(b.sku, 'ru')));
        setSelected(updated.id);
        setSaved(true);
      }} />}
    </div>
  </>;
}

function InventoryForm({ part, saved, onCancel, onChange, onSave, onDelete }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [unit, setUnit] = useState(part?.unit ?? 'pcs');

  async function remove() {
    if (busy || !window.confirm('Удалить запчасть «' + part.name + '» со склада? Позиции в заказах сохранятся.')) return;
    setBusy(true);
    setError('');
    try {
      await request('/api/inventory?id=' + part.id, 'DELETE');
      onDelete(part.id);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться со складом.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    const available = quantityValue(fields.available);
    if (!Number.isFinite(available) || available > 1000000000 || (unit === 'pcs' && !Number.isInteger(available))) {
      setError(unit === 'l' ? 'Укажите объём с точностью до миллилитра.' : 'Укажите целое количество штук.');
      return;
    }
    setBusy(true);
    setError('');
    onChange();
    try {
      const result = await request('/api/inventory', part ? 'PUT' : 'POST', {
        id: part?.id ?? 0, sku: fields.sku, name: fields.name, available, unit,
        price: Math.round(Number(fields.price) * 100),
        cost: fields.cost === '' ? null : Math.round(Number(fields.cost) * 100),
        ...(part && { previousUnit: part.unit }),
        ...(part && (available !== part.available || unit !== part.unit) && { previousAvailable: part.available }),
      });
      onSave(result);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться со складом.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return <form className="panel form" onSubmit={submit} onChange={onChange}>
    <h2>{part ? 'Карточка запчасти' : 'Новая запчасть'}</h2>
    <div className="fields">
      <label>Артикул<input name="sku" required maxLength={60} defaultValue={part?.sku} autoFocus={!part} /></label>
      <label>Название<input name="name" required maxLength={150} defaultValue={part?.name} /></label>
      <label>Единица измерения<select name="unit" value={unit} onChange={event => setUnit(event.target.value)}>
        <option value="pcs">Штуки</option><option value="l">Литры</option>
      </select></label>
      <label>Доступный остаток, {unit === 'l' ? 'л' : 'шт.'}<input name="available" required inputMode={unit === 'l' ? 'decimal' : 'numeric'}
        defaultValue={part?.available ?? 0} /></label>
      <label>Цена продажи, ₽ / {unit === 'l' ? 'л' : 'шт.'}<input name="price" type="number" required min="0" max="1000000" step="0.01"
        defaultValue={part ? part.price / 100 : ''} /></label>
      <label>Цена закупки, ₽ / {unit === 'l' ? 'л' : 'шт.'}<input name="cost" type="number" min="0" max="1000000" step="0.01"
        defaultValue={part?.cost == null ? '' : part.cost / 100} /></label>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {saved && <p role="status">Запчасть сохранена.</p>}
    <div className="actions">
      <button className="primary" disabled={busy}>Сохранить запчасть</button>
      {part && <button type="button" disabled={busy} onClick={remove}>Удалить со склада</button>}
      <button type="button" disabled={busy} onClick={onCancel}>Закрыть карточку</button>
    </div>
  </form>;
}
