import React, { useEffect, useRef, useState } from 'react';
import { calendarDate, localDateValue, money, newRequestId, request } from './shared.js';

const paymentKinds = { payment: 'Зарплата', advance: 'Аванс' };
const operationKinds = {
  bonus: 'Премия', fine: 'Штраф', loan: 'Выдача займа',
  repayment: 'Возврат займа деньгами', withholding: 'Погашение из зарплаты',
};
const formatAmount = amount => money.format(amount / 100);
const formatDay = day => calendarDate.format(new Date(day + 'T00:00:00'));

export function Payroll({ employees }) {
  const [selected, setSelected] = useState('');
  const [revision, setRevision] = useState(0);
  const [month, setMonth] = useState(() => localDateValue(new Date()).slice(0, 7));
  const employeeId = selected || employees[0]?.id;
  return <>
    <div className="heading"><h1>Зарплата</h1></div>
    {employees.length === 0 ? <section className="panel"><p>Добавьте сотрудника во вкладке «Сотрудники».</p></section> :
      <div className="directory-column">
        <section className="panel fields payroll-period" aria-label="Сотрудник и период">
          <label>Сотрудник<select value={employeeId} onChange={event => setSelected(event.target.value)}>
            {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
          </select></label>
          <label>Расчётный месяц<input type="month" required value={month} onChange={event => setMonth(event.target.value)} /></label>
        </section>
        {month && <PayrollMonth key={employeeId + '/' + month} employeeId={employeeId} month={month}
          onChange={() => setRevision(value => value + 1)} />}
        <details className="panel payroll-balances">
          <summary>Сводка по всем сотрудникам</summary>
          <PayrollBalances key={revision} employees={employees} />
        </details>
      </div>}
  </>;
}

function PayrollMonth({ employeeId, month, onChange }) {
  const path = '/api/payroll?' + new URLSearchParams({ employeeId, month });
  const [report, setReport] = useState(null);
  const [rate, setRate] = useState('');
  const [payment, setPayment] = useState(() => ({ kind: 'payment', amount: '', reason: '', paidOn: localDateValue(new Date()) }));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef(null);
  const pendingOperation = useRef(null);
  const [operationError, setOperationError] = useState('');
  const [kind, setKind] = useState('bonus');
  const [pane, setPane] = useState('calculation');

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
      if (pending.current?.kind !== payment.kind || pending.current?.amount !== amount || pending.current?.paidOn !== payment.paidOn || pending.current?.reason !== payment.reason.trim()) {
        pending.current = { ...payment, reason: payment.reason.trim(), amount, id: newRequestId() };
      }
      const saved = await request(path, 'POST', pending.current);
      onChange();
      pending.current = null;
      setReport(previous => ({ ...previous, payments: [saved, ...previous.payments.filter(item => item.id !== saved.id)]
        .sort((a, b) => b.paidOn.localeCompare(a.paidOn)) }));
      setPayment(previous => ({ ...previous, amount: '', reason: '' }));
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
    report.operations.reduce((sum, entry) => sum + (entry.kind === 'bonus' ? entry.amount : entry.kind === 'fine' ? -entry.amount : 0), 0);
  const withheld = report.operations.filter(entry => entry.kind === 'withholding').reduce((sum, entry) => sum + entry.amount, 0);
  const incomplete = report.undated > 0 || report.accruals.some(entry => entry.rate === null);
  const paid = report.payments.reduce((sum, entry) => sum + (entry.voidedAt ? 0 : entry.amount), 0);
  const balance = earned - paid - withheld;

  return <div className="directory-column">
    <section className="panel stack">
      <div className="heading section-heading">
        <h2>Расчёт за месяц</h2>
        <div className="actions">
          <button type="button" className="primary" onClick={() => setPane('operations')}>Записать операцию</button>
          <button type="button" onClick={() => setPane('payments')}>Записать выплату</button>
        </div>
      </div>
      <div className="order-facts" aria-live="polite">
        <div><small>{incomplete ? 'Расчётный остаток' : balance < 0 ? 'Отрицательный остаток' : 'К выплате'}</small>
          <strong>{formatAmount(balance)}</strong></div>
        <div><small>Долг сотрудника по займу</small><strong>{formatAmount(report.loan)}</strong></div>
        <div><small>Начислено</small><strong>{formatAmount(earned)}</strong></div>
        <div><small>Выплачено</small><strong>{formatAmount(paid)}</strong></div>
        {withheld > 0 && <div><small>Удержано в счёт займа</small><strong>{formatAmount(withheld)}</strong></div>}
      </div>
      {report.rate === null && <p className="muted">Задайте процент, чтобы рассчитать начисления за этот месяц.</p>}
      {report.undated > 0 && <p className="muted">Закрытых заказов без даты закрытия: {report.undated}. Они пропущены в расчёте.</p>}
      {error && <p className="error" role="alert">{error}</p>}
    </section>
    <div className="view-switcher workspace-tabs" role="group" aria-label="Разделы зарплаты">
      {Object.entries({ calculation: 'Начисления', operations: 'Премии, штрафы и займы', payments: 'Выплаты и авансы' })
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
        {report.accruals.map(entry => <details className="history-order" key={entry.orderId}>
          <summary>№ {entry.orderId} · {formatDay(entry.day)} · {entry.rate === null ? 'Ставка не задана' : formatAmount(entry.amount)}</summary>
          <ul className="items">{entry.items.map((item, index) => <li key={index}>
            <span>{item.name}<small>{item.quantity} × {formatAmount(item.price)}</small></span>
            <strong>{formatAmount(item.quantity * item.price)}</strong>
          </li>)}</ul>
          <p>Стоимость работ {formatAmount(entry.work)}{entry.rate !== null && ' · ставка ' + entry.rate / 100 + '%'}</p>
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
          <span>{operationKinds[entry.kind]} · {formatDay(entry.day)}{entry.reason && <small>{entry.reason}</small>}</span>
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
          <label>За что<input maxLength={250} disabled={busy} value={payment.reason}
            onChange={event => setPayment({ ...payment, reason: event.target.value })} /></label>
        </div>
        <div className="actions"><button type="submit" className="primary" disabled={busy}>Записать выплату</button></div>
      </form>
      {report.payments.length === 0 ? <p>За этот расчётный месяц выплат пока нет.</p> : <ul className="items">
        {report.payments.map(entry => <li key={entry.id}>
          <span>{paymentKinds[entry.kind]} · {formatDay(entry.paidOn)}
            {entry.reason && <small>{entry.reason}</small>}
            {entry.voidedAt && <small>Отменена · {new Date(entry.voidedAt).toLocaleString('ru-RU')}</small>}
          </span>
          <strong>{formatAmount(entry.amount)}</strong>
          {!entry.voidedAt && <button type="button" disabled={busy} onClick={event => removePayment(event, entry)}>Отменить выплату</button>}
        </li>)}
      </ul>}
    </section>
  </div>;
}

function PayrollBalances({ employees }) {
  const [balances, setBalances] = useState(null);
  const [error, setError] = useState(false);
  useEffect(() => {
    let active = true;
    request('/api/payroll/balances').then(data => {
      if (active) setBalances(data);
    }).catch(() => {
      if (active) setError(true);
    });
    return () => { active = false; };
  }, []);

  const totalDue = (balances ?? []).reduce((total, item) => total + Math.max(0, item.earned - item.paid - item.withheld), 0);
  const incomplete = balances?.some(item => item.incomplete);
  return <section className="stack payroll-balance-content" aria-label="Долги перед сотрудниками">
    {error ? <p className="error" role="alert">Не удалось загрузить остатки по зарплате.</p> :
      !balances ? <p role="status">Загрузка остатков…</p> : <>
        <p className="total">{incomplete ? 'По рассчитанным начислениям' : 'Всего осталось выплатить'} {formatAmount(totalDue)}</p>
        <ul className="items">
          {balances.map(item => {
            const due = item.earned - item.paid - item.withheld;
            return <li key={item.employeeId}>
              <span>{employees.find(employee => employee.id === item.employeeId)?.name ?? 'Сотрудник № ' + item.employeeId}
                <small>Выплачено {formatAmount(item.paid)}{item.incomplete && ' · Расчёт неполный'}</small>
                {item.loan > 0 && <small>Долг по займам {formatAmount(item.loan)}</small>}</span>
              <strong>{item.incomplete ? 'Расчётный остаток ' + formatAmount(due) :
                due > 0 ? 'Должен ' + formatAmount(due) : due < 0 ? 'Отрицательный остаток ' + formatAmount(-due) : 'Долга нет'}</strong>
            </li>;
          })}
        </ul>
        {incomplete && <p className="muted">Для части закрытых заказов отсутствует ставка или дата закрытия.</p>}
      </>}
  </section>;
}
