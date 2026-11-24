import React, { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

const statuses = {
  new: 'Новый',
  active: 'В работе',
  ready: 'Готов',
  closed: 'Закрыт',
  cancelled: 'Отменён',
};

const statusOrder = Object.keys(statuses);
const statusFilters = {
  all: 'Все статусы',
  new: 'Новые',
  active: 'В работе',
  ready: 'Готовые',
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

const money = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB' });
const date = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium', timeStyle: 'short' });
const calendarDate = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium' });
const newItem = () => ({ name: '', kind: 'work', quantity: 1, price: '' });

async function request(path, method = 'GET', body) {
  const response = await fetch(path, {
    method,
    ...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error);
  return data;
}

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

function OrderForm({ customers, employees, orders, editing, onSave, onCancel }) {
  const [customerName, setCustomerName] = useState('');
  const [phone, setPhone] = useState('');
  const [customerId, setCustomerId] = useState(0);
  const [carMake, setCarMake] = useState('');
  const suggestions = !customerId && (customerName.trim() || phone.trim())
    ? customers.filter(customer => customerMatches(customer, phone.trim() || customerName)).slice(0, 8)
    : [];
  const [items, setItems] = useState(() => editing?.items.length
    ? editing.items.map(item => ({ ...item, price: item.price / 100 }))
    : [newItem()]);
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
    setItems(items.map((item, i) => i === index ? { ...item, [key]: value } : item));
  }

  async function submit(event) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError('');
    try {
      const saved = await request(editing ? '/api/orders/' + editing.id : '/api/orders', editing ? 'PUT' : 'POST', {
        ...(!editing && { ...fields, customerId }),
        employeeId: Number(fields.employeeId),
        items: items.map(item => ({ ...item, quantity: Number(item.quantity), price: Math.round(Number(item.price) * 100) })),
      });
      onSave(saved);
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
      setBusy(false);
    }
  }

  return (
    <form className="panel form" onSubmit={submit}>
      <h2>{editing ? 'Редактирование заказ-наряда № ' + editing.id : 'Новый заказ-наряд'}</h2>
      {editing && <p>{editing.customer} · {editing.car}</p>}
      <div className="fields">
        {!editing && <>
          <label>Клиент<input name="customer" required maxLength={150} value={customerName} onChange={event => {
            setCustomerName(event.target.value);
            setCustomerId(0);
          }} /></label>
          <label>Телефон<input name="phone" type="tel" maxLength={50} value={phone} onChange={event => {
            setPhone(event.target.value);
            setCustomerId(0);
          }} /></label>
          <label>Марка автомобиля<input name="carMake" list="car-makes" required maxLength={150}
            value={carMake} onChange={event => setCarMake(event.target.value)} /></label>
          <label>Модель автомобиля<input name="carModel" list="car-models" required maxLength={150} /></label>
          <label>Госномер<input name="plate" maxLength={30} /></label>
        </>}
        <label>Исполнитель<select name="employeeId" defaultValue={editing?.employeeId ?? 0}>
          <option value="0">Не назначен</option>
          {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
          {editing?.employeeId > 0 && !employees.some(employee => employee.id === editing.employeeId) &&
            <option value={editing.employeeId}>{editing.employee}</option>}
        </select></label>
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
      <h3>Работы и запчасти</h3>
      {items.map((item, i) => (
        <fieldset key={i} className="line">
          <legend>Позиция {i + 1}</legend>
          <label>Тип<select value={item.kind} onChange={e => changeItem(i, 'kind', e.target.value)}>
            <option value="work">Работа</option>
            <option value="part">Запчасть</option>
          </select></label>
          <label>Название<input required maxLength={150} list={item.kind === 'part' ? 'order-parts' : undefined}
            value={item.name} onChange={e => changeItem(i, 'name', e.target.value)} /></label>
          <label>Количество<input required type="number" min="1" max="10000" value={item.quantity} onChange={e => changeItem(i, 'quantity', e.target.value)} /></label>
          <label>Цена, ₽<input required type="number" min="0" max="1000000" step="0.01" value={item.price} onChange={e => changeItem(i, 'price', e.target.value)} /></label>
          <button type="button" disabled={items.length === 1} onClick={() => setItems(items.filter((_, index) => index !== i))}>Удалить</button>
        </fieldset>
      ))}
      <button type="button" disabled={items.length >= 100} onClick={() => setItems([...items, newItem()])}>Добавить позицию</button>
      <p className="total">Итого {money.format(items.reduce((sum, item) => sum + Math.round(Number(item.price) * 100) * Number(item.quantity), 0) / 100)}</p>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions">
        <button className="primary" disabled={busy}>Сохранить</button>
        <button type="button" disabled={busy} onClick={onCancel}>Отмена</button>
      </div>
    </form>
  );
}

function Orders({ customers, employees, onCustomer, orders, setOrders, loading, loadError }) {
  const [selected, setSelected] = useState(null);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState(null);
  const [filter, setFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const current = orders.find(order => order.id === selected);

  async function setStatus(status) {
    if (status === 'cancelled' && !window.confirm('Отменить заказ-наряд № ' + current.id + '?')) return;
    setSaving(true);
    setError('');
    try {
      const updated = await request('/api/orders/' + current.id, 'PATCH', { status });
      setOrders(previous => previous.map(order => order.id === updated.id ? updated : order));
    } catch {
      setError('Не удалось изменить статус.');
    } finally {
      setSaving(false);
    }
  }

  const query = filter.trim().toLowerCase();
  const visible = ordersByStatus(orders.filter(order => [order.id, order.customer, order.phone, order.car, order.plate]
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
        {editing && <OrderForm customers={customers} employees={employees} orders={orders} editing={editing}
          onCancel={() => setEditing(null)} onSave={order => {
            setOrders(previous => previous.map(item => item.id === order.id ? order : item));
            setEditing(null);
          }} />}
        {!creating && !editing && (
          <div className="layout">
            <section className="panel">
              <div className="fields">
                <label>Поиск<input placeholder="Клиент, телефон, автомобиль, госномер или №" value={filter} onChange={event => setFilter(event.target.value)} /></label>
                <StatusFilter value={statusFilter} onChange={setStatusFilter} />
              </div>
              {loading ? <p>Загрузка…</p> : loadError ? null : visible.length === 0 ? <p>{query || statusFilter !== 'all' ? 'По вашему запросу ничего не найдено.' : 'Заказ-нарядов пока нет.'}</p> : (
                <ul className="orders">{visible.map(order => (
                  <li key={order.id}>
                    <button aria-pressed={selected === order.id} onClick={() => setSelected(order.id)}>
                      <span><strong>№ {order.id} · {order.car}</strong><small>{order.customer} {order.plate && '· ' + order.plate}</small></span>
                      <span className={'status ' + order.status}>{statuses[order.status]}</span>
                    </button>
                  </li>
                ))}</ul>
              )}
            </section>
            {current && (
              <section className="panel details">
                <h2>Заказ-наряд № {current.id}</h2>
                <p className="muted">{date.format(new Date(current.createdAt))}</p>
                <p><strong>{current.customer}</strong>{current.phone && ' · ' + current.phone}<br />{current.car}{current.plate && ' · ' + current.plate}</p>
                <label>Статус<select disabled={saving} value={current.status} onChange={event => setStatus(event.target.value)}>
                  {Object.entries(statuses).map(([value, name]) => <option key={value} value={value}>{name}</option>)}
                </select></label>
                <OrderWork order={current} />
                <button type="button" disabled={saving} onClick={() => setEditing(current)}>Редактировать</button>
              </section>
            )}
          </div>
        )}
    </>
  );
}

function OrderWork({ order }) {
  return (
    <>
      <p>Исполнитель: {order.employee || 'Не указан'}</p>
      <h3>Работы и запчасти</h3>
      <ul className="items">{order.items.map((item, index) => (
        <li key={index}>
          <span>{item.name}<small>{item.kind === 'work' ? 'Работа' : 'Запчасть'} · {item.quantity} × {money.format(item.price / 100)}</small></span>
          <strong>{money.format(item.quantity * item.price / 100)}</strong>
        </li>
      ))}</ul>
      <p className="total">Итого {money.format(order.total / 100)}</p>
    </>
  );
}

function DirectoryForm({ kind, onSave }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit(event) {
    event.preventDefault();
    const form = event.currentTarget;
    setBusy(true);
    setError('');
    try {
      const entry = await request('/api/' + kind, 'POST', Object.fromEntries(new FormData(form)));
      onSave(entry);
      form.reset();
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="panel directory-form" onSubmit={submit}>
      <h2>{kind === 'customers' ? 'Добавить клиента' : 'Добавить сотрудника'}</h2>
      <label>Имя<input name="name" required maxLength={150} /></label>
      {kind === 'customers' && <label>Телефон<input name="phone" type="tel" maxLength={50} /></label>}
      {error && <p className="error" role="alert">{error}</p>}
      <button className="primary" disabled={busy}>Сохранить</button>
    </form>
  );
}

function Customers({ customers, onSave }) {
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(null);
  const [history, setHistory] = useState(null);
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
    setError('');
    setSelected(id);
  }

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
        {selected && <section className="panel">
          {error ? <p className="error" role="alert">{error}</p> : !history ? <p>Загрузка истории…</p> : (
            <>
              <h2>{history.name}</h2>
              {history.phone && <p>{history.phone}</p>}
              <h3>История обслуживания</h3>
              {history.orders.length === 0 ? <p>Заказ-нарядов пока нет.</p> : history.orders.map(order => (
                <details className="history-order" key={order.id} open={history.orders.length === 1}>
                  <summary>№ {order.id} · {order.car} · {statuses[order.status]}</summary>
                  <p>{date.format(new Date(order.createdAt))}{order.plate && ' · ' + order.plate}</p>
                  <OrderWork order={order} />
                </details>
              ))}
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
        {employee && <div>
          <EmployeeOrders key={employee.id} employee={employee} orders={orders} loading={loading} loadError={loadError} />
          <WorkReport employee={employee} orders={loading || loadError ? null : orders} error={loadError} />
        </div>}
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
          <OrderWork order={order} />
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

function localDateValue(value) {
  return [value.getFullYear(), value.getMonth() + 1, value.getDate()]
    .map(part => String(part).padStart(2, '0')).join('-');
}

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

function WorkReport({ employee, orders, error }) {
  const periodOptions = employee ? ['all', 'day', 'month'] : Object.keys(incomePeriods);
  const [period, setPeriod] = useState('all');
  const [selectedDate, setSelectedDate] = useState(() => localDateValue(new Date()));

  const { start, end } = incomeRange(period, selectedDate);
  const hasRange = period === 'all' || Number.isFinite(end.getTime());
  const history = (orders ?? []).filter(order => {
    const created = new Date(order.createdAt);
    return order.status === 'closed'
      && (!employee || order.employeeId === employee.id)
      && (period === 'all' || (created >= start && created < end));
  }).map(order => {
    const works = order.items.filter(item => item.kind === 'work');
    const amount = works.reduce((sum, item) => sum + item.quantity * item.price, 0);
    return { ...order, works, amount };
  }).filter(order => order.works.length > 0)
    .sort((a, b) => new Date(b.createdAt) - new Date(a.createdAt) || b.id - a.id);
  const total = history.reduce((sum, order) => sum + order.amount, 0);
  const lastDay = new Date(end);
  lastDay.setDate(lastDay.getDate() - 1);

  return (
    <>
      <section className="panel income-summary" aria-labelledby="income-total">
        {employee && <h2>{employee.name}</h2>}
        <div className="fields">
          <label>Период<select value={period} onChange={event => setPeriod(event.target.value)}>
            {periodOptions.map(value => <option key={value} value={value}>{incomePeriods[value]}</option>)}
          </select></label>
          {period !== 'all' && <label>Дата в периоде<input type="date" value={selectedDate}
            onChange={event => setSelectedDate(event.target.value)} /></label>}
        </div>
        <p className="muted">Учитывается стоимость работ в закрытых заказах по дате создания.{!employee && ' Расходы в системе не учитываются.'}</p>
        <h2 id="income-total">{employee ? 'Сумма за работы' : 'Доход от работ'}</h2>
        {error ? <p className="error" role="alert">{employee ? 'Не удалось загрузить историю работ.' : 'Не удалось загрузить доходы.'}</p> : orders === null ? (
          <p role="status">Загрузка…</p>
        ) : !hasRange ? <p>Выберите дату.</p> : (
          <div aria-live="polite">
            <strong className="income-amount">{money.format(total / 100)}</strong>
            <small>{period === 'all' ? incomePeriods.all : period === 'day' ? calendarDate.format(start) :
              calendarDate.formatRange(start, lastDay)}</small>
          </div>
        )}
      </section>
      {orders !== null && hasRange && <section className="panel" aria-labelledby="income-history">
        <h2 id="income-history">{employee ? 'История выполненных работ' : 'История доходов'}</h2>
        {history.length === 0 ? <p>За этот период нет закрытых заказов с работами.</p> : history.map(order => (
          <details className="history-order" key={order.id}>
            <summary>
              {date.format(new Date(order.createdAt))} · № {order.id} · {order.car} · {money.format(order.amount / 100)}
            </summary>
            <ul className="items">{order.works.map((item, index) => (
              <li key={index}>
                <span>{item.name}<small>{item.quantity} × {money.format(item.price / 100)}</small></span>
                <strong>{money.format(item.quantity * item.price / 100)}</strong>
              </li>
            ))}</ul>
          </details>
        ))}
      </section>}
    </>
  );
}

const sections = {
  orders: 'Заказ-наряды',
  income: 'Доходы',
  customers: 'Клиенты',
  employees: 'Сотрудники',
  settings: 'Настройки',
};

function App() {
  const [section, setSection] = useState('orders');
  const [orders, setOrders] = useState([]);
  const [ordersLoading, setOrdersLoading] = useState(true);
  const [ordersError, setOrdersError] = useState(false);
  const [customers, setCustomers] = useState([]);
  const [employees, setEmployees] = useState([]);
  const [directoryError, setDirectoryError] = useState('');

  useEffect(() => {
    request('/api/orders').then(setOrders).catch(() => setOrdersError(true))
      .finally(() => setOrdersLoading(false));
    request('/api/customers').then(setCustomers).catch(() => setDirectoryError('Не удалось загрузить справочник клиентов.'));
    request('/api/employees').then(setEmployees).catch(() => setDirectoryError('Не удалось загрузить справочник сотрудников.'));
  }, []);

  function updateCustomer(customer) {
    setCustomers(previous => previous.some(item => item.id === customer.id) ? previous : [...previous, customer]);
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
      <div className="garage-background" aria-hidden="true" />
      <main>
        {directoryError && section !== 'settings' && section !== 'income' && <p className="error" role="alert">{directoryError}</p>}
        <div hidden={section !== 'orders'}><Orders customers={customers} employees={employees} onCustomer={updateCustomer}
          orders={orders} setOrders={setOrders} loading={ordersLoading} loadError={ordersError} /></div>
        {section === 'income' && <>
          <div className="heading"><h1>Доходы</h1></div>
          <WorkReport orders={ordersLoading || ordersError ? null : orders} error={ordersError} />
        </>}
        {section === 'customers' && <Customers customers={customers} onSave={updateCustomer} />}
        {section === 'employees' && <Employees employees={employees} orders={orders} loading={ordersLoading} loadError={ordersError} onSave={employee => setEmployees(previous => [...previous, employee])} />}
        {section === 'settings' && <div className="heading"><h1>{sections.settings}</h1></div>}
      </main>
    </>
  );
}

createRoot(document.getElementById('root')).render(<App />);
