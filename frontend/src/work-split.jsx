import React from 'react';
import { equalShares, money, splitAmounts } from './shared.js';

export function splitLabel(split) {
  return 'Фонд ' + split.rate / 100 + '% · ' + split.shares.map(share =>
    share.employee + ' (' + share.percent / 100 + '%) ' + money.format(share.amount / 100)).join(', ');
}

function Percent({ label, value, min, onChange }) {
  return <label>{label}<input type="number" required min={min} max="100" step="0.01"
    value={value === '' ? '' : value / 100}
    onChange={event => onChange(event.target.value === '' ? '' : Math.round(event.target.valueAsNumber * 100))} /></label>;
}

export function WorkSplit({ item, employees, defaultId, onChange }) {
  const split = item.split;
  if (!split) return <button type="button" onClick={() => onChange({ rate: 5000,
    shares: [{ employeeId: item.employeeId || defaultId || 0, percent: 10000 }] })}>Распределить оплату</button>;
  const { shares } = split;
  const total = Math.round(Number(item.price) * 100) * Number(item.quantity);
  const { pool, amounts, percent } = splitAmounts(total, split);
  const update = next => onChange({ ...split, shares: next });
  const change = (index, patch) => update(shares.map((share, i) => i === index ? { ...share, ...patch } : share));
  return <div className="stack work-split">
    <div className="fields">
      <Percent label="Фонд оплаты, % от работы" min={0} value={split.rate} onChange={rate => onChange({ ...split, rate })} />
      <p>Сервису {money.format((total - pool) / 100)} · Сотрудникам {money.format(pool / 100)}</p>
    </div>
    {shares.map((share, i) => <div key={i} className="fields">
      <label>Исполнитель {i + 1}<select required value={share.employeeId || ''}
        onChange={event => change(i, { employeeId: Number(event.target.value) })}>
        <option value="">Выберите сотрудника</option>
        {employees.map(employee => <option key={employee.id} value={employee.id}
          disabled={shares.some((other, j) => i !== j && other.employeeId === employee.id)}>{employee.name}</option>)}
      </select></label>
      <Percent label="Доля фонда, %" min={0.01} value={share.percent} onChange={percent => change(i, { percent })} />
      <strong>{money.format(amounts[i] / 100)}</strong>
      {shares.length > 1 && <button type="button" onClick={() => update(equalShares(shares.filter((_, j) => i !== j)))}>Убрать исполнителя</button>}
    </div>)}
    {percent !== 10000 && <p role="alert" className="error">Распределено {percent / 100}%. Нужно ровно 100%.</p>}
    <div className="actions">
      <button type="button" disabled={shares.length >= employees.length}
        onClick={() => update(equalShares([...shares, { employeeId: 0 }]))}>Добавить исполнителя</button>
      <button type="button" onClick={() => update(equalShares(shares))}>Разделить поровну</button>
      <button type="button" onClick={() => onChange(undefined)}>Вернуть личную ставку</button>
    </div>
  </div>;
}
