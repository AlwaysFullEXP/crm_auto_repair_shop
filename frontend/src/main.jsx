import { Inventory, InventoryPicker } from './inventory.jsx';
import { OrderFields } from './order-details.jsx';
import { Service } from './service.jsx';
import React, { useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { BackupSettings, useBackupReminder } from './backups.jsx';
import { Debts } from './debts.jsx';
import { Payroll } from './payroll.jsx';
import { money, date, calendarDate, request, localDateValue } from './shared.js';
import './style.css';

const statuses = {
  new: 'Новый',
  active: 'В работе',
  ready: 'Готов / ожидает оплаты',
  partial: 'Частично оплачен',
  closed: 'Закрыт',
  cancelled: 'Отменён',
};

const statusOrder = Object.keys(statuses);
const statusFilters = {
  all: 'Все статусы',
  new: 'Новые',
  active: 'В работе',
  ready: statuses.ready,
  partial: statuses.partial,
  closed: 'Закрытые',
  cancelled: 'Отменённые',
};

function StatusFilter({ value, onChange }) {
  return <label>Фильтр по статусу<select value={value} onChange={event => onChange(event.target.value)}>
    {Object.entries(statusFilters).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
  </select></label>;
}

function ordersByStatus(orders, status) {
  return status === 'all'
    ? [...orders].sort((a, b) => statusOrder.indexOf(a.status) - statusOrder.indexOf(b.status))
    : orders.filter(order => order.status === status);
}

const newItem = () => ({ name: '', kind: 'work', quantity: 1, price: '' });

function customerMatches(customer, query) {
  const text = query.trim().toLowerCase();
  const digits = text.replace(/\D/g, '');
  return customer.name.toLowerCase().includes(text) ||
    (digits && customer.phone.replace(/\D/g, '').includes(digits));
}

function catalogNames(values) {
  const names = new Map();
  for (const value of values) {
    const key = value?.trim().toLocaleLowerCase('ru-RU');
    if (key && !names.has(key)) names.set(key, value);
  }
  return [...names.values()].sort((a, b) => a.localeCompare(b, 'ru-RU'));
}

function CatalogOptions({ id, names }) {
  return <datalist id={id}>{names.map(name => <option key={name} value={name} />)}</datalist>;
}

function savedVehicles(orders) {
  return [...new Map(orders.map(order => [order.vehicleId, order])).values()];
}

const vinAttributes = { maxLength: 17, pattern: '[A-HJ-NPR-Za-hj-npr-z0-9]{17}', autoComplete: 'off',
  title: '17 латинских букв и цифр без I, O и Q' };
const vinField = { name: 'vin', label: 'VIN', type: 'text', ...vinAttributes };

function vehicleLabel(vehicle) {
  return vehicle.car + (vehicle.plate ? ' · ' + vehicle.plate : '') +
    (vehicle.vin ? ' · VIN ' + vehicle.vin : !vehicle.plate ? ' · без госномера, заказ № ' + vehicle.id : '');
}

function OrderForm({ customers, employees, orders, editing, costMode = false, onSave, onCancel }) {
  const [customerName, setCustomerName] = useState('');
  const [phone, setPhone] = useState('');
  const [customerId, setCustomerId] = useState(0);
  const [carMake, setCarMake] = useState('');
  const [vehicleId, setVehicleId] = useState(0);
  const vehicles = customerId ? savedVehicles(orders.filter(order => order.customerId === customerId)) : [];
  const suggestions = !customerId && (customerName.trim() || phone.trim())
    ? customers.filter(customer => customerMatches(customer, phone.trim() || customerName)).slice(0, 8)
    : [];
  const [items, setItems] = useState(() => editing?.items.length
    ? editing.items.map(item => ({ ...item, price: item.price / 100, cost: item.cost == null ? "" : item.cost / 100 }))
    : []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const makeKey = carMake.trim().toLocaleLowerCase('ru-RU');
  const makes = catalogNames(orders.map(order => order.carMake));
  const models = catalogNames(orders
    .filter(order => order.carMake?.toLocaleLowerCase('ru-RU') === makeKey)
    .map(order => order.carModel));
  const parts = catalogNames(orders.flatMap(order =>
    order.items.filter(item => item.kind === 'part').map(item => item.name)));

  function changeItem(index, key, value) {
    setItems(items.map((item, i) => {
      if (i !== index) return item;
      const updated = { ...item, [key]: value };
      if (item.kind === 'part' && key === 'markup') {
        if (value !== '' && Number.isFinite(Number(item.cost))) {
          updated.price = String(Math.round(Number(item.cost) * 100 * (1 + Number(value) / 100)) / 100);
        }
      } else if (item.kind === 'part' && ['price', 'cost'].includes(key)) {
        updated.markup = markupPercent(updated);
      }
      if (item.kind === 'part' && ['name', 'kind'].includes(key) && item[key] !== value) {
        updated.cost = '';
        updated.costOn = '';
        updated.markup = '';
      }
      return updated;
    }));
  }

  function markupPercent(item) {
    const cost = Number(item.cost);
    if (item.kind !== 'part' || item.cost === '' || item.price === '' || !Number.isFinite(cost) || cost === 0) return '';
    return ((Number(item.price || 0) - cost) / cost * 100).toFixed(2);
  }

  async function submit(event) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError('');
    try {
      const saved = await request(editing ? '/api/orders/' + editing.id : '/api/orders', editing ? 'PUT' : 'POST', {
        ...(!editing && { ...fields, customerId, vehicleId }),
        visitAt: fields.visitAt,
        promisedAt: fields.promisedAt,
        dueOn: fields.dueOn,
        mileage: fields.mileage ? String(Number(fields.mileage)) : fields.mileage,
        serviceOn: fields.serviceOn,
        employeeId: Number(fields.employeeId ?? editing?.employeeId ?? 0),
        items: items.map(({ markup, ...item }) => ({ ...item, quantity: Number(item.quantity), price: item.kind === 'expense' ? 0 : Math.round(Number(item.price) * 100),
          cost: item.kind !== 'work' && item.cost != null && item.cost !== '' ? Math.round(Number(item.cost) * 100) : null,
          costOn: item.kind !== 'work' && item.cost != null && item.cost !== '' ? (item.costOn ?? '') : '', })),
      });
      onSave(saved);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
      setBusy(false);
    }
  }

  return (
    <form className={editing ? "form order-editor" : "panel form"} onSubmit={submit}>
      {!editing && <h2>Новый заказ-наряд</h2>}
      <div className="fields">
        {!editing && <>
          <label>Клиент<input name="customer" required maxLength={150} value={customerName} onChange={event => {
            setCustomerName(event.target.value);
            setCustomerId(0);
            setVehicleId(0);
          }} /></label>
          <label>Телефон<input name="phone" type="tel" maxLength={50} value={phone} onChange={event => {
            setPhone(event.target.value);
            setCustomerId(0);
            setVehicleId(0);
          }} /></label>
          {vehicles.length > 0 && <label>Автомобиль клиента<select value={vehicleId}
            onChange={event => setVehicleId(Number(event.target.value))}>
            <option value="0">Другой автомобиль</option>
            {vehicles.map(vehicle => <option key={vehicle.vehicleId} value={vehicle.vehicleId}>{vehicleLabel(vehicle)}</option>)}
          </select></label>}
          {!vehicleId && <>
            <label>Марка автомобиля<input name="carMake" list="car-makes" required maxLength={150}
              value={carMake} onChange={event => setCarMake(event.target.value)} /></label>
            <label>Модель автомобиля<input name="carModel" list="car-models" required maxLength={150} /></label>
            <label>Госномер<input name="plate" maxLength={30} /></label>
            <label>VIN<input name="vin" {...vinAttributes} /></label>
          </>}
        </>}
        {editing && !costMode && <label>Исполнитель<select name="employeeId" defaultValue={editing?.employeeId ?? 0}>
          <option value="0">Не назначен</option>
          {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
          {editing?.employeeId > 0 && !employees.some(employee => employee.id === editing.employeeId) &&
            <option value={editing.employeeId}>{editing.employee}</option>}
        </select></label>}
      </div>
      <CatalogOptions id="car-makes" names={makes} />
      <CatalogOptions id="car-models" names={models} />
      <CatalogOptions id="order-parts" names={parts} />
      {suggestions.length > 0 && <ul className="orders" aria-label="Найденные клиенты">
        {suggestions.map(customer => <li key={customer.id}>
          <button type="button" onClick={() => {
            setCustomerId(customer.id);
            setCustomerName(customer.name);
            setPhone(customer.phone);
          }}>{customer.name}{customer.phone && <small>{customer.phone}</small>}</button>
        </li>)}
      </ul>}
      {!editing && <>
        <label>Причина обращения<textarea name="concern" required maxLength={1000} rows={3} /></label>
        <details><summary>Рекомендации</summary><label>Рекомендации клиенту<textarea name="recommendations" maxLength={2000} rows={3} /></label></details>
        <details><summary>Сроки и пробег</summary><div className="fields">
        <label>Запись на визит<input name="visitAt" type="datetime-local" defaultValue={editing?.visitAt ?? ""} /></label>
        <label>Обещанный срок выдачи<input name="promisedAt" type="datetime-local" defaultValue={editing?.promisedAt ?? ""} /></label>
        <label>Пробег на визите, км<input name="mileage" type="number" min="0" max="99999999" step="1" defaultValue={editing?.mileage ?? ''} /></label>
        </div></details>
      </>}
      {editing && <>
      <h3>{costMode ? 'Расходы' : 'Работы и запчасти'}</h3>
      {items.map((item, i) => {
        if (costMode ? item.kind !== 'expense' : item.kind === 'expense') return null;
        return (
        <fieldset key={i} className="line">
          <legend>{costMode ? "Расход" : item.stockId ? "Запчасть со склада" : "Позиция"}</legend>
          {!costMode && <>
          <label>Тип<select disabled={Boolean(item.stockId)} value={item.kind} onChange={e => changeItem(i, 'kind', e.target.value)}>
            <option value="work">Работа</option>
            <option value="part">Запчасть</option>
          </select></label>
          <label>Название<input required readOnly={Boolean(item.stockId)} maxLength={150} list={item.kind === 'part' ? 'order-parts' : undefined}
            value={item.name} onChange={e => changeItem(i, 'name', e.target.value)} /></label>
          <label>Количество<input required type="number" min="1" max="10000" value={item.quantity} onChange={e => changeItem(i, 'quantity', e.target.value)} /></label>
          {item.kind === 'part' && <>
            <label>Цена закупки за единицу, ₽<input type="number" min="0" max="1000000" step="0.01"
              value={item.cost ?? ''} onChange={e => changeItem(i, 'cost', e.target.value)} /></label>
            <label>Наценка, %<input type="number" min="-100" max="100000" step="0.01" disabled={!item.cost || Number(item.cost) === 0}
              value={item.markup ?? markupPercent(item)} onChange={e => changeItem(i, 'markup', e.target.value)} /></label>
          </>}
          <label>Цена продажи за единицу, ₽<input required type="number" min="0" max="1000000" step="0.01"
            value={item.price} onChange={e => changeItem(i, 'price', e.target.value)} /></label>
          {item.kind === 'part' && <label>Дата закупки<input type="date" disabled={item.cost == null || item.cost === ''}
            value={item.costOn ?? ''} onChange={e => changeItem(i, 'costOn', e.target.value)} /></label>}
          </>}
          {costMode && item.kind === 'expense' && <label>Название расхода<input required maxLength={150} value={item.name} onChange={e => changeItem(i, 'name', e.target.value)} /></label>}
          {costMode && <>
            <label>Расход за единицу, ₽<input type="number" min="0" max="1000000" step="0.01"
              required value={item.cost ?? ''} onChange={e => changeItem(i, 'cost', e.target.value)} /></label>
            <label>Дата расхода<input type="date" disabled={item.cost == null || item.cost === ''}
              value={item.costOn ?? ''} onChange={e => changeItem(i, 'costOn', e.target.value)} /></label>
          </>}
          {(!costMode || item.kind === 'expense') && <button type="button" onClick={() => setItems(items.filter((_, index) => index !== i))}>Удалить</button>}
        </fieldset>
        );
      })}
      {!costMode && <InventoryPicker disabled={busy || items.length >= 100} onAdd={part => setItems(previous => [...previous, part])} />}
      <button type="button" disabled={items.length >= 100} onClick={() => setItems([...items, {
        ...newItem(), ...(costMode && { kind: 'expense' }),
      }])}>{costMode ? 'Добавить расход' : 'Добавить позицию'}</button>
      {!costMode && <p className="total">Итого {money.format(items.reduce((sum, item) => sum + (item.kind === "expense" ? 0 : Math.round(Number(item.price) * 100) * Number(item.quantity)), 0) / 100)}</p>}
      </>}
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions">
        <button className="primary" disabled={busy}>{editing ? "Сохранить" : "Создать заказ"}</button>
        <button type="button" disabled={busy} onClick={onCancel}>Отмена</button>
      </div>
    </form>
  );
}

function Orders({ customers, employees, onCustomer, orders, setOrders, loading, loadError, payments, paymentsError, onPayment, initialOrder }) {
  const [selected, setSelected] = useState(initialOrder);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState(null);
  const [costMode, setCostMode] = useState(false);
  const [filter, setFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const current = orders.find(order => order.id === selected);
  const currentPayments = payments?.filter(payment => payment.orderId === current?.id) ?? null;
  const paid = (currentPayments ?? []).reduce((sum, payment) => sum + payment.amount, 0);
  const closeBlocked = current && current.status !== 'closed' && current.total > 0 &&
    (currentPayments === null || paid < current.total);

  const partialBlocked = currentPayments === null || paid <= 0 || paid >= current?.total;

  function saveOrder(updated) {
    setOrders(previous => previous.map(order => order.id === updated.id ? updated :
      order.vehicleId === updated.vehicleId ? { ...order, vin: updated.vin } : order));
  }

  async function setStatus(status) {
    if (status === 'cancelled' && !window.confirm('Отменить заказ-наряд № ' + current.id + '?')) return;
    setSaving(true);
    setError('');
    try {
      const updated = await request('/api/orders/' + current.id, 'PATCH', { status });
      setOrders(previous => previous.map(order => order.id === updated.id ? updated : order));
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
    } finally {
      setSaving(false);
    }
  }

  async function approve() {
    setSaving(true);
    setError('');
    try {
      const updated = await request('/api/orders/' + current.id + '/approval', 'POST', {
        items: current.items.filter(item => item.kind !== 'expense'),
      });
      setOrders(previous => previous.map(order => order.id === updated.id ? updated : order));
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось сохранить согласование.' : err.message);
    } finally {
      setSaving(false);
    }
  }

  const query = filter.trim().toLowerCase();
  const visible = ordersByStatus(orders.filter(order => [order.id, order.customer, order.phone, order.car, order.plate, order.vin]
    .some(value => String(value).toLowerCase().includes(query))), statusFilter);

  return (
    <>
        <div className="heading">
          <h1>Заказ-наряды</h1>
          {!creating && !editing && <button className="primary" disabled={loading} onClick={() => setCreating(true)}>Новый заказ-наряд</button>}
        </div>
        {(error || loadError) && <p className="error" role="alert">{error || 'Не удалось загрузить заказ-наряды.'}</p>}
        {creating && <OrderForm customers={customers} employees={employees} orders={orders} onCancel={() => setCreating(false)} onSave={order => {
          onCustomer({ id: order.customerId, name: order.customer, phone: order.phone });
          setOrders(previous => [order, ...previous]);
          setSelected(order.id);
          setCreating(false);
        }} />}
        {!creating && (
          <div className="layout orders-layout">
            <section className="panel order-list" aria-label="Список заказ-нарядов">
              <div className="fields">
                <label>Поиск<input placeholder="Клиент, телефон, автомобиль, госномер, VIN или №" value={filter} onChange={event => setFilter(event.target.value)} /></label>
                <StatusFilter value={statusFilter} onChange={setStatusFilter} />
              </div>
              {loading ? <p>Загрузка…</p> : loadError ? null : visible.length === 0 ? <p>{query || statusFilter !== 'all' ? 'По вашему запросу ничего не найдено.' : 'Заказ-нарядов пока нет.'}</p> : (
                <ul className="orders">{visible.map(order => (
                  <li key={order.id}>
                    <button aria-pressed={selected === order.id} onClick={() => { setSelected(order.id); setEditing(null); }}>
                      <span><strong>№ {order.id} · {order.car}</strong><small>{order.customer} {order.plate && '· ' + order.plate}</small></span>
                      <span className={'status ' + order.status}>{statuses[order.status]}</span>
                    </button>
                  </li>
                ))}</ul>
              )}
            </section>
            {current && (
              <section className="panel details">
                <header className="order-overview stack">
                  <div className="heading">
                    <h2>{current.car}{current.plate && ' · ' + current.plate}</h2>
                    <span className={'status ' + current.status}>{statuses[current.status]}</span>
                  </div>
                  <p className="muted">Заказ № {current.id} · {date.format(new Date(current.createdAt))}</p>
                  <p><strong>{current.customer}</strong>{current.phone && ' · ' + current.phone}</p>
                  {current.vin && <p>VIN · {current.vin}</p>}
                  {current.concern && <p className="order-concern">{current.concern}</p>}
                  {current.promisedAt && <p>Выдача · {current.promisedAt.replace('T', ' ')}</p>}
                  <p className="total">Итого {money.format(current.total / 100)}
                    {currentPayments !== null && <> · {paid > current.total ? 'Переплата' : 'К оплате'} {money.format(Math.abs(current.total - paid) / 100)}</>}
                  </p>
                  <div className="actions">
                    <button type="button" onClick={() => window.print()}>Распечатать заказ-наряд</button>
                    {current.status === 'new' && <button className="primary" disabled={saving} onClick={() => setStatus('active')}>Начать работу</button>}
                    {current.status === 'active' && <button className="primary" disabled={saving} onClick={() => setStatus('ready')}>Отметить готовым</button>}
                    {['ready', 'partial'].includes(current.status) && (closeBlocked
                      ? <button className="primary" disabled={currentPayments === null} onClick={() => document.getElementById('order-payments-title')?.focus()}>Принять оплату</button>
                      : <button className="primary" disabled={saving} onClick={() => setStatus('closed')}>Закрыть заказ</button>)}
                  </div>
                </header>
                <WorkOrderPrint order={current} payments={currentPayments} paid={paid} />
                <label>Статус<select disabled={saving} value={current.status} onChange={event => setStatus(event.target.value)}>
                  {Object.entries(statuses).map(([value, name]) => (
                    <option key={value} value={value} disabled={(value === 'closed' && closeBlocked) || (value === 'partial' && partialBlocked)}>{name}</option>
                  ))}
                </select></label>
                {closeBlocked && <p className="muted">{currentPayments === null
                  ? 'Для закрытия заказа нужны данные об оплате.'
                  : 'Закрыть заказ можно после полной оплаты.'}</p>}
                {current.status === 'closed' && <p>Дата закрытия {current.closedAt ? date.format(new Date(current.closedAt)) : 'не записана'}</p>}
                {(!editing || costMode) && <>
                  <OrderWork order={current} />
                  <button type="button" disabled={saving || Boolean(editing)} onClick={() => { setCostMode(false); setEditing(current); }}>
                    {current.items.some(item => item.kind !== 'expense') ? 'Редактировать позиции' : 'Добавить работы и запчасти'}
                  </button>
                </>}
                {editing && !costMode && <OrderForm customers={customers} employees={employees} orders={orders} editing={editing}
                  onCancel={() => setEditing(null)} onSave={order => { saveOrder(order); setEditing(null); }} />}
                {!editing && (current.approval || current.items.some(item => item.kind !== 'expense')) &&
                  <section className="order-payments stack" aria-label="Согласование сметы">
                    {current.approval && <p className={current.approval.current ? '' : 'error'}>
                      {current.approval.current ? 'Согласовано' : 'Смета изменилась. Ранее согласовано'} · {date.format(new Date(current.approval.at))} · {money.format(current.approval.amount / 100)}
                    </p>}
                    {!current.approval?.current && current.items.some(item => item.kind !== 'expense') &&
                      !['closed', 'cancelled'].includes(current.status) &&
                      <div className="actions"><button type="button" disabled={saving} onClick={approve}>Отметить смету согласованной</button></div>}
                  </section>}
                <OrderPayments key={'payment-' + current.id} order={current} payments={currentPayments} paid={paid}
                  loadError={paymentsError} onSave={onPayment} onOrderSave={saveOrder} />
                <div className="stack order-sections" key={'sections-' + current.id}>
                  <details className="history-order">
                    <summary>VIN автомобиля</summary>
                    <OrderFields key={current.vin} order={current} onSave={saveOrder} fields={[vinField]} />
                  </details>
                  <details className="history-order" open={Boolean(current.recommendations)}>
                    <summary>Рекомендации клиенту</summary>
                    <OrderFields order={current} onSave={saveOrder} fields={[
                      { name: 'recommendations', label: 'Рекомендации к заказ-наряду', type: 'textarea', maxLength: 2000 },
                    ]} />
                  </details>
                  <details className="history-order">
                    <summary>Сроки и обращение{current.visitAt && ' · Визит ' + current.visitAt.replace('T', ' ')}</summary>
                    <OrderFields order={current} onSave={saveOrder} fields={[
                      { name: 'visitAt', label: 'Запись на визит', type: 'datetime-local' },
                      { name: 'promisedAt', label: 'Обещанный срок выдачи', type: 'datetime-local' },
                      { name: 'concern', label: 'Причина обращения', type: 'textarea', maxLength: 1000 },
                    ]} />
                  </details>
                  <details className="history-order">
                    <summary>Обслуживание{current.serviceOn && ' · ТО ' + calendarDate.format(new Date(current.serviceOn + 'T00:00:00'))}</summary>
                    <OrderFields order={current} onSave={saveOrder} fields={[
                      { name: 'mileage', label: 'Пробег на визите, км', type: 'number', min: 0, max: 99999999, step: 1 },
                      { name: 'serviceOn', label: 'Следующее ТО', type: 'date' },
                    ]} />
                  </details>
                  <details className="history-order">
                    <summary>Расходы · {money.format(current.items.reduce((sum, item) => sum + (item.cost ?? 0) * item.quantity, 0) / 100)}</summary>
                    {editing && costMode ? <OrderForm customers={customers} employees={employees} orders={orders} editing={editing} costMode
                      onCancel={() => setEditing(null)} onSave={order => { saveOrder(order); setEditing(null); }} /> : <div className="actions order-fields">
                      <button type="button" disabled={Boolean(editing)} onClick={() => { setCostMode(true); setEditing(current); }}>Редактировать расходы</button>
                    </div>}
                  </details>
                </div>
              </section>
            )}
          </div>
        )}
    </>
  );
}

function OrderPayments({ order, payments, paid, loadError, onSave, onOrderSave }) {
  const [kind, setKind] = useState('');
  const [originalId, setOriginalId] = useState('');
  const [reason, setReason] = useState('');
  const originals = (payments ?? []).filter(payment => payment.amount > 0).map(payment => ({
    ...payment, available: payment.amount + payments.filter(item => item.originalId === payment.id).reduce((sum, item) => sum + item.amount, 0),
  })).filter(payment => payment.available > 0);
  const original = originals.find(payment => payment.id === originalId);
  const [amount, setAmount] = useState('');
  const [paidOn, setPaidOn] = useState(() => localDateValue(new Date()));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef(null);
  const balance = order.total - paid;

  function correctPayment(payment, operation) {
    setKind(operation);
    setOriginalId(payment.id);
    setAmount('');
    setReason('');
    setError('');
  }

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    const payload = {
      orderId: order.id, paidOn, amount: kind === 'void' ? original.amount : Math.round(Number(amount) * 100),
      ...(kind && { kind, originalId, reason }),
    };
    if (!pending.current || Object.keys(payload).some(key => pending.current[key] !== payload[key]) || pending.current.kind !== payload.kind) {
      pending.current = { ...payload, id: crypto.randomUUID() };
    }
    setBusy(true);
    setError('');
    try {
      onSave(await request('/api/payments', 'POST', pending.current));
      pending.current = null;
      setAmount('');
      setKind('');
      setOriginalId('');
      setReason('');
    } catch (err) {
      setError(err instanceof TypeError ? 'Связь с сервером прервалась. Повторите сохранение.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="order-payments stack" aria-labelledby="order-payments-title">
      <h3 id="order-payments-title" tabIndex={-1}>Оплата</h3>
      {loadError ? <p className="error" role="alert">Не удалось загрузить платежи.</p>
        : payments === null ? <p role="status">Загрузка платежей…</p> : <>
          <p>Оплачено {money.format(paid / 100)} · {balance >= 0 ? 'Остаток' : 'Переплата'} {money.format(Math.abs(balance) / 100)}</p>
          {(balance > 0 || order.dueOn) && <details className="history-order">
            <summary>{order.dueOn ? 'Доплата до ' + calendarDate.format(new Date(order.dueOn + 'T00:00:00')) : 'Указать срок доплаты'}
              {balance > 0 && order.dueOn && order.dueOn < localDateValue(new Date()) && <strong className="error"> · Просрочено</strong>}
            </summary>
            <OrderFields order={order} fields={[{ name: 'dueOn', label: 'Обещанная дата доплаты', type: 'date' }]} onSave={onOrderSave} />
          </details>}
          {order.status === 'closed' && balance > 0 && payments.some(payment => payment.originalId) &&
            <p className="error">После корректировки появился долг. Откройте заказ повторно, чтобы вернуть его в работу или в список долгов.</p>}
          {payments.length > 0 && <ul className="items payment-history">{payments.map(payment => {
            const eligible = originals.find(item => item.id === payment.id);
            return <li key={payment.id}>
              <span>{calendarDate.format(new Date(payment.paidOn + 'T00:00:00'))}
                {payment.kind && <small>{payment.kind === 'void' ? 'Сторно' : 'Возврат'} · {payment.reason}</small>}</span>
              <strong>{money.format(payment.amount / 100)}</strong>
              {eligible && <div className="actions">
                <button type="button" disabled={busy} onClick={() => correctPayment(payment, 'refund')}>Возврат</button>
                {eligible.amount === eligible.available &&
                  <button type="button" disabled={busy} onClick={() => correctPayment(payment, 'void')}>Сторно</button>}
              </div>}
            </li>;
          })}</ul>}
          <form className="stack" onSubmit={submit}>
            {kind && original && <p>{kind === 'void' ? 'Сторно' : 'Возврат'} · платёж от {original.paidOn} · {money.format(original.amount / 100)}</p>}
            <div className="fields">
              {kind && <>
                <label>Причина<input required maxLength={250} disabled={busy} value={reason} onChange={event => setReason(event.target.value)} /></label>
              </>}
              {kind !== 'void' && <label>Сумма, ₽<input id="order-payment-amount" required type="number" min="0.01" max={original ? original.available / 100 : 1000000000000} step="0.01"
                disabled={busy} value={amount} onChange={event => setAmount(event.target.value)} /></label>}
              <label>Дата операции<input required type="date" disabled={busy}
                value={paidOn} onChange={event => setPaidOn(event.target.value)} /></label>
            </div>
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button type="submit" disabled={busy || (kind && !original)}>{kind ? 'Сохранить корректировку' : 'Записать оплату'}</button>
              {kind && <button type="button" disabled={busy} onClick={() => correctPayment({ id: '' }, '')}>Отмена</button>}
            </div>
          </form>
        </>}
    </section>
  );
}

function OrderWork({ order, includeExpenses = false }) {
  const items = order.items.filter(item => includeExpenses || item.kind !== 'expense');
  return (
    <>
      <p>Исполнитель: {order.employee || 'Не указан'}</p>
      <h3>Работы и запчасти</h3>
      {items.length === 0 && <p className="muted">Работы и запчасти ещё не добавлены.</p>}
      <ul className="items">{items.map((item, index) => (
        <li key={index}>
          <span>{item.name}<small>{item.kind === 'work' ? 'Работа' : item.kind === 'part' ? 'Запчасть' : 'Расход'} · {item.quantity} × {money.format((item.kind === 'expense' ? item.cost : item.price) / 100)}</small>
            {item.kind === 'part' && item.cost != null && <small>Закупка {money.format(item.cost / 100)} · Наценка {money.format((item.price - item.cost) / 100)} за единицу
              {item.cost > 0 && ' (' + ((item.price - item.cost) / item.cost * 100).toFixed(2) + '%)'}</small>}
          </span>
          <strong>{money.format(item.quantity * (item.kind === "expense" ? item.cost : item.price) / 100)}</strong>
        </li>
      ))}</ul>
      <p className="total">Итого {money.format(order.total / 100)}</p>
    </>
  );
}

function WorkOrderPrint({ order, payments, paid }) {
  const workItems = order.items.filter(item => item.kind === 'work');
  const parts = order.items.filter(item => item.kind === 'part');
  const workTotal = workItems.reduce((sum, item) => sum + item.price * item.quantity, 0);
  const knownPartCosts = parts.filter(item => item.cost != null);
  const purchaseTotal = knownPartCosts.reduce((sum, item) => sum + item.cost * item.quantity, 0);
  const unknownPartCosts = parts.length - knownPartCosts.length;
  const balance = order.total - paid;

  return <article className="print-document" aria-label={'Печатная форма заказ-наряда № ' + order.id}>
    <header className="print-header">
      <div>
        <p className="print-kicker">Заказ-наряд</p>
        <h1>№ {order.id}</h1>
        <p>Дата оформления · {date.format(new Date(order.createdAt))}</p>
      </div>
      <div className="print-status">
        <span>Статус</span>
        <strong>{statuses[order.status]}</strong>
      </div>
    </header>

    <section className="print-meta">
      <div>
        <h2>Клиент</h2>
        <p><strong>{order.customer}</strong></p>
        <p>Телефон · {order.phone || '—'}</p>
      </div>
      <div>
        <h2>Автомобиль</h2>
        <p><strong>{order.car}</strong></p>
        <p>Госномер · {order.plate || '—'}</p>
        {order.vin && <p>VIN · {order.vin}</p>}
        {order.mileage && <p>Пробег · {Number(order.mileage).toLocaleString('ru-RU')} км</p>}
      </div>
    </section>

    {order.concern && <section className="print-section">
      <h2>Причина обращения</h2>
      <p className="print-prewrap">{order.concern}</p>
    </section>}
    {order.recommendations && <section className="print-section">
      <h2>Рекомендации клиенту</h2>
      <p className="print-prewrap">{order.recommendations}</p>
    </section>}
    {order.promisedAt && <p className="print-promised">Срок выдачи · {order.promisedAt.replace('T', ' ')}</p>}

    {workItems.length > 0 && <section className="print-section">
      <h2>Работы и услуги</h2>
      <table>
        <thead><tr><th>№</th><th>Наименование</th><th>Кол-во</th><th>Цена, ₽</th><th>Сумма, ₽</th></tr></thead>
        <tbody>{workItems.map((item, index) => <tr key={index}>
          <td>{index + 1}</td><td>{item.name}</td><td>{item.quantity}</td>
          <td>{money.format(item.price / 100)}</td><td>{money.format(item.price * item.quantity / 100)}</td>
        </tr>)}</tbody>
        <tfoot><tr><th colSpan="4">Итого по работам</th><th>{money.format(workTotal / 100)}</th></tr></tfoot>
      </table>
    </section>}

    {parts.length > 0 && <section className="print-section">
      <h2>Запчасти и материалы · закупочная цена</h2>
      <table>
        <thead><tr><th>№</th><th>Наименование</th><th>Кол-во</th><th>Цена закупки, ₽</th><th>Сумма закупки, ₽</th></tr></thead>
        <tbody>{parts.map((item, index) => <tr key={index}>
          <td>{index + 1}</td><td>{item.name}</td><td>{item.quantity}</td>
          <td>{item.cost == null ? 'Не указана' : money.format(item.cost / 100)}</td>
          <td>{item.cost == null ? '—' : money.format(item.cost * item.quantity / 100)}</td>
        </tr>)}</tbody>
        <tfoot><tr><th colSpan="4">Итого закупка известных позиций</th><th>{money.format(purchaseTotal / 100)}</th></tr></tfoot>
      </table>
      {unknownPartCosts > 0 && <p className="print-note">Для {unknownPartCosts} позиций закупочная цена не указана.</p>}
    </section>}

    {workItems.length === 0 && parts.length === 0 && <p className="print-note">Работы и запчасти пока не добавлены.</p>}
    <section className="print-totals">
      <div><span>Работы</span><strong>{money.format(workTotal / 100)}</strong></div>
      <div><span>Запчасти по закупочной цене</span><strong>{money.format(purchaseTotal / 100)}</strong></div>
      <div className="print-total"><span>Итого по заказ-наряду</span><strong>{money.format(order.total / 100)}</strong></div>
      {payments !== null && <>
        <div><span>Получено</span><strong>{money.format(paid / 100)}</strong></div>
        <div><span>{balance < 0 ? 'Переплата' : 'Остаток к оплате'}</span><strong>{money.format(Math.abs(balance) / 100)}</strong></div>
      </>}
    </section>
    <p className="print-note">Для запчастей указана закупочная цена. Итог заказ-наряда рассчитан по установленным в заказе ценам продажи.</p>
  </article>;
}

function DirectoryForm({ kind, onSave, customer, onCancel }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit(event) {
    event.preventDefault();
    const form = event.currentTarget;
    setBusy(true);
    setError('');
    try {
      const entry = await request(customer ? '/api/customers/' + customer.id : '/api/' + kind,
        customer ? 'PUT' : 'POST', Object.fromEntries(new FormData(form)));
      onSave(entry);
      form.reset();
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className={customer ? "directory-form" : "panel directory-form"} onSubmit={submit}>
      <h2>{customer ? 'Редактирование клиента' : kind === 'customers' ? 'Добавить клиента' : 'Добавить сотрудника'}</h2>
      <label>Имя<input name="name" required maxLength={150} defaultValue={customer?.name} /></label>
      {kind === 'customers' && <label>Телефон<input name="phone" type="tel" maxLength={50} defaultValue={customer?.phone} /></label>}
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions">
        <button className="primary" disabled={busy}>Сохранить</button>
        {onCancel && <button type="button" disabled={busy} onClick={onCancel}>Отмена</button>}
      </div>
    </form>
  );
}

function Customers({ customers, onSave, onVehicleSave }) {
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(null);
  const [history, setHistory] = useState(null);
  const [editingCustomerId, setEditingCustomerId] = useState(null);
  const [vehicleId, setVehicleId] = useState(0);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!selected) return;
    let active = true;
    request('/api/customers/' + selected).then(data => {
      if (active) setHistory(data);
    }).catch(() => {
      if (active) setError('Не удалось загрузить историю клиента.');
    });
    return () => { active = false; };
  }, [selected]);

  function select(id) {
    if (id === selected) return;
    setHistory(null);
    setEditingCustomerId(null);
    setVehicleId(0);
    setError('');
    setSelected(id);
  }

  const vehicles = savedVehicles(history?.orders ?? []);
  const vehicle = vehicles.find(item => item.vehicleId === vehicleId);
  const serviceOrders = vehicle ? history.orders.filter(order => order.vehicleId === vehicleId) : history?.orders;
  const visible = customers.filter(customer => customerMatches(customer, query));
  return (
    <>
      <div className="heading"><h1>Клиенты</h1></div>
      <div className="layout">
        <div className="directory-column">
          <DirectoryForm kind="customers" onSave={customer => { onSave(customer); select(customer.id); }} />
          <section className="panel">
            <label>Поиск по имени или телефону<input value={query} onChange={event => setQuery(event.target.value)} /></label>
            {visible.length === 0 ? <p>{query ? 'Клиенты не найдены.' : 'Клиентов пока нет.'}</p> : (
              <ul className="orders">{visible.map(customer => (
                <li key={customer.id}><button type="button" aria-pressed={selected === customer.id} onClick={() => select(customer.id)}>
                  {customer.name}{customer.phone && <small>{customer.phone}</small>}
                </button></li>
              ))}</ul>
            )}
          </section>
        </div>
        {selected && <section className="panel stack">
          {error ? <p className="error" role="alert">{error}</p> : !history ? <p>Загрузка истории…</p> : (
            <>
              {editingCustomerId === history.id ? <DirectoryForm kind="customers" customer={history} onCancel={() => setEditingCustomerId(null)}
                onSave={customer => {
                  onSave(customer);
                  setHistory(previous => previous?.id === customer.id ? { ...previous, ...customer } : previous);
                  setEditingCustomerId(previous => previous === customer.id ? null : previous);
                }} /> : <header className="stack">
                <h2>{history.name}</h2>
                {history.phone && <p>{history.phone}</p>}
                <div className="actions">
                  <button type="button" onClick={() => setEditingCustomerId(history.id)}>Редактировать клиента</button>
                </div>
              </header>}
              {vehicles.length > 0 && <label>Автомобиль<select value={vehicleId}
                onChange={event => setVehicleId(Number(event.target.value))}>
                <option value="0">Все автомобили</option>
                {vehicles.map(item => <option key={item.vehicleId} value={item.vehicleId}>{vehicleLabel(item)}</option>)}
              </select></label>}
              {vehicle && <div className="vehicle-details stack">
                <h3>{vehicle.car}</h3>
                <p>{vehicle.plate ? 'Госномер ' + vehicle.plate : 'Госномер не указан'}</p>
                <OrderFields key={vehicleId + '/' + vehicle.vin} order={vehicle} fields={[vinField]} onSave={updated => {
                  onVehicleSave(updated);
                  setHistory(previous => ({ ...previous, orders: previous.orders.map(order =>
                    order.vehicleId === updated.vehicleId ? { ...order, vin: updated.vin } : order) }));
                }} />
              </div>}
              <section aria-labelledby="service-history-title">
                <h3 id="service-history-title">История обслуживания</h3>
                {serviceOrders.length === 0 ? <p>Заказ-нарядов пока нет.</p> : serviceOrders.map(order => (
                  <details className="history-order" key={order.id} open={serviceOrders.length === 1}>
                    <summary>№ {order.id} · {order.car} · {statuses[order.status]}</summary>
                    <p>{date.format(new Date(order.createdAt))}{order.plate && ' · ' + order.plate}</p>
                    <OrderWork order={order} includeExpenses />
                    {order.recommendations && <p className="order-concern">Рекомендации · {order.recommendations}</p>}
                  </details>
                ))}
              </section>
            </>
          )}
        </section>}
      </div>
    </>
  );
}

function Employees({ employees, onSave, orders, loading, loadError }) {
  const [selectedId, setSelectedId] = useState(null);
  const employee = employees.find(item => item.id === selectedId);

  return (
    <>
      <div className="heading"><h1>Сотрудники</h1></div>
      <div className="layout">
        <div className="directory-column">
          <DirectoryForm kind="employees" onSave={item => { onSave(item); setSelectedId(item.id); }} />
          <section className="panel">
            <h2>Список сотрудников</h2>
            {employees.length === 0 ? <p>Сотрудников пока нет.</p> : (
              <ul className="orders">{employees.map(item => (
                <li key={item.id}>
                  <button type="button" aria-pressed={selectedId === item.id} onClick={() => setSelectedId(item.id)}>
                    {item.name}
                  </button>
                </li>
              ))}</ul>
            )}
          </section>
        </div>
        {employee && <EmployeeOrders key={employee.id} employee={employee} orders={orders} loading={loading} loadError={loadError} />}
      </div>
    </>
  );
}

function EmployeeOrders({ employee, orders, loading, loadError }) {
  const [statusFilter, setStatusFilter] = useState('all');
  const visible = ordersByStatus(orders.filter(order => order.employeeId === employee.id), statusFilter);

  return (
    <section className="panel employee-orders">
      <h2>Заказ-наряды сотрудника</h2>
      <StatusFilter value={statusFilter} onChange={setStatusFilter} />
      {loadError ? <p className="error" role="alert">Не удалось загрузить заказ-наряды.</p> : loading ? (
        <p role="status">Загрузка…</p>
      ) : visible.length === 0 ? <p>Заказ-нарядов по этому фильтру нет.</p> : visible.map(order => (
        <details className="history-order" key={order.id}>
          <summary>№ {order.id} · {order.car} · <span className={'status ' + order.status}>{statuses[order.status]}</span></summary>
          <p>{date.format(new Date(order.createdAt))} · {order.customer}{order.plate && ' · ' + order.plate}</p>
          <OrderWork order={order} includeExpenses />
        </details>
      ))}
    </section>
  );
}

const incomePeriods = {
  all: 'Всё время',
  day: 'День',
  week: 'Неделя',
  month: 'Месяц',
  year: 'Год',
};


function incomeRange(period, selectedDate) {
  const start = new Date(selectedDate + 'T00:00:00');
  if (period === 'week') start.setDate(start.getDate() - (start.getDay() + 6) % 7);
  if (period === 'month' || period === 'year') start.setDate(1);
  if (period === 'year') start.setMonth(0);

  const end = new Date(start);
  if (period === 'day') end.setDate(end.getDate() + 1);
  if (period === 'week') end.setDate(end.getDate() + 7);
  if (period === 'month') end.setMonth(end.getMonth() + 1);
  if (period === 'year') end.setFullYear(end.getFullYear() + 1);
  return { start, end };
}

function PeriodReport({ orders, payments, error }) {
  const [period, setPeriod] = useState('all');
  const [selectedDate, setSelectedDate] = useState(() => localDateValue(new Date()));
  const [accruals, setAccruals] = useState(null);
  const [adjustments, setAdjustments] = useState([]);
  const [payrollError, setPayrollError] = useState(false);

  useEffect(() => {
    let active = true;
    Promise.all([request('/api/payroll/accruals'), request('/api/payroll/adjustments')]).then(([data, changes]) => {
      if (active) {
        setAccruals(data);
        setAdjustments(changes);
      }
    }).catch(() => {
      if (active) setPayrollError(true);
    });
    return () => { active = false; };
  }, []);

  const { start, end } = incomeRange(period, selectedDate);
  const hasRange = period === 'all' || Number.isFinite(end.getTime());
  const inPeriod = day => period === 'all' ||
    (hasRange && day >= localDateValue(start) && day < localDateValue(end));
  const history = (payments ?? []).filter(payment => inPeriod(payment.paidOn));
  const payrollHistory = (accruals ?? []).filter(accrual => inPeriod(accrual.day));
  const closedOrders = orders.filter(order => order.status === 'closed' &&
    (order.closedAt ? inPeriod(order.closedAt.slice(0, 10)) : period === 'all'));
  const total = history.reduce((sum, entry) => sum + entry.amount, 0);
  const salary = [...payrollHistory, ...adjustments.filter(entry => inPeriod(entry.day))]
    .reduce((sum, entry) => sum + entry.amount, 0);
  const missingRates = payrollHistory.some(entry => entry.rate === null);
  const costs = orders.flatMap(order => order.items.filter(item => item.costOn && inPeriod(item.costOn)));
  const cashCosts = costs.reduce((sum, item) => sum + item.cost * item.quantity, 0);
  const parts = closedOrders.flatMap(order => order.items.filter(item => item.kind === 'part'));
  const knownCostParts = parts.filter(item => item.cost != null);
  const partSales = knownCostParts.reduce((sum, item) => sum + item.price * item.quantity, 0);
  const partPurchases = knownCostParts.reduce((sum, item) => sum + item.cost * item.quantity, 0);
  const partMarkup = partSales - partPurchases;
  const partMarkupPercent = partPurchases > 0 ? partMarkup / partPurchases * 100 : null;
  const partsWithoutCost = parts.filter(item => item.cost == null).length;
  const lastDay = new Date(end);
  lastDay.setDate(lastDay.getDate() - 1);

  return (
    <>
      <section className="panel income-summary" aria-labelledby="income-total">
        <div className="fields">
          <label>Период<select value={period} onChange={event => setPeriod(event.target.value)}>
            {Object.entries(incomePeriods).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          {period !== 'all' && <label>Дата в периоде<input type="date" value={selectedDate}
            onChange={event => setSelectedDate(event.target.value)} /></label>}
        </div>
        <p className="muted">Поступления учитываются по дате оплаты, зарплата — по дате закрытия заказа, премии и штрафы — по дате операции.</p>
        <h2 id="income-total">Поступления</h2>
        {error ? <p className="error" role="alert">Не удалось загрузить доходы.</p> : payments === null ? (
          <p role="status">Загрузка…</p>
        ) : !hasRange ? <p>Выберите дату.</p> : (
          <div aria-live="polite">
            <strong className="income-amount">{money.format(total / 100)}</strong>
            <small>{period === 'all' ? incomePeriods.all : period === 'day' ? calendarDate.format(start) :
              calendarDate.formatRange(start, lastDay)}</small>
            <p>Фактические расходы по заказам {money.format(cashCosts / 100)}</p>
            <p>Продажа запчастей {money.format(partSales / 100)} · закупка {money.format(partPurchases / 100)}</p>
            <p>Наценка по закрытым заказам {money.format(partMarkup / 100)}{partMarkupPercent !== null && ' (' + partMarkupPercent.toFixed(2) + '%)'}</p>
            {partsWithoutCost > 0 && <p className="muted">Для {partsWithoutCost} позиций запчастей не указана закупочная цена, поэтому наценка по ним не рассчитана.</p>}
            {payrollError ? <p className="error" role="alert">Не удалось загрузить начисления зарплаты.</p> :
              accruals === null ? <p role="status">Загрузка начислений…</p> : <>
                <p>Начислено сотрудникам {money.format(salary / 100)}</p>
                {missingRates ? <p className="muted">Укажите ставки в разделе «Зарплата», чтобы рассчитать доход после зарплаты.</p> :
                  <p className="total">После вычета зарплаты {money.format((total - salary) / 100)}</p>}
              </>}
          </div>
        )}
      </section>
      {hasRange && !payrollError && accruals && <section className="panel" aria-labelledby="profit-title">
        <h2 id="profit-title">Прибыль по закрытым заказам</h2>
        {closedOrders.length === 0 ? <p>За этот период нет закрытых заказов.</p> : <ul className="items">
          {closedOrders.map(order => {
            const payroll = accruals.find(entry => entry.orderId === order.id);
            const missing = order.items.some(item => item.kind === 'part' && item.cost == null) ||
              (order.employeeId && order.items.some(item => item.kind === 'work') && (!payroll || payroll.rate == null));
            const cost = order.items.reduce((sum, item) => sum + (item.cost ?? 0) * item.quantity, 0);
            const orderParts = order.items.filter(item => item.kind === 'part' && item.cost != null);
            const partSale = orderParts.reduce((sum, item) => sum + item.price * item.quantity, 0);
            const partCost = orderParts.reduce((sum, item) => sum + item.cost * item.quantity, 0);
            const partRate = partCost > 0 ? (partSale - partCost) / partCost * 100 : null;
            return <li key={order.id}><span>Заказ № {order.id} · {order.car}</span>
              <strong>{missing ? 'Не хватает себестоимости или начислений' : money.format((order.total - cost - (payroll?.amount ?? 0)) / 100)}
                {orderParts.length > 0 && <small>Запчасти: продажа {money.format(partSale / 100)} · закупка {money.format(partCost / 100)} · наценка {money.format((partSale - partCost) / 100)}{partRate !== null && ' (' + partRate.toFixed(2) + '%)'}</small>}
              </strong></li>;
          })}
        </ul>}
      </section>}
      {!error && payments !== null && hasRange && <section className="panel" aria-labelledby="income-history">
        <h2 id="income-history">История доходов</h2>
        {history.length === 0 ? <p>За этот период нет платежей.</p> : <ul className="items">{history.map(payment => {
          const order = orders.find(item => item.id === payment.orderId);
          return <li key={payment.id}>
            <span>{calendarDate.format(new Date(payment.paidOn + 'T00:00:00'))} · Заказ № {payment.orderId}
              {order && <small>{order.customer} · {order.car}</small>}{payment.kind && <small>{payment.kind === 'void' ? 'Сторно' : 'Возврат'} · {payment.reason}</small>}</span>
            <strong>{money.format(payment.amount / 100)}</strong>
          </li>;
        })}</ul>}
      </section>}
    </>
  );
}

const sections = {
  orders: 'Заказ-наряды',
  income: 'Доходы',
  debts: 'Долги',
  service: 'Напоминания о ТО',
  inventory: 'Склад',
  customers: 'Клиенты',
  employees: 'Сотрудники',
  payroll: 'Зарплата',
  settings: 'Настройки',
};

function App({ restored, onRestored }) {
  const [section, setSection] = useState(restored ? 'settings' : 'orders');
  const backupReminder = useBackupReminder();
  const [orderLink, setOrderLink] = useState({ id: null, version: 0 });
  const [orders, setOrders] = useState([]);
  const [ordersLoading, setOrdersLoading] = useState(true);
  const [ordersError, setOrdersError] = useState(false);
  const [payments, setPayments] = useState(null);
  const [paymentsError, setPaymentsError] = useState(false);
  const [customers, setCustomers] = useState([]);
  const [employees, setEmployees] = useState([]);
  const [directoryError, setDirectoryError] = useState('');

  useEffect(() => {
    request('/api/orders').then(setOrders).catch(() => setOrdersError(true))
      .finally(() => setOrdersLoading(false));
    request('/api/payments').then(setPayments).catch(() => setPaymentsError(true));
    request('/api/customers').then(setCustomers).catch(() => setDirectoryError('Не удалось загрузить справочник клиентов.'));
    request('/api/employees').then(setEmployees).catch(() => setDirectoryError('Не удалось загрузить справочник сотрудников.'));
  }, []);

  function addPayment({ orderStatus, ...payment }) {
    setOrders(previous => previous.map(order => order.id === payment.orderId
      ? { ...order, status: orderStatus }
      : order));
    setPayments(previous => previous.some(item => item.id === payment.id) ? previous :
      [payment, ...previous].sort((a, b) => b.paidOn.localeCompare(a.paidOn)));
  }

  function updateCustomer(customer) {
    setCustomers(previous => previous.some(item => item.id === customer.id)
      ? previous.map(item => item.id === customer.id ? customer : item)
      : [...previous, customer]);
    setOrders(previous => previous.map(order => order.customerId === customer.id
      ? { ...order, customer: customer.name, phone: customer.phone }
      : order));
  }

  function openOrder(id) {
    setOrderLink(previous => ({ id, version: previous.version + 1 }));
    setSection('orders');
  }

  return (
    <>
      <header className="topbar">
        <div className="brand"><strong className="brand-mark">MPD</strong> Service</div>
        <nav className="sections" aria-label="Разделы приложения">
          {Object.entries(sections).map(([key, label]) => (
            <button key={key} type="button" aria-pressed={section === key} onClick={() => setSection(key)}>
              {label}
            </button>
          ))}
        </nav>
      </header>
      {backupReminder.due && section !== 'settings' && <aside className="backup-reminder actions" aria-label="Напоминание о резервном копировании">
        <p role="status">Пора сделать резервную копию базы.</p>
        <button type="button" onClick={() => setSection('settings')}>Перейти к бэкапам</button>
      </aside>}
      <div className="garage-background" aria-hidden="true" />
      <main>
        {directoryError && section !== 'settings' && section !== 'income' && section !== 'debts' && <p className="error" role="alert">{directoryError}</p>}
        <div hidden={section !== 'orders'}><Orders key={orderLink.version} initialOrder={orderLink.id} customers={customers} employees={employees} onCustomer={updateCustomer}
          orders={orders} setOrders={setOrders} loading={ordersLoading} loadError={ordersError}
          payments={payments} paymentsError={paymentsError} onPayment={addPayment} /></div>
        {section === 'income' && <>
          <div className="heading"><h1>Доходы</h1></div>
          <PeriodReport orders={orders} payments={payments} error={paymentsError} />
        </>}
        {section === 'debts' && <Debts orders={orders} payments={payments} loading={ordersLoading}
          error={ordersError || paymentsError} onOrder={openOrder} />}
        {section === 'service' && <Service orders={orders} loading={ordersLoading} loadError={ordersError} onOrder={openOrder} />}
        {section === 'inventory' && <Inventory />}
        {section === 'customers' && <Customers customers={customers} onSave={updateCustomer} onVehicleSave={vehicle =>
          setOrders(previous => previous.map(order => order.vehicleId === vehicle.vehicleId ? { ...order, vin: vehicle.vin } : order))
        } />}
        {section === 'employees' && <Employees employees={employees} orders={orders} loading={ordersLoading} loadError={ordersError} onSave={employee => setEmployees(previous => [...previous, employee])} />}
        {section === 'payroll' && <Payroll employees={employees} />}
        {section === 'settings' && <BackupSettings reminder={backupReminder} restored={restored} onRestored={onRestored} />}
      </main>
    </>
  );
}

function CRM() {
  const [restoreCount, setRestoreCount] = useState(0);
  return <App key={restoreCount} restored={restoreCount > 0} onRestored={() => setRestoreCount(count => count + 1)} />;
}

createRoot(document.getElementById('root')).render(<CRM />);
