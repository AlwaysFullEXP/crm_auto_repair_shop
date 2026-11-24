import React, { useEffect, useRef, useState } from 'react';
import { calendarDate, localDateValue, money, request } from './shared.js';

const paymentKinds = { payment: 'Зарплата', advance: 'Аванс' };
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
        <PayrollBalances key={revision} employees={employees} />
        <div className="layout">
          <section className="panel stack">
            <label>Сотрудник<select value={employeeId} onChange={event => setSelected(event.target.value)}>
              {employees.map(employee => <option key={employee.id} value={employee.id}>{employee.name}</option>)}
            </select></label>
            <label>Расчётный месяц<input type="month" required value={month} onChange={event => setMonth(event.target.value)} /></label>
          </section>
          {month && <PayrollMonth key={employeeId + '/' + month} employeeId={employeeId} month={month}
            onChange={() => setRevision(value => value + 1)} />}
        </div>
      </div>}
  </>;
}

function PayrollMonth({ employeeId, month, onChange }) {
  const path = '/api/payroll?' + new URLSearchParams({ employeeId, month });
  const [report, setReport] = useState(null);
  const [rate, setRate] = useState('');
  const [payment, setPayment] = useState(() => ({ kind: 'payment', amount: '', paidOn: localDateValue(new Date()) }));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef(null);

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

  async function submit(event, action) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await action();
    } catch (err) {
      setError(err instanceof TypeError ? 'Не удалось связаться с сервером. Повторите операцию.' : err.message);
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
      if (pending.current?.kind !== payment.kind || pending.current?.amount !== amount || pending.current?.paidOn !== payment.paidOn) {
        pending.current = { ...payment, amount, id: crypto.randomUUID() };
      }
      const saved = await request(path, 'POST', pending.current);
      onChange();
      pending.current = null;
      setReport(previous => ({ ...previous, payments: [saved, ...previous.payments.filter(item => item.id !== saved.id)]
        .sort((a, b) => b.paidOn.localeCompare(a.paidOn)) }));
      setPayment(previous => ({ ...previous, amount: '' }));
    });
  }

  if (!report) return <section className="panel">{error ? <p className="error" role="alert">{error}</p> :
    <p role="status">Загрузка расчёта…</p>}</section>;

  const earned = report.accruals.reduce((sum, entry) => sum + entry.amount, 0);
  const paid = report.payments.reduce((sum, entry) => sum + entry.amount, 0);
  const balance = earned - paid;

  return <div className="directory-column">
    <section className="panel stack">
      <h2>Расчёт зарплаты</h2>
      <form className="stack" onSubmit={saveRate}>
        <label>Процент со стоимости работ<input required type="number" min="0" max="100" step="0.01"
          disabled={busy} value={rate} onChange={event => setRate(event.target.value)} /></label>
        <p className="muted">Ставка действует с выбранного месяца до следующего изменения. Учитываются работы по дате закрытия заказа.</p>
        <div className="actions"><button type="submit" disabled={busy}>Сохранить процент</button></div>
      </form>
      {report.rate === null && <p className="muted">Задайте процент, чтобы рассчитать начисления за этот месяц.</p>}
      {report.undated > 0 && <p className="muted">Закрытых заказов без даты закрытия: {report.undated}. Они пропущены в расчёте.</p>}
      <div className="fields" aria-live="polite">
        <div><small>Начислено</small><strong>{report.rate === null ? '—' : formatAmount(earned)}</strong></div>
        <div><small>Выплачено</small><strong>{formatAmount(paid)}</strong></div>
        <div><small>{balance < 0 && report.rate !== null ? 'Переплата' : 'Осталось выплатить'}</small>
          <strong>{report.rate === null ? '—' : formatAmount(Math.abs(balance))}</strong></div>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
    </section>
    <section className="panel stack">
      <h2>Начисления по заказам</h2>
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
    <section className="panel stack">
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
        </div>
        <div className="actions"><button type="submit" disabled={busy}>Записать выплату</button></div>
      </form>
      {report.payments.length === 0 ? <p>За этот расчётный месяц выплат пока нет.</p> : <ul className="items">
        {report.payments.map(entry => <li key={entry.id}>
          <span>{paymentKinds[entry.kind]} · {formatDay(entry.paidOn)}</span><strong>{formatAmount(entry.amount)}</strong>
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

  const totalDue = (balances ?? []).reduce((total, item) => total + Math.max(0, item.earned - item.paid), 0);
  const incomplete = balances?.some(item => item.incomplete);
  return <section className="panel stack">
    <h2>Долги перед сотрудниками</h2>
    {error ? <p className="error" role="alert">Не удалось загрузить остатки по зарплате.</p> :
      !balances ? <p role="status">Загрузка остатков…</p> : <>
        <p className="total">{incomplete ? 'По рассчитанным начислениям' : 'Всего осталось выплатить'} {formatAmount(totalDue)}</p>
        <ul className="items">
          {balances.map(item => {
            const due = item.earned - item.paid;
            return <li key={item.employeeId}>
              <span>{employees.find(employee => employee.id === item.employeeId)?.name ?? 'Сотрудник № ' + item.employeeId}
                <small>Выплачено {formatAmount(item.paid)}{item.incomplete && ' · Расчёт неполный'}</small></span>
              <strong>{item.incomplete ? 'Расчётный остаток ' + formatAmount(due) :
                due > 0 ? 'Должен ' + formatAmount(due) : due < 0 ? 'Переплата ' + formatAmount(-due) : 'Долга нет'}</strong>
            </li>;
          })}
        </ul>
        {incomplete && <p className="muted">Для части закрытых заказов отсутствует ставка или дата закрытия.</p>}
      </>}
  </section>;
}
