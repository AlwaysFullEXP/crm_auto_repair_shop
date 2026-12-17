import React, { useEffect, useRef, useState } from 'react';
import { calendarDate, localDateValue, money, newRequestId, request, workEmployees } from './shared.js';

const paymentKinds = { payment: 'Зарплата', advance: 'Аванс' };
const operationKinds = {
  bonus: 'Премия', fine: 'Штраф', loan: 'Выдача займа',
  repayment: 'Возврат займа деньгами', withholding: 'Погашение из зарплаты',
};
const formatAmount = amount => money.format(amount / 100);
const formatDay = day => calendarDate.format(new Date(day + 'T00:00:00'));
const monthFormat = new Intl.DateTimeFormat('ru-RU', { month: 'long', year: 'numeric' });
const formatMonth = month => {
  const date = new Date(month + '-01T00:00:00');
  return Number.isNaN(date.getTime()) ? month : monthFormat.format(date);
};

export function Payroll({ employees, orders, onOrder }) {
  const [selected, setSelected] = useState('');
  const [pane, setPane] = useState('calculation');
  const [revision, setRevision] = useState(0);
  const [month, setMonth] = useState(() => localDateValue(new Date()).slice(0, 7));
  const employeeId = selected || employees[0]?.id;
  return <>
    <div className="heading"><h1>Зарплата</h1></div>
    {employees.length === 0 ? <section className="panel"><p>Добавьте сотрудника во вкладке «Сотрудники».</p></section> :
      <div className="directory-column">
        <section className="panel fields payroll-period" aria-label="Сотрудник и период">
          <label>Сотрудник<select value={employeeId} onChange={event => { setSelected(event.target.value); setPane('calculation'); }}>
            {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
          </select></label>
          <label>Расчётный месяц<input type="month" required min="0001-01" max="9999-12" value={month} onChange={event => setMonth(event.target.value)} /></label>
        </section>
        {month && <PayrollMonth key={employeeId + '/' + month} employeeId={employeeId} month={month}
          orders={orders} onOrder={onOrder} pane={pane} setPane={setPane}
          onChange={() => setRevision(value => value + 1)} />}
        {month && <details className="panel payroll-balances">
          <summary>Сводка по всем сотрудникам · {formatMonth(month)}</summary>
          <PayrollBalances key={month + '/' + revision} employees={employees} month={month} onHistory={id => {
            setSelected(id);
            setPane('history');
            document.querySelector('.payroll-period')?.scrollIntoView();
          }} />
        </details>}
      </div>}
  </>;
}

function PayrollMonth({ employeeId, month, orders, onOrder, pane, setPane, onChange }) {
  const path = '/api/payroll?' + new URLSearchParams({ employeeId, month });
  const [report, setReport] = useState(null);
  const [rate, setRate] = useState('');
  const [payment, setPayment] = useState(() => ({ kind: 'payment', amount: '', reason: '', orderId: 0, paidOn: localDateValue(new Date()) }));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef(null);
  const pendingOperation = useRef(null);
  const [operationError, setOperationError] = useState('');
  const [kind, setKind] = useState('bonus');
  const employeeOrders = orders.filter(order => order.status === 'closed' &&
    order.items.some(item => item.kind === 'work' && workEmployees(order, item).includes(Number(employeeId))));

  useEffect(() => {
    let active = true;
    request(path).then(data => {
      if (!active) return;
      setReport(data);
      setRate(data.rate === null ? '' : String(data.rate / 100));
    }).catch(() => {
      if (active) setError('Не удалось загрузить расчёт зарплаты.');
    });
    return () => { active = false; };
  }, [path]);

  async function submit(event, action, showError = setError) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    showError('');
    try {
      await action();
    } catch (err) {
      showError(err instanceof TypeError ? 'Не удалось связаться с сервером. Повторите операцию.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  function saveRate(event) {
    submit(event, async () => {
      await request(path, 'PUT', { rate: Math.round(Number(rate) * 100) });
      onChange();
      setReport(await request(path));
    });
  }

  function addPayment(event) {
    submit(event, async () => {
      const amount = Math.round(Number(payment.amount) * 100);
      if (pending.current?.kind !== payment.kind || pending.current?.amount !== amount || pending.current?.paidOn !== payment.paidOn || pending.current?.reason !== payment.reason.trim() || pending.current?.orderId !== payment.orderId) {
        pending.current = { ...payment, reason: payment.reason.trim(), amount, id: newRequestId() };
      }
      const saved = await request(path, 'POST', pending.current);
      onChange();
      pending.current = null;
      setReport(previous => ({ ...previous, payments: [saved, ...previous.payments.filter(item => item.id !== saved.id)]
        .sort((a, b) => b.paidOn.localeCompare(a.paidOn)) }));
      setPayment(previous => ({ ...previous, amount: '', reason: '', orderId: 0 }));
    });
  }

  function removePayment(event, entry) {
    if (!window.confirm('Отменить выплату на ' + formatAmount(entry.amount) + '?')) return;
    submit(event, async () => {
      const updated = await request(path + '&' + new URLSearchParams({ paymentId: entry.id }), 'DELETE');
      setReport(previous => ({ ...previous, payments: previous.payments.map(item => item.id === entry.id ? updated : item) }));
      onChange();
    });
  }

  function addOperation(event) {
    const form = event.currentTarget;
    const values = Object.fromEntries(new FormData(form));
    const operation = { ...values, kind, reason: values.reason.trim(), amount: Math.round(Number(values.amount) * 100) };
    submit(event, async () => {
      const signature = JSON.stringify(operation);
      if (pendingOperation.current?.signature !== signature) {
        pendingOperation.current = { signature, body: { ...operation, id: newRequestId() } };
      }
      await request('/api/payroll/operations?' + new URLSearchParams({ employeeId, month }), 'POST', pendingOperation.current.body);
      setReport(await request(path));
      pendingOperation.current = null;
      form.reset();
      onChange();
    }, setOperationError);
  }

  if (!report) return <section className="panel">{error ? <p className="error" role="alert">{error}</p> :
    <p role="status">Загрузка расчёта…</p>}</section>;

  const earned = report.accruals.reduce((sum, entry) => sum + entry.amount, 0) +
    report.operations.reduce((sum, entry) => sum + (entry.voidedAt ? 0 : entry.kind === 'bonus' ? entry.amount : entry.kind === 'fine' ? -entry.amount : 0), 0);
  const withheld = report.operations.filter(entry => entry.kind === 'withholding').reduce((sum, entry) => sum + entry.amount, 0);
  const incomplete = report.openingIncomplete || report.undated > 0 || report.accruals.some(entry => entry.rate === null);
  const paid = report.payments.reduce((sum, entry) => sum + (entry.voidedAt ? 0 : entry.amount), 0);
  const balance = report.openingBalance + earned - paid - withheld;

  return <div className="directory-column">
    <section className="panel stack">
      <div className="heading section-heading">
        <h2>Расчёт за месяц · {formatMonth(month)}</h2>
        <div className="actions">
          <button type="button" className="primary" onClick={() => setPane('operations')}>Записать операцию</button>
          <button type="button" onClick={() => setPane('payments')}>Записать выплату</button>
        </div>
      </div>
      <div className="order-facts" aria-live="polite">
        <div><small>{incomplete ? 'Расчётный остаток' : balance < 0 ? 'Отрицательный остаток' : 'К выплате'}</small>
          <strong>{formatAmount(balance)}</strong></div>
        <div><small>Долг сотрудника по займу</small><strong>{formatAmount(report.loan)}</strong></div>
        <div><small>Остаток на начало месяца</small><strong>{formatAmount(report.openingBalance)}</strong></div>
        <div><small>Начислено</small><strong>{formatAmount(earned)}</strong></div>
        <div><small>Выплачено</small><strong>{formatAmount(paid)}</strong></div>
        {withheld > 0 && <div><small>Удержано в счёт займа</small><strong>{formatAmount(withheld)}</strong></div>}
      </div>
      {report.rate === null && <p className="muted">Задайте процент, чтобы рассчитать начисления за этот месяц.</p>}
      {report.openingIncomplete && <p className="muted">Для части работ прошлых месяцев отсутствует ставка.</p>}
      {report.undated > 0 && <p className="muted">Закрытых заказов без даты закрытия: {report.undated}. Они пропущены в расчёте.</p>}
      {error && <p className="error" role="alert">{error}</p>}
    </section>
    <div className="view-switcher workspace-tabs" role="group" aria-label="Разделы зарплаты">
      {Object.entries({ calculation: 'Начисления', operations: 'Премии, штрафы и займы', payments: 'Выплаты и авансы', history: 'История за всё время' })
        .map(([key, label]) => <button key={key} type="button" aria-pressed={pane === key} aria-controls={'payroll-' + key}
          onClick={() => setPane(key)}>{label}</button>)}
    </div>
    <section id="payroll-calculation" className="panel stack" hidden={pane !== 'calculation'}>
      <h2>Начисления по заказам</h2>
      <details className="history-order">
        <summary>Ставка · {report.rate === null ? 'не задана' : report.rate / 100 + '%'}</summary>
        <form className="stack" onSubmit={saveRate}>
          <label>Процент со стоимости работ<input required type="number" min="0" max="100" step="0.01"
            disabled={busy} value={rate} onChange={event => setRate(event.target.value)} /></label>
          <p className="muted">Ставка действует с выбранного месяца до следующего изменения.</p>
          <div className="actions"><button type="submit" disabled={busy}>Сохранить процент</button></div>
        </form>
      </details>
      {report.accruals.length === 0 ? <p>В этом месяце нет закрытых заказов с работами.</p> : <div>
        {report.accruals.map((entry, index) => <details className="history-order" key={entry.orderId + '/' + index}>
          <summary>№ {entry.orderId} · {formatDay(entry.day)} · {entry.rate === null ? 'Ставка не задана' : formatAmount(entry.amount)}</summary>
          <ul className="items">{entry.items.map((item, index) => <li key={index}>
            <span>{item.name}<small>{item.quantity} × {formatAmount(item.price)}</small></span>
            <strong>{formatAmount(item.quantity * item.price)}</strong>
          </li>)}</ul>
          <p>Стоимость работ {formatAmount(entry.work)}{entry.rate !== null && ' · ставка ' + entry.rate / 100 + '%'}{entry.share && ' · доля фонда ' + entry.share / 100 + '%'}</p>
        </details>)}
      </div>}
    </section>
    <section id="payroll-operations" className="panel stack" hidden={pane !== 'operations'}>
      <h2>Премии, штрафы и займы</h2>
      <form className="stack" onSubmit={addOperation}>
        <div className="fields">
          <label>Операция<select value={kind} disabled={busy} onChange={event => setKind(event.target.value)}>
            {Object.entries(operationKinds).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          <label>Сумма, ₽<input name="amount" required type="number" min="0.01" max="1000000000000" step="0.01" disabled={busy} /></label>
          <label>Дата операции<input name="day" required type="date" defaultValue={localDateValue(new Date())} disabled={busy} /></label>
          <label>Причина или примечание<input name="reason" required={kind === 'bonus' || kind === 'fine'} maxLength={1000} disabled={busy} /></label>
        </div>
        <div className="actions"><button type="submit" className="primary" disabled={busy}>Записать операцию</button></div>
      </form>
      {operationError && <p className="error" role="alert">{operationError}</p>}
      {report.operations.length === 0 ? <p>В этом расчётном месяце операций пока нет.</p> :
        <ul className="items">{report.operations.map(entry => <li key={entry.id}>
          <span>{operationKinds[entry.kind]} · {formatDay(entry.day)}{entry.reason && <small>{entry.reason}</small>}
            {entry.voidedAt && <small>Отменена · {new Date(entry.voidedAt).toLocaleString('ru-RU')}</small>}
          </span>
          <strong>{formatAmount(entry.amount)}</strong>
        </li>)}</ul>}
    </section>
    <section id="payroll-payments" className="panel stack" hidden={pane !== 'payments'}>
      <h2>Выплаты и авансы</h2>
      <form className="stack" onSubmit={addPayment}>
        <div className="fields">
          <label>Тип выплаты<select disabled={busy} value={payment.kind}
            onChange={event => setPayment({ ...payment, kind: event.target.value })}>
            {Object.entries(paymentKinds).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          <label>Сумма, ₽<input required type="number" min="0.01" max="1000000000000" step="0.01" disabled={busy}
            value={payment.amount} onChange={event => setPayment({ ...payment, amount: event.target.value })} /></label>
          <label>Дата выплаты<input required type="date" disabled={busy} value={payment.paidOn}
            onChange={event => setPayment({ ...payment, paidOn: event.target.value })} /></label>
          <PayrollOrderSelect orders={employeeOrders} value={payment.orderId} disabled={busy}
            onChange={orderId => setPayment({ ...payment, orderId })} />
          <label>За что<input maxLength={250} disabled={busy} value={payment.reason}
            onChange={event => setPayment({ ...payment, reason: event.target.value })} /></label>
        </div>
        <div className="actions"><button type="submit" className="primary" disabled={busy}>Записать выплату</button></div>
      </form>
      {report.payments.length === 0 ? <p>За этот расчётный месяц выплат пока нет.</p> : <ul className="items">
        {report.payments.map(entry => <li key={entry.id}>
          <span>{paymentKinds[entry.kind]} · {formatDay(entry.paidOn)}
            <PaymentDetails entry={entry} onOrder={onOrder} />
          </span>
          <strong>{formatAmount(entry.amount)}</strong>
          {!entry.voidedAt && <button type="button" disabled={busy} onClick={event => removePayment(event, entry)}>Отменить выплату</button>}
        </li>)}
      </ul>}
    </section>
    {pane === 'history' && <PayrollHistory employeeId={employeeId} orders={employeeOrders} onOrder={onOrder}
      onBonusVoided={updated => {
        setReport(previous => ({ ...previous,
          operations: previous.operations.map(entry => entry.id === updated.id ? updated : entry) }));
        onChange();
      }}
      onLinked={updated => setReport(previous => ({ ...previous,
        payments: previous.payments.map(entry => entry.id === updated.id ? updated : entry) }))} />}
  </div>;
}

function PayrollOrderSelect({ orders, value, disabled, onChange, required = false }) {
  return <label>Заказ-наряд<select required={required} disabled={disabled} value={value || ''}
    onChange={event => onChange(Number(event.target.value))}>
    <option value="">{required ? 'Выберите заказ' : 'Без привязки к заказу'}</option>
    {orders.map(order => <option key={order.id} value={order.id}>
      № {order.id} · {order.car} · {order.items.filter(item => item.kind === 'work').map(item => item.name).join(', ')}
    </option>)}
  </select></label>;
}

function LinkPayrollPayment({ entry, employeeId, orders, onLinked }) {
  const [orderId, setOrderId] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit(event) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const query = new URLSearchParams({ employeeId, month: entry.month, paymentId: entry.id });
      onLinked(await request('/api/payroll?' + query, 'PATCH', { orderId }));
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось сохранить привязку.' : err.message);
    } finally {
      setBusy(false);
    }
  }

  return <details className="payroll-order-link">
    <summary>Привязать к заказу</summary>
    <form className="stack" onSubmit={submit}>
      <PayrollOrderSelect orders={orders} value={orderId} disabled={busy} onChange={setOrderId} required />
      <button type="submit" disabled={busy}>Сохранить привязку</button>
      {error && <small className="error" role="alert">{error}</small>}
    </form>
  </details>;
}

function PaymentDetails({ entry, onOrder }) {
  return <>
    {entry.reason && <small>{entry.reason}</small>}
    {entry.orderId ? <>
      <button type="button" className="payroll-order-link" onClick={() => onOrder(entry.orderId)}>Заказ-наряд № {entry.orderId}</button>
      {entry.work && <small className="payroll-work">{entry.work}</small>}
    </> : <small>Без привязки к заказу</small>}
    {entry.voidedAt && <small>Отменена · {new Date(entry.voidedAt).toLocaleString('ru-RU')}</small>}
  </>;
}

function PayrollHistory({ employeeId, orders, onOrder, onLinked, onBonusVoided }) {
  const [report, setReport] = useState(null);
  const [error, setError] = useState(false);

  const [voiding, setVoiding] = useState(false);
  const [voidError, setVoidError] = useState('');

  async function voidBonus(entry) {
    if (voiding || !window.confirm('Отменить премию на ' + formatAmount(entry.amount) + '?')) return;
    setVoiding(true);
    setVoidError('');
    try {
      const query = new URLSearchParams({ employeeId, month: entry.month, operationId: entry.id });
      const updated = await request('/api/payroll/operations?' + query, 'DELETE');
      setReport(previous => ({ ...previous,
        operations: previous.operations.map(operation => operation.id === updated.id ? updated : operation) }));
      onBonusVoided(updated);
    } catch (err) {
      setVoidError(err instanceof TypeError ? 'Не удалось отменить премию.' : err.message);
    } finally {
      setVoiding(false);
    }
  }

  useEffect(() => {
    let active = true;
    request('/api/payroll?' + new URLSearchParams({ employeeId })).then(data => {
      if (active) setReport(data);
    }).catch(() => {
      if (active) setError(true);
    });
    return () => { active = false; };
  }, [employeeId]);

  const entries = report ? [
    ...report.payments.map(entry => ({ ...entry, key: 'payment:' + entry.id, day: entry.paidOn, label: paymentKinds[entry.kind] })),
    ...report.operations.map(entry => ({ ...entry, key: 'operation:' + entry.id, label: operationKinds[entry.kind] })),
    ...report.accruals.map((entry, index) => ({ ...entry, key: 'accrual:' + entry.orderId + '/' + index, month: entry.day.slice(0, 7), label: 'Начисление за работы' })),
  ].sort((a, b) => b.day.localeCompare(a.day)) : [];

  return <section id="payroll-history" className="panel stack">
    <h2>История операций за всё время</h2>
    {voidError && <p className="error" role="alert">{voidError}</p>}
    {error ? <p className="error" role="alert">Не удалось загрузить историю.</p> :
      !report ? <p role="status">Загрузка истории…</p> :
      entries.length === 0 ? <p>У сотрудника пока нет операций.</p> :
      <ul className="items">{entries.map(entry => <li key={entry.key}>
        <span>{entry.label} · {formatDay(entry.day)}
          <small>Расчётный месяц · {formatMonth(entry.month)}</small>
          {entry.items ? <>
            <button type="button" className="payroll-order-link" onClick={() => onOrder(entry.orderId)}>Заказ-наряд № {entry.orderId}</button>
            <small>{entry.items.map(item => item.name).join(', ')}</small>
          </> : paymentKinds[entry.kind]
            ? <PaymentDetails entry={entry} onOrder={onOrder} />
            : <>
              {entry.reason && <small>{entry.reason}</small>}
              {entry.voidedAt && <small>Отменена · {new Date(entry.voidedAt).toLocaleString('ru-RU')}</small>}
            </>}
        </span>
        <strong>{entry.rate === null ? 'Ставка не задана' : formatAmount(entry.amount)}</strong>
        {entry.kind === 'bonus' && !entry.voidedAt &&
          <button type="button" disabled={voiding} onClick={() => voidBonus(entry)}>Отменить премию</button>}
        {paymentKinds[entry.kind] && !entry.orderId && !entry.voidedAt && orders.length > 0 &&
          <LinkPayrollPayment entry={entry} employeeId={employeeId} orders={orders} onLinked={updated => {
            setReport(previous => ({ ...previous,
              payments: previous.payments.map(payment => payment.id === updated.id ? updated : payment) }));
            onLinked(updated);
          }} />}
      </li>)}</ul>}
  </section>;
}

function PayrollBalances({ employees, month, onHistory }) {
  const [balances, setBalances] = useState(null);
  const [error, setError] = useState(false);
  useEffect(() => {
    let active = true;
    request('/api/payroll/balances?' + new URLSearchParams({ month })).then(data => {
      if (active) setBalances(data);
    }).catch(() => {
      if (active) setError(true);
    });
    return () => { active = false; };
  }, [month]);

  const totalDue = (balances ?? []).reduce((total, item) => total + Math.max(0, item.openingBalance + item.earned - item.paid - item.withheld), 0);
  const incomplete = balances?.some(item => item.incomplete);
  return <section className="stack payroll-balance-content" aria-label="Долги перед сотрудниками">
    {error ? <p className="error" role="alert">Не удалось загрузить остатки по зарплате.</p> :
      !balances ? <p role="status">Загрузка остатков…</p> : <>
        <p className="total">{incomplete ? 'По рассчитанным начислениям' : 'Всего осталось выплатить'} {formatAmount(totalDue)}</p>
        <ul className="items">
          {balances.map(item => {
            const due = item.openingBalance + item.earned - item.paid - item.withheld;
            const name = employees.find(employee => employee.id === item.employeeId)?.name ?? 'Сотрудник № ' + item.employeeId;
            return <li key={item.employeeId}>
              <span>{name}
                <small>Остаток на начало месяца {formatAmount(item.openingBalance)}</small>
                <small>Выплачено {formatAmount(item.paid)}{item.incomplete && ' · Расчёт неполный'}</small>
                {item.loan > 0 && <small>Долг по займам {formatAmount(item.loan)}</small>}</span>
              <strong>{item.incomplete ? 'Расчётный остаток ' + formatAmount(due) :
                due > 0 ? 'К выплате ' + formatAmount(due) : due < 0 ? 'Отрицательный остаток ' + formatAmount(-due) : 'Долга нет'}</strong>
              <button type="button" aria-label={'История · ' + name} onClick={() => onHistory(item.employeeId)}>История</button>
            </li>;
          })}
        </ul>
        {incomplete && <p className="muted">Для части закрытых заказов отсутствует ставка или дата закрытия.</p>}
      </>}
  </section>;
}
