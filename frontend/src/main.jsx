import { Inventory, InventoryPicker } from './inventory.jsx';
import { Calendar } from './calendar.jsx';
import { BookingFields, bookingValues } from './booking-fields.jsx';
import { Settings } from './settings.jsx';
import { MileageHistory } from './mileage-history.jsx';
import { formatMileage, mileageByVehicle } from './mileage.js';
import { RecommendationFields, RecommendationList, recommendationValues } from './recommendations.jsx';
import { OrderFields } from './order-details.jsx';
import { Service } from './service.jsx';
import React, { useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { useBackupReminder } from './backups.jsx';
import { Debts } from './debts.jsx';
import { Payroll } from './payroll.jsx';
import { WorkSplit, splitLabel } from './work-split.jsx';
import { money, date, calendarDate, request, localDateValue, newRequestId, quantityLabel, quantityValue, itemAmount, orderVisitTimestamp, workEmployees } from './shared.js';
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

function OrderStatus({ status }) {
  return <span className={'status ' + status}>{statuses[status]}</span>;
}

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
  return [...new Map(orders.filter(order => !order.vehicleArchived).map(order => [order.vehicleId, order])).values()];
}

const vinAttributes = { maxLength: 17, pattern: '[A-HJ-NPR-Za-hj-npr-z0-9]{17}', autoComplete: 'off',
  title: '17 латинских букв и цифр без I, O и Q' };
const vinField = { name: 'vin', label: 'VIN', type: 'text', ...vinAttributes };
const vehicleFields = [
  { name: 'carMake', label: 'Марка автомобиля', type: 'text', maxLength: 150 },
  { name: 'carModel', label: 'Модель автомобиля', type: 'text', maxLength: 150 },
  { name: 'plate', label: 'Госномер', type: 'text', maxLength: 30 },
  vinField,
];

function vehicleInfo(order) {
  return { vehicleArchived: order.vehicleArchived, car: order.car, carMake: order.carMake, carModel: order.carModel, plate: order.plate, vin: order.vin };
}

function vehicleLabel(vehicle) {
  return vehicle.car + (vehicle.plate ? ' · ' + vehicle.plate : '') +
    (vehicle.vin ? ' · VIN ' + vehicle.vin : !vehicle.plate ? ' · без госномера, заказ № ' + vehicle.id : '');
}

function PreviousRecommendations({ orders, customerId, vehicleId, current }) {
  if (!customerId) return null;
  const before = Math.min(Date.now(), current ? orderVisitTimestamp(current) : Infinity);
  const previous = orders.filter(order => order.customerId === customerId && (!vehicleId || order.vehicleId === vehicleId) &&
    order.status !== 'cancelled' && order.recommendationItems.length > 0 && orderVisitTimestamp(order) <= before &&
    (!current || orderVisitTimestamp(order) < orderVisitTimestamp(current) || order.id < current.id))
    .sort((a, b) => orderVisitTimestamp(b) - orderVisitTimestamp(a) || b.id - a.id)[0];
  if (!previous) return null;
  return <aside className="previous-recommendations stack" aria-label="Рекомендации с прошлого визита">
    <strong>Рекомендации с прошлого визита</strong>
    <p className="muted">{previous.car} · заказ № {previous.id} · {calendarDate.format(orderVisitTimestamp(previous))}</p>
    <RecommendationList items={previous.recommendationItems} />
  </aside>;
}

function OrderForm({ customers, employees, orders, editing, costMode = false, entry, booking, formRef, onDirty, onBusy, onSave, onCancel }) {
  const [customerName, setCustomerName] = useState('');
  const [phone, setPhone] = useState('');
  const [customerId, setCustomerId] = useState(0);
  const [carMake, setCarMake] = useState('');
  const [vehicleId, setVehicleId] = useState(0);
  const vehicles = customerId ? savedVehicles(orders.filter(order => order.customerId === customerId)) : [];
  const suggestions = !customerId && (customerName.trim() || phone.trim())
    ? customers.filter(customer => customerMatches(customer, phone.trim() || customerName)).slice(0, 8)
    : [];
  const [newWorkIndex, setNewWorkIndex] = useState(() =>
    entry === 'work' && editing.items.length < 100 ? editing.items.length : -1);
  const [items, setItems] = useState(() => [
    ...(editing?.items ?? []).map(item => ({ ...item, price: item.price / 100, cost: item.cost == null ? '' : item.cost / 100 })),
    ...(newWorkIndex >= 0 ? [newItem()] : []),
  ]);
  const [stockOpen, setStockOpen] = useState(entry === 'stock');

  function addItem(item) {
    onDirty();
    setItems(previous => [...previous, item]);
  }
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
      if (key === 'kind' && value !== 'work') {
        delete updated.split;
        delete updated.employeeId;
        delete updated.employee;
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
    if (busy) return;
    const formData = new FormData(event.currentTarget);
    const recommendations = editing ? null : recommendationValues(formData);
    const fields = Object.fromEntries(formData);
    setBusy(true);
    onBusy(true);
    setError('');
    try {
      const saved = await request(editing ? '/api/orders/' + editing.id : '/api/orders', editing ? 'PUT' : 'POST', {
        ...(!editing && { ...fields, ...bookingValues(fields), customerId, vehicleId, recommendationItems: recommendations }),
        promisedAt: fields.promisedAt,
        splitAuthor: fields.splitAuthor,
        dueOn: fields.dueOn,
        mileage: fields.mileage ? String(Number(fields.mileage)) : fields.mileage,
        serviceOn: fields.serviceOn,
        employeeId: Number(fields.employeeId ?? editing?.employeeId ?? 0),
        items: items.map(({ markup, employee, ...item }) => ({ ...item,
          employeeId: item.kind === 'work' && !item.split ? item.employeeId : undefined, quantity: quantityValue(item.quantity), price: item.kind === 'expense' ? 0 : Math.round(Number(item.price) * 100),
          cost: item.kind !== 'work' && item.cost != null && item.cost !== '' ? Math.round(Number(item.cost) * 100) : null,
          costOn: item.kind !== 'work' && item.cost != null && item.cost !== '' ? (item.costOn ?? '') : '', })),
      });
      onSave(saved);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
      setBusy(false);
    } finally {
      onBusy(false);
    }
  }

  return (
    <form className={editing ? "form order-editor stack" : "panel form intake-form stack"} ref={formRef}
      onChange={event => { if (!event.target.closest('.stock-picker')) onDirty(); }} onSubmit={submit}>
      <div className="fields">
        {!editing && <>
          <label>Клиент<input autoFocus name="customer" required maxLength={150} value={customerName} onChange={event => {
            setCustomerName(event.target.value);
            setCustomerId(0);
            setVehicleId(0);
          }} /></label>
          <label>Телефон<input name="phone" type="tel" maxLength={50} value={phone} onChange={event => {
            setPhone(event.target.value);
            setCustomerId(0);
            setVehicleId(0);
          }} /></label>
        </>}
      </div>
      {!editing && suggestions.length > 0 && <ul className="orders customer-suggestions" aria-label="Найденные клиенты">
        {suggestions.map(customer => <li key={customer.id}>
          <button type="button" onClick={() => {
            onDirty();
            setCustomerId(customer.id);
            setCustomerName(customer.name);
            setPhone(customer.phone);
            const cars = savedVehicles(orders.filter(order => order.customerId === customer.id));
            setVehicleId(cars.length === 1 ? cars[0].vehicleId : 0);
          }}>{customer.name}{customer.phone && <small>{customer.phone}</small>}</button>
        </li>)}
      </ul>}
      {!editing && <div className="fields">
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
      </div>}
      {!editing && <PreviousRecommendations orders={orders} customerId={customerId} vehicleId={vehicleId} />}
      {editing && !costMode && <div className="fields"><label>Механик по умолчанию<select name="employeeId" defaultValue={editing?.employeeId ?? 0}>
          <option value="0">Не назначен</option>
          {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
          {editing?.employeeId > 0 && !employees.some(employee => employee.id === editing.employeeId) &&
            <option value={editing.employeeId}>{editing.employee}</option>}
        </select></label></div>}
      <CatalogOptions id="car-makes" names={makes} />
      <CatalogOptions id="car-models" names={models} />
      <CatalogOptions id="order-parts" names={parts} />
      {!editing && <>
        <label>Причина обращения<textarea name="concern" required={!booking} maxLength={1000} rows={3} /></label>
        <details><summary>Рекомендации</summary><RecommendationFields busy={busy} onDirty={onDirty} /></details>
        <details open={booking ? true : undefined}><summary>Запись, выдача и пробег</summary>
          <BookingFields booking={booking} required={Boolean(booking)} busy={busy} />
          <div className="fields">
            <label>Обещанный срок выдачи<input name="promisedAt" type="datetime-local" /></label>
            <label>Пробег на визите, км<input name="mileage" type="number" min="0" max="99999999" step="1" /></label>
          </div>
        </details>
      </>}
      {(editing || items.length > 0) && <>
      {editing && <div className="actions">
        {costMode ? <button type="button" disabled={busy || items.length >= 100}
          onClick={() => addItem({ ...newItem(), kind: 'expense' })}>Добавить расход</button> : <>
          <button type="button" disabled={busy || items.length >= 100} aria-expanded={stockOpen}
            onClick={() => setStockOpen(value => !value)}>{stockOpen ? 'Скрыть поиск по складу' : 'Добавить со склада'}</button>
          <button type="button" disabled={busy || items.length >= 100} onClick={() => addItem({ ...newItem(), kind: 'part' })}>Добавить запчасть вручную</button>
        </>}
      </div>}
      {stockOpen && !costMode && <InventoryPicker items={items}
        originalItems={editing.status === 'cancelled' ? [] : editing.items} disabled={busy || items.length >= 100} onAdd={addItem} />}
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
          <label>Название<input autoFocus={i === newWorkIndex}
            required readOnly={Boolean(item.stockId)} maxLength={150} list={item.kind === 'part' ? 'order-parts' : undefined}
            value={item.name} onChange={e => changeItem(i, 'name', e.target.value)} /></label>
          {item.kind === 'work' && !item.split && <label>Механик для этой работы<select value={item.employeeId ?? 0}
            onChange={event => changeItem(i, 'employeeId', Number(event.target.value))}>
            <option value="0">Механик по умолчанию</option>
            {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
            {item.employeeId > 0 && !employees.some(employee => employee.id === item.employeeId) &&
              <option value={item.employeeId}>{item.employee}</option>}
          </select></label>}
          {item.unit === 'l'
            ? <label>Объём, л<input required inputMode="decimal" pattern="[0-9]+([.,][0-9]{1,3})?" value={item.quantity}
              onChange={e => changeItem(i, 'quantity', e.target.value)} /></label>
            : <label>Количество<input required type="number" min="1" max="10000" value={item.quantity}
              onChange={e => changeItem(i, 'quantity', e.target.value)} /></label>}
          {item.kind === 'part' && <>
            <label>Цена закупки за единицу, ₽<input type="number" min="0" max="1000000" step="0.01"
              value={item.cost ?? ''} onChange={e => changeItem(i, 'cost', e.target.value)} /></label>
            <label>Наценка, %<input type="number" min="-100" max="100000" step="0.01" disabled={!item.cost || Number(item.cost) === 0}
              value={item.markup ?? markupPercent(item)} onChange={e => changeItem(i, 'markup', e.target.value)} /></label>
          </>}
          <label>Цена продажи за единицу, ₽<input required type="number" min="0" max="1000000" step="0.01"
            value={item.price} onChange={e => changeItem(i, 'price', e.target.value)} /></label>
          {item.kind === 'work' && <WorkSplit item={item} employees={employees} defaultId={editing?.employeeId}
            onChange={split => { onDirty(); changeItem(i, 'split', split); }} />}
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
          <button type="button" disabled={busy} onClick={() => {
            onDirty();
            setItems(previous => previous.filter((_, index) => index !== i));
          }}>Удалить</button>
        </fieldset>
        );
      })}
      {!costMode && <p className="total">Итого {money.format(items.reduce((sum, item) => sum +
        itemAmount(Math.round(Number(item.price) * 100), quantityValue(item.quantity) || 0), 0) / 100)}</p>}
      </>}
      {error && <p className="error" role="alert">{error}</p>}
      {editing && !costMode && (editing.items.some(item => item.split) || items.some(item => item.split)) &&
        <label>Кто изменил распределение (необязательно)<input name="splitAuthor" maxLength={150} /></label>}
      <div className="actions draft-actions">
        {!costMode && <button type="button" disabled={busy || items.length >= 100} onClick={() => {
          setNewWorkIndex(items.length);
          addItem(newItem());
        }}>Добавить работу</button>}
        <button className="primary" disabled={busy}>{busy ? 'Сохранение…' : editing ? 'Сохранить изменения' : booking ? 'Сохранить запись' : 'Создать заказ'}</button>
        <button type="button" disabled={busy} onClick={onCancel}>Отмена</button>
      </div>
    </form>
  );
}

const orderPanes = {
  estimate: 'Работы и запчасти',
  payment: 'Оплата',
  vehicle: 'Приёмка и автомобиль',
  recommendations: 'Рекомендации',
  expenses: 'Расходы',
};

const orderViews = {
  all: 'Все', new: 'Новые', active: 'В работе', ready: 'К оплате',
  closed: 'Закрытые', cancelled: 'Отменённые',
};

function Orders({ customers, employees, onCustomer, orders, setOrders, loading, loadError, payments, paymentsError, onPayment, onPaymentDelete,
  initialOrder, initialBooking, onCalendar, navigationRef }) {
  const [selected, setSelected] = useState(initialOrder);
  const [creating, setCreating] = useState(Boolean(initialBooking));
  const [booking, setBooking] = useState(initialBooking);
  const [editing, setEditing] = useState(null);
  const [pane, setPane] = useState('estimate');
  const [entry, setEntry] = useState(null);
  const [dirty, setDirty] = useState(false);
  const [metadataVersion, setMetadataVersion] = useState(0);
  const [draftBusy, setDraftBusy] = useState(false);
  const [leave, setLeave] = useState(null);
  const dialog = useRef(null);
  const form = useRef(null);
  const afterSave = useRef(null);
  const focusPayment = useRef(false);
  const title = useRef(null);
  const [filter, setFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const current = orders.find(order => order.id === selected);
  const extraExpenses = current?.items.filter(item => item.kind === 'expense' && item.cost != null) ?? [];
  const hasEstimateItems = current?.items.some(item => item.kind !== 'expense');
  const mileageHistory = useMemo(() => mileageByVehicle(orders), [orders]);
  const currentPayments = payments?.filter(payment => payment.orderId === current?.id) ?? null;
  const paid = (currentPayments ?? []).reduce((sum, payment) => sum + payment.amount, 0);
  const closeBlocked = current && current.status !== 'closed' && current.total > 0 && currentPayments === null;
  const closeOnCredit = currentPayments !== null && paid < current?.total;

  const partialBlocked = currentPayments === null || paid <= 0 || paid >= current?.total;

  function saveOrder(updated) {
    setOrders(previous => previous.map(order => order.id === updated.id ? updated :
      order.vehicleId === updated.vehicleId ? { ...order, ...vehicleInfo(updated) } : order));
  }

  async function setStatus(status) {
    if (status === 'cancelled' && !window.confirm('Отменить заказ-наряд № ' + current.id + '?')) return;
    const credit = status === 'closed' && current.status !== 'closed' && closeOnCredit;
    if (credit && !window.confirm('Закрыть заказ в долг? Остаток к оплате ' + money.format((current.total - paid) / 100) + '.')) return;
    setSaving(true);
    setError('');
    try {
      const updated = await request('/api/orders/' + current.id, 'PATCH', { status, closeOnCredit: credit });
      setOrders(previous => previous.map(order => order.id === updated.id ? updated : order));
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
    } finally {
      setSaving(false);
    }
  }

  async function deleteOrder() {
    const id = current.id;
    if (!window.confirm('Удалить заказ-наряд № ' + id + ' без возможности восстановления?')) return;
    setSaving(true);
    setError('');
    try {
      await request('/api/orders/' + id, 'DELETE');
      setOrders(previous => previous.filter(order => order.id !== id));
      selectOrder(null);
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

  function resetDraft() {
    if (dirty && !editing && !creating) setMetadataVersion(version => version + 1);
    setEditing(null);
    setCreating(false);
    setBooking(null);
    setDirty(false);
    afterSave.current = null;
  }

  function navigate(action) {
    if (draftBusy || saving) return;
    if (dirty) {
      setLeave(() => action);
      return;
    }
    resetDraft();
    action();
  }

  useImperativeHandle(navigationRef, () => navigate);

  useEffect(() => {
    if (!dirty) return;
    function warn(event) {
      event.preventDefault();
      event.returnValue = '';
    }
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  useEffect(() => {
    if (leave) dialog.current.showModal();
    else dialog.current.close();
  }, [leave]);

  useEffect(() => {
    if (pane === 'payment' && focusPayment.current) {
      focusPayment.current = false;
      (document.getElementById('order-payment-amount') ?? document.getElementById('order-payments-title'))?.focus();
    }
  }, [pane]);

  useEffect(() => {
    if (!creating) title.current?.focus({ preventScroll: true });
  }, [selected, creating]);

  function selectOrder(id) {
    setSelected(id);
    setPane('estimate');
    setError('');
    window.scrollTo(0, 0);
  }

  function startEdit(mode) {
    setEntry(mode);
    if (mode === 'work' && current.items.length < 100) setDirty(true);
    setEditing(current);
  }

  function openPayment() {
    const focus = () => (document.getElementById('order-payment-amount') ?? document.getElementById('order-payments-title'))?.focus();
    if (pane === 'payment') {
      focus();
      return;
    }
    navigate(() => {
      focusPayment.current = true;
      setPane('payment');
    });
  }

  function saveDraft(updated) {
    if (creating) {
      onCustomer({ id: updated.customerId, name: updated.customer, phone: updated.phone });
      setOrders(previous => [updated, ...previous]);
      selectOrder(updated.id);
    } else {
      saveOrder(updated);
    }
    const action = afterSave.current;
    resetDraft();
    if (action) action();
    else if (creating && booking) onCalendar(updated.visitAt.slice(0, 10));
  }

  const draftProps = {
    customers, employees, orders, formRef: form, onSave: saveDraft,
    onDirty: () => setDirty(true),
    onBusy: busy => { setDraftBusy(busy); if (!busy) afterSave.current = null; },
    onCancel: () => navigate(booking ? () => onCalendar() : () => {}),
  };
  const metadataProps = {
    order: current, formRef: form, onDirty: draftProps.onDirty, onBusy: draftProps.onBusy,
    onSave(updated) {
      saveOrder(updated);
      setDirty(false);
      afterSave.current?.();
    },
  };
  const matchesView = (order, view) => view === 'all' || order.status === view || (view === 'ready' && order.status === 'partial');
  const query = filter.trim().toLowerCase();
  const matches = orders.filter(order => [order.id, order.customer, order.phone, order.car, order.plate, order.vin]
    .some(value => String(value ?? '').toLowerCase().includes(query)));
  const visible = ordersByStatus(matches, 'all').filter(order => matchesView(order, statusFilter));

  return <>
    {creating ? <>
      <div className="heading workspace-heading">
        <h1>{booking ? 'Запись на визит' : 'Новый заказ-наряд'}</h1>
        <button type="button" onClick={() => navigate(booking ? () => onCalendar() : () => selectOrder(null))}>
          {booking ? 'К календарю' : 'К списку заказов'}
        </button>
      </div>
      <OrderForm {...draftProps} booking={booking} />
    </> : !current ? <>
      <div className="heading workspace-heading">
        <h1 ref={title} tabIndex={-1}>Заказ-наряды</h1>
        <button type="button" className="primary" disabled={loading} onClick={() => setCreating(true)}>+ Новый заказ</button>
      </div>
      <section className="panel order-list stack" aria-label="Список заказ-нарядов">
        <label className="workspace-search">Поиск заказов<input type="search" placeholder="Клиент, телефон, автомобиль, госномер, VIN или №"
          value={filter} onChange={event => setFilter(event.target.value)} /></label>
        <div className="view-switcher" role="group" aria-label="Статус заказов">
          {Object.entries(orderViews).map(([view, label]) => <button type="button" key={view}
            aria-pressed={statusFilter === view} onClick={() => setStatusFilter(view)}>
            {label} <span>{matches.filter(order => matchesView(order, view)).length}</span>
          </button>)}
        </div>
        {loadError ? <p className="error" role="alert">Не удалось загрузить заказ-наряды.</p> :
          loading ? <p role="status">Загрузка…</p> : visible.length === 0 ?
            <p>{query || statusFilter !== 'all' ? 'Заказы не найдены.' : 'Заказ-нарядов пока нет.'}</p> :
            <ul className="orders workspace-orders">{visible.map(order => {
              const latestMileage = mileageHistory.get(order.vehicleId)?.[0];
              return (
              <li key={order.id}>
                <button type="button" onClick={() => selectOrder(order.id)}>
                  <span><strong>{order.car}</strong><small>№ {order.id} · {order.customer}{order.plate && ' · ' + order.plate}</small>
                    {latestMileage && <small>Последний пробег {formatMileage(latestMileage.mileage)} · {calendarDate.format(latestMileage.timestamp)}</small>}
                  </span>
                  <span className="order-list-date"><small>{order.promisedAt ? 'Выдача' : 'Создан'}</small>
                    {order.promisedAt ? order.promisedAt.replace('T', ' ') : date.format(new Date(order.createdAt))}</span>
                  <strong className="order-list-total">{money.format(order.total / 100)}</strong>
                  <OrderStatus status={order.status} />
                </button>
              </li>
              );
            })}</ul>}
      </section>
    </> : <div className="order-workspace stack">
      <div className="actions workspace-path">
        <button type="button" onClick={() => navigate(() => selectOrder(null))}>← К заказам</button>
        <span className="muted">Заказ № {current.id} · {date.format(new Date(current.createdAt))}</span>
      </div>
      <header className="panel order-hero stack">
        <div className="heading">
          <div className="stack order-identity">
            <h1 ref={title} tabIndex={-1}>{current.car}{current.plate && ' · ' + current.plate}</h1>
            <p>{current.customer}{current.phone && ' · ' + current.phone}{current.vin && ' · VIN ' + current.vin}</p>
          </div>
          <OrderStatus status={current.status} />
        </div>
        {current.concern && <p className="order-concern">{current.concern}</p>}
        <div className="order-facts">
          <div><small>Итого</small><strong>{money.format(current.total / 100)}</strong></div>
          {currentPayments !== null && <div><small>{paid > current.total ? 'Переплата' : 'К оплате'}</small>
            <strong>{money.format(Math.abs(current.total - paid) / 100)}</strong></div>}
          {current.promisedAt && <div><small>Выдача</small><strong>{current.promisedAt.replace('T', ' ')}</strong></div>}
          {current.visitAt && <div><small>{current.workPost ? 'Визит · пост ' + current.workPost : 'Визит'}</small>
            <strong>{current.visitAt.replace('T', ' ')}{current.visitEndAt && ' — ' + (current.visitEndAt.slice(0, 10) === current.visitAt.slice(0, 10)
              ? current.visitEndAt.slice(11) : current.visitEndAt.replace('T', ' '))}</strong></div>}
          {current.closedAt && <div><small>Закрыт</small><strong>{date.format(new Date(current.closedAt))}</strong></div>}
        </div>
        <div className="actions">
          {current.status === 'new' && <button type="button" className="primary" disabled={saving}
            onClick={() => navigate(() => setStatus('active'))}>Начать работу</button>}
          {current.status === 'active' && <button type="button" className="primary" disabled={saving}
            onClick={() => navigate(() => setStatus('ready'))}>Отметить готовым</button>}
          {['ready', 'partial'].includes(current.status) && !closeBlocked && <button type="button" className={closeOnCredit ? undefined : 'primary'} disabled={saving}
            onClick={() => navigate(() => setStatus('closed'))}>{closeOnCredit ? 'Закрыть в долг' : 'Закрыть заказ'}</button>}
          {currentPayments !== null && <button type="button" className={['ready', 'partial'].includes(current.status) && closeOnCredit ? 'primary' : undefined}
            onClick={openPayment}>Принять оплату</button>}
          <button type="button" onClick={() => navigate(() => requestAnimationFrame(() => window.print()))}>Печать</button>
          <details className="order-status-menu">
            <summary>Изменить статус</summary>
            <label className="visually-hidden" htmlFor="order-status">Статус заказа</label>
            <select id="order-status" disabled={saving || draftBusy} value={current.status}
              onChange={event => { const status = event.target.value; navigate(() => setStatus(status)); }}>
              {Object.entries(statuses).map(([value, name]) => <option key={value} value={value}
                disabled={(value === 'closed' && closeBlocked) || (value === 'partial' && partialBlocked)}>{name}</option>)}
            </select>
          </details>
          <button type="button" disabled={saving || draftBusy} onClick={() => navigate(deleteOrder)}>Удалить заказ-наряд</button>
        </div>
        {error && <p className="error" role="alert">{error}</p>}
      </header>
      <WorkOrderPrint order={current} payments={currentPayments} paid={paid} />
      <div className="view-switcher workspace-tabs" role="group" aria-label="Разделы заказ-наряда">
        {Object.entries(orderPanes).map(([key, label]) => <button type="button" key={key} aria-pressed={pane === key}
          aria-controls={'order-pane-' + key} onClick={() => { if (pane !== key) navigate(() => setPane(key)); }}>{label}</button>)}
      </div>
      <section id="order-pane-estimate" className="panel stack" hidden={pane !== 'estimate'}>
        <div className="heading section-heading">
          <h2>Работы и запчасти</h2>
          {!editing && <div className="actions">
            <button type="button" className="primary" disabled={saving || current.items.length >= 100}
              onClick={() => startEdit('work')}>+ Работа</button>
            <button type="button" disabled={saving || current.items.length >= 100} onClick={() => startEdit('stock')}>+ Запчасть</button>
            {hasEstimateItems && <button type="button" disabled={saving}
              onClick={() => startEdit('positions')}>{current.items.some(item => item.kind === 'work') ? 'Редактировать работы, запчасти и механиков' : 'Редактировать запчасти'}</button>}
          </div>}
        </div>
        {editing && pane === 'estimate' ? <OrderForm {...draftProps} editing={editing} entry={entry} /> : <>
          <OrderWork order={current} showSummary={false} />
          {current.splitHistory?.length > 0 && <details><summary>История распределения оплаты</summary>
            {current.splitHistory.map((revision, i) => <div key={i}>
              <strong>До изменения {date.format(new Date(revision.at))} · {revision.author || 'Автор не указан'}</strong>
              {revision.works?.map((work, j) => <p key={j}>{work.name} · {splitLabel(work.split)}</p>) ?? <p>Без распределения</p>}
            </div>)}
          </details>}
          {hasEstimateItems && <div className="actions">
            <button type="button" className="primary" disabled={saving || current.items.length >= 100}
              onClick={() => startEdit('work')}>+ Работа</button>
          </div>}
          {(current.approval || hasEstimateItems) &&
            <section className="estimate-approval actions" aria-label="Согласование сметы">
              {current.approval && <p className={current.approval.current ? '' : 'error'}>
                {current.approval.current ? 'Смета согласована' : 'Смета изменилась. Ранее согласовано'} · {date.format(new Date(current.approval.at))} · {money.format(current.approval.amount / 100)}
              </p>}
              {!current.approval?.current && hasEstimateItems &&
                !['closed', 'cancelled'].includes(current.status) &&
                <button type="button" disabled={saving} onClick={approve}>Отметить смету согласованной</button>}
            </section>}
        </>}
      </section>
      <div id="order-pane-payment" className="panel" hidden={pane !== 'payment'}>
        <OrderPayments key={'payment-' + current.id} order={current} payments={currentPayments} paid={paid}
          loadError={paymentsError} onSave={onPayment} onDelete={onPaymentDelete} onOrderSave={saveOrder} />
      </div>
      <section id="order-pane-vehicle" className="panel stack" key={'vehicle-' + current.id} hidden={pane !== 'vehicle'}>
        <h2>Приёмка и автомобиль</h2>
        <MileageHistory readings={mileageHistory.get(current.vehicleId) ?? []} />
        {pane === 'vehicle' && <PreviousRecommendations orders={orders} customerId={current.customerId} vehicleId={current.vehicleId} current={current} />}
        {pane === 'vehicle' && <OrderFields key={metadataVersion} {...metadataProps} includeBooking fields={[
          ...vehicleFields,
          { name: 'promisedAt', label: 'Обещанный срок выдачи', type: 'datetime-local' },
          { name: 'mileage', label: 'Пробег на визите, км', type: 'number', min: 0, max: 99999999, step: 1 },
          { name: 'serviceOn', label: 'Следующее ТО', type: 'date' },
          { name: 'concern', label: 'Причина обращения', type: 'textarea', maxLength: 1000 },
        ]} />}
      </section>
      <section id="order-pane-recommendations" className="panel stack" key={'recommendations-' + current.id} hidden={pane !== 'recommendations'}>
        <h2>Рекомендации клиенту</h2>
        {pane === 'recommendations' && <OrderFields key={metadataVersion} {...metadataProps} includeRecommendations />}
      </section>
      <section id="order-pane-expenses" className="panel stack" hidden={pane !== 'expenses'}>
        <div className="heading section-heading">
          <h2>Расходы</h2>
          {!editing && <button type="button" disabled={saving} onClick={() => startEdit('expenses')}>Редактировать расходы</button>}
        </div>
        <p className="total">Прочие расходы {money.format(extraExpenses.reduce((sum, item) => sum + itemAmount(item.cost, item.quantity), 0) / 100)}</p>
        {editing && pane === 'expenses' ? <OrderForm {...draftProps} editing={editing} costMode /> :
          <ul className="items">{extraExpenses.map((item, index) =>
            <li key={index}><span>{item.name}<small>{item.unit === 'l' ? quantityLabel(item.quantity, item.unit) : item.quantity} × {money.format(item.cost / 100)}</small></span>
              <strong>{money.format(itemAmount(item.cost, item.quantity) / 100)}</strong></li>)}</ul>}
      </section>
    </div>}
    <dialog ref={dialog} className="draft-dialog" aria-labelledby="draft-title"
      onCancel={event => { event.preventDefault(); setLeave(null); }}>
      <h2 id="draft-title">Сохранить изменения?</h2>
      <p>В заказе есть несохранённые изменения.</p>
      <div className="actions">
        <button type="button" className="primary" onClick={() => {
          const action = leave;
          setLeave(null);
          requestAnimationFrame(() => {
            if (!form.current?.reportValidity()) return;
            afterSave.current = action;
            form.current.requestSubmit();
          });
        }}>Сохранить</button>
        <button type="button" onClick={() => { resetDraft(); setLeave(null); leave?.(); }}>Отбросить</button>
        <button type="button" autoFocus onClick={() => setLeave(null)}>Продолжить редактирование</button>
      </div>
    </dialog>
  </>;
}

function OrderPayments({ order, payments, paid, loadError, onSave, onDelete, onOrderSave }) {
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
    if (operation) requestAnimationFrame(() => document.getElementById('order-payment-reason')?.focus());
  }

  async function deletePayment(payment) {
    if (busy || !window.confirm('Удалить ошибочную оплату ' + money.format(payment.amount / 100) + '?')) return;
    setBusy(true);
    setError('');
    try {
      const query = new URLSearchParams({ orderId: order.id, paymentId: payment.id });
      onDelete(await request('/api/payments?' + query, 'DELETE'));
      if (originalId === payment.id) correctPayment({ id: '' }, '');
    } catch (err) {
      setError(err instanceof TypeError ? 'Связь с сервером прервалась. Повторите удаление.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    const payload = {
      orderId: order.id, paidOn, amount: kind === 'void' ? original.amount : Math.round(Number(amount) * 100),
      ...(kind && { kind, originalId, reason }),
    };
    if (!pending.current || Object.keys(payload).some(key => pending.current[key] !== payload[key]) || pending.current.kind !== payload.kind) {
      pending.current = { ...payload, id: newRequestId() };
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
          {order.status === 'closed' && balance > 0 &&
            <p className="error">По закрытому заказу осталась доплата.</p>}
          <form className="stack" onSubmit={submit}>
            {kind && original && <p>{kind === 'void' ? 'Сторно' : 'Возврат'} · платёж от {original.paidOn} · {money.format(original.amount / 100)}</p>}
            <div className="fields">
              {kind && <>
                <label>Причина<input id="order-payment-reason" required maxLength={250} disabled={busy} value={reason} onChange={event => setReason(event.target.value)} /></label>
              </>}
              {kind !== 'void' && <label>Сумма, ₽<input id="order-payment-amount" required type="number" min="0.01" max={original ? original.available / 100 : 1000000000000} step="0.01"
                disabled={busy} value={amount} onChange={event => setAmount(event.target.value)} /></label>}
              <label>Дата операции<input required type="date" disabled={busy}
                value={paidOn} onChange={event => setPaidOn(event.target.value)} /></label>
            </div>
            {error && <p className="error" role="alert">{error}</p>}
            <div className="actions">
              <button type="submit" className="primary" disabled={busy || (kind && !original)}>{kind ? 'Сохранить корректировку' : 'Записать оплату'}</button>
              {!kind && balance > 0 && <button type="button" disabled={busy} onClick={() => setAmount(String(balance / 100))}>Внести остаток</button>}
              {kind && <button type="button" disabled={busy} onClick={() => correctPayment({ id: '' }, '')}>Отмена</button>}
            </div>
          </form>
          {payments.length > 0 && <ul className="items payment-history">{payments.map(payment => {
            const eligible = originals.find(item => item.id === payment.id);
            return <li key={payment.id}>
              <span>{calendarDate.format(new Date(payment.paidOn + 'T00:00:00'))}
                {payment.kind && <small>{payment.kind === 'void' ? 'Сторно' : 'Возврат'} · {payment.reason}</small>}</span>
              <strong>{money.format(payment.amount / 100)}</strong>
              {eligible && <div className="actions">
                <button type="button" disabled={busy} onClick={() => correctPayment(payment, 'refund')}>Возврат</button>
                {eligible.amount === eligible.available && <>
                  <button type="button" disabled={busy} onClick={() => correctPayment(payment, 'void')}>Сторно</button>
                  <button type="button" disabled={busy} aria-label="Удалить ошибочную оплату" title="Удалить ошибочную оплату"
                    onClick={() => deletePayment(payment)}>×</button>
                </>}
              </div>}
            </li>;
          })}</ul>}
        </>}
    </section>
  );
}

function OrderWork({ order, includeExpenses = false, showSummary = true }) {
  const items = order.items.filter(item => includeExpenses || item.kind !== 'expense');
  return (
    <>
      {showSummary && <h3>Работы и запчасти</h3>}
      {items.length === 0 && <p className="muted">Работы и запчасти ещё не добавлены.</p>}
      <ul className="items">{items.map((item, index) => (
        <li key={index}>
          <span>{item.name}<small>{item.stockId ? 'Со склада' : item.kind === 'work' ? 'Работа' : item.kind === 'part' ? 'Запчасть' : 'Расход'} · {item.unit === 'l' ? quantityLabel(item.quantity, item.unit) : item.quantity} × {money.format((item.kind === 'expense' ? item.cost : item.price) / 100)}</small>
            {item.kind === 'work' && <small>{item.split ? splitLabel(item.split) : 'Исполнитель: ' + ((item.employeeId ? item.employee : order.employee) || 'Не указан')}</small>}
          </span>
          <strong>{money.format(itemAmount(item.kind === 'expense' ? item.cost : item.price, item.quantity) / 100)}</strong>
        </li>
      ))}</ul>
      {showSummary && <p className="total">Итого {money.format(order.total / 100)}</p>}
    </>
  );
}

function WorkOrderPrint({ order, payments, paid }) {
  const workItems = order.items.filter(item => item.kind === 'work');
  const parts = order.items.filter(item => item.kind === 'part');
  const workTotal = workItems.reduce((sum, item) => sum + item.price * item.quantity, 0);
  const partsTotal = parts.reduce((sum, item) => sum + itemAmount(item.price, item.quantity), 0);
  const balance = order.total - paid;

  return <article className="print-document" aria-label={'Печатная форма заказ-наряда № ' + order.id}>
    <header className="print-header">
      <div>
        <p className="print-kicker">Заказ-наряд</p>
        <h1>№ {order.id}</h1>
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
        {order.mileage && <p>Пробег · {formatMileage(order.mileage)}</p>}
      </div>
    </section>

    {order.concern && <section className="print-section">
      <h2>Причина обращения</h2>
      <p className="print-prewrap">{order.concern}</p>
    </section>}
    {order.recommendationItems.length > 0 && <section className="print-section">
      <h2>Рекомендации клиенту</h2>
      <RecommendationList items={order.recommendationItems} showStatus={false} />
    </section>}
    {order.promisedAt && <p className="print-promised">Срок выдачи · {order.promisedAt.replace('T', ' ')}</p>}

    {workItems.length > 0 && <section className="print-section">
      <h2>Работы и услуги</h2>
      <table>
        <thead><tr><th>№</th><th>Наименование</th><th>Кол-во</th><th>Цена, ₽</th><th>Сумма, ₽</th></tr></thead>
        <tbody>{workItems.map((item, index) => <tr key={index}>
          <td>{index + 1}</td><td>{item.name}</td><td>{item.unit === 'l' ? quantityLabel(item.quantity, item.unit) : item.quantity}</td>
          <td>{money.format(item.price / 100)}</td><td>{money.format(item.price * item.quantity / 100)}</td>
        </tr>)}</tbody>
        <tfoot><tr><th colSpan="4">Итого по работам</th><th>{money.format(workTotal / 100)}</th></tr></tfoot>
      </table>
    </section>}

    {parts.length > 0 && <section className="print-section">
      <h2>Запчасти и материалы</h2>
      <table>
        <thead><tr><th>№</th><th>Наименование</th><th>Кол-во</th><th>Цена, ₽</th><th>Сумма, ₽</th></tr></thead>
        <tbody>{parts.map((item, index) => <tr key={index}>
          <td>{index + 1}</td><td>{item.name}</td><td>{item.unit === 'l' ? quantityLabel(item.quantity, item.unit) : item.quantity}</td>
          <td>{money.format(item.price / 100)}</td><td>{money.format(itemAmount(item.price, item.quantity) / 100)}</td>
        </tr>)}</tbody>
        <tfoot><tr><th colSpan="4">Итого по запчастям и материалам</th><th>{money.format(partsTotal / 100)}</th></tr></tfoot>
      </table>
    </section>}

    {workItems.length === 0 && parts.length === 0 && <p className="print-note">Работы и запчасти пока не добавлены.</p>}
    <section className="print-totals">
      <div><span>Работы</span><strong>{money.format(workTotal / 100)}</strong></div>
      <div><span>Запчасти и материалы</span><strong>{money.format(partsTotal / 100)}</strong></div>
      <div className="print-total"><span>Итого по заказ-наряду</span><strong>{money.format(order.total / 100)}</strong></div>
      {payments !== null && <>
        <div><span>Получено</span><strong>{money.format(paid / 100)}</strong></div>
        <div><span>{balance < 0 ? 'Переплата' : 'Остаток к оплате'}</span><strong>{money.format(Math.abs(balance) / 100)}</strong></div>
      </>}
    </section>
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
                <button type="button" onClick={async () => {
                  if (!window.confirm('Удалить из автопарка ' + vehicleLabel(vehicle) + '? История заказов сохранится.')) return;
                  try {
                    await request('/api/vehicles/' + vehicleId, 'DELETE', { customerId: history.id });
                    onVehicleSave({ ...vehicle, vehicleArchived: true });
                    setHistory(previous => previous?.id !== history.id ? previous : { ...previous, orders: previous.orders.map(order =>
                      order.vehicleId === vehicleId ? { ...order, vehicleArchived: true } : order) });
                    setVehicleId(0);
                  } catch (err) {
                    setError(err.message);
                  }
                }}>Удалить из автопарка</button>
                <p>{vehicle.plate ? 'Госномер ' + vehicle.plate : 'Госномер не указан'}</p>
                <OrderFields key={vehicleId + '/' + vehicle.vin + '/' + vehicle.car + '/' + vehicle.plate} order={vehicle}
                  fields={vehicleFields} onSave={updated => {
                    onVehicleSave(updated);
                    setHistory(previous => ({ ...previous, orders: previous.orders.map(order =>
                      order.vehicleId === updated.vehicleId ? { ...order, ...vehicleInfo(updated) } : order) }));
                  }} />
                <MileageHistory readings={mileageByVehicle(serviceOrders).get(vehicleId) ?? []} />
              </div>}
              <section aria-labelledby="service-history-title">
                <h3 id="service-history-title">История обслуживания</h3>
                {serviceOrders.length === 0 ? <p>Заказ-нарядов пока нет.</p> : serviceOrders.map(order => (
                  <details className="history-order" key={order.id} open={serviceOrders.length === 1}>
                    <summary>№ {order.id} · {order.car} · <OrderStatus status={order.status} /></summary>
                    <p>{date.format(new Date(order.createdAt))}{order.plate && ' · ' + order.plate}</p>
                    {order.mileage && <p>Пробег на визите · {formatMileage(order.mileage)}</p>}
                    <OrderWork order={order} includeExpenses />
                    {order.recommendationItems.length > 0 && <section className="stack">
                      <h4>Рекомендации</h4>
                      <RecommendationList items={order.recommendationItems} />
                    </section>}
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
  const visible = ordersByStatus(orders.filter(order => order.items.some(item => item.kind === 'work' && workEmployees(order, item).includes(employee.id))), statusFilter);

  return (
    <section className="panel employee-orders">
      <h2>Заказ-наряды сотрудника</h2>
      <StatusFilter value={statusFilter} onChange={setStatusFilter} />
      {loadError ? <p className="error" role="alert">Не удалось загрузить заказ-наряды.</p> : loading ? (
        <p role="status">Загрузка…</p>
      ) : visible.length === 0 ? <p>Заказ-нарядов по этому фильтру нет.</p> : visible.map(order => (
        <details className="history-order" key={order.id}>
          <summary>№ {order.id} · {order.car} · <OrderStatus status={order.status} /></summary>
          <p>{date.format(new Date(order.createdAt))} · {order.customer}{order.plate && ' · ' + order.plate}</p>
          <OrderWork order={{ ...order, items: order.items.filter(item => item.kind === 'work' && workEmployees(order, item).includes(employee.id)) }} showSummary={false} />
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
  const cashCosts = costs.reduce((sum, item) => sum + itemAmount(item.cost, item.quantity), 0);
  const parts = closedOrders.flatMap(order => order.items.filter(item => item.kind === 'part'));
  const knownCostParts = parts.filter(item => item.cost != null);
  const partSales = knownCostParts.reduce((sum, item) => sum + itemAmount(item.price, item.quantity), 0);
  const partPurchases = knownCostParts.reduce((sum, item) => sum + itemAmount(item.cost, item.quantity), 0);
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
            const payroll = accruals.filter(entry => entry.orderId === order.id);
            const assignedEmployees = new Set(order.items.filter(item => item.kind === 'work')
              .flatMap(item => workEmployees(order, item)).filter(Boolean));
            const missing = order.items.some(item => item.kind === 'part' && item.cost == null) ||
              (payroll.length < assignedEmployees.size || payroll.some(entry => entry.rate == null));
            const cost = order.items.reduce((sum, item) => sum + itemAmount(item.cost, item.quantity), 0);
            const orderParts = order.items.filter(item => item.kind === 'part' && item.cost != null);
            const partSale = orderParts.reduce((sum, item) => sum + itemAmount(item.price, item.quantity), 0);
            const partCost = orderParts.reduce((sum, item) => sum + itemAmount(item.cost, item.quantity), 0);
            const partRate = partCost > 0 ? (partSale - partCost) / partCost * 100 : null;
            return <li key={order.id}><span>Заказ № {order.id} · {order.car}</span>
              <strong>{missing ? 'Не хватает себестоимости или начислений' : money.format((order.total - cost - payroll.reduce((sum, entry) => sum + entry.amount, 0)) / 100)}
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
  calendar: 'Календарь',
  customers: 'Клиенты',
  inventory: 'Склад',
  service: 'Напоминания о ТО',
  debts: 'Долги клиентов',
  employees: 'Сотрудники',
  payroll: 'Зарплата',
  income: 'Доходы',
  settings: 'Настройки',
};

function App({ restored, onRestored }) {
  const [section, setSection] = useState(restored ? 'settings' : 'orders');
  const backupReminder = useBackupReminder();
  const orderNavigation = useRef(null);
  const [orderLink, setOrderLink] = useState({ id: null, version: 0 });
  const [calendarDay, setCalendarDay] = useState(() => localDateValue(new Date()));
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

  function removePayment({ id, orderId, orderStatus }) {
    setOrders(previous => previous.map(order => order.id === orderId
      ? { ...order, status: orderStatus }
      : order));
    setPayments(previous => previous.filter(payment => payment.id !== id || payment.orderId !== orderId));
  }

  function updateCustomer(customer) {
    setCustomers(previous => previous.some(item => item.id === customer.id)
      ? previous.map(item => item.id === customer.id ? customer : item)
      : [...previous, customer]);
    setOrders(previous => previous.map(order => order.customerId === customer.id
      ? { ...order, customer: customer.name, phone: customer.phone }
      : order));
  }

  function changeSection(next) {
    if (next === section) return;
    if (section === 'orders' && orderNavigation.current) orderNavigation.current(() => setSection(next));
    else setSection(next);
  }

  function openOrder(id) {
    setOrderLink(previous => ({ id, version: previous.version + 1 }));
    setSection('orders');
  }

  function bookVisit(booking) {
    setOrderLink(previous => ({ id: null, version: previous.version + 1, booking }));
    setSection('orders');
  }

  return (
    <>
      <header className="topbar">
        <div className="brand"><strong className="brand-mark">MPD</strong> Service</div>
        <nav className="sections" aria-label="Разделы приложения">
          {Object.entries(sections).map(([key, label]) => (
            <button key={key} type="button" aria-pressed={section === key} onClick={() => changeSection(key)}>
              {label}
              {key === 'settings' && backupReminder.due && <>
                <span className="nav-notice" aria-hidden="true" />
                <span className="visually-hidden"> · Пора сделать резервную копию</span>
              </>}
            </button>
          ))}
        </nav>
      </header>
      <main>
        {directoryError && section !== 'settings' && section !== 'income' && section !== 'debts' && <p className="error" role="alert">{directoryError}</p>}
        <div hidden={section !== 'orders'}><Orders key={orderLink.version} initialOrder={orderLink.id} initialBooking={orderLink.booking}
          onCalendar={day => { if (day) setCalendarDay(day); setSection('calendar'); }} navigationRef={orderNavigation} customers={customers} employees={employees} onCustomer={updateCustomer}
          orders={orders} setOrders={setOrders} loading={ordersLoading} loadError={ordersError}
          payments={payments} paymentsError={paymentsError} onPayment={addPayment} onPaymentDelete={removePayment} /></div>
        {section === 'calendar' && <Calendar orders={orders} day={calendarDay} onDay={setCalendarDay}
          loading={ordersLoading} loadError={ordersError} onCreate={bookVisit} onOrder={openOrder}
          onSave={updated => setOrders(previous => previous.map(order => order.id === updated.id ? updated : order))} />}
        {section === 'income' && <>
          <div className="heading"><h1>Доходы</h1></div>
          <PeriodReport orders={orders} payments={payments} error={paymentsError} />
        </>}
        {section === 'debts' && <Debts orders={orders} payments={payments} loading={ordersLoading}
          error={ordersError || paymentsError} onOrder={openOrder} />}
        {section === 'service' && <Service orders={orders} loading={ordersLoading} loadError={ordersError} onOrder={openOrder} />}
        {section === 'inventory' && <Inventory onDelete={id => setOrders(previous => previous.map(order =>
          order.items.some(item => item.stockId === id)
            ? { ...order, items: order.items.map(item => item.stockId === id ? { ...item, stockId: 0 } : item) }
            : order))} />}
        {section === 'customers' && <Customers customers={customers} onSave={updateCustomer} onVehicleSave={vehicle =>
          setOrders(previous => previous.map(order => order.vehicleId === vehicle.vehicleId ? { ...order, ...vehicleInfo(vehicle) } : order))
        } />}
        {section === 'employees' && <Employees employees={employees} orders={orders} loading={ordersLoading} loadError={ordersError} onSave={employee => setEmployees(previous => [...previous, employee])} />}
        {section === 'payroll' && <Payroll employees={employees} orders={orders} onOrder={openOrder} />}
        {section === 'settings' && <Settings reminder={backupReminder} restored={restored} onRestored={onRestored} />}
      </main>
    </>
  );
}

function CRM() {
  const [restoreCount, setRestoreCount] = useState(0);
  return <App key={restoreCount} restored={restoreCount > 0} onRestored={() => setRestoreCount(count => count + 1)} />;
}

createRoot(document.getElementById('root')).render(<CRM />);
