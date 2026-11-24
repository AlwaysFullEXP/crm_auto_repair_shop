import React from 'react';
import { calendarDate, money } from './shared.js';

function customerDebts(orders, payments) {
  const paymentsByOrder = new Map();
  for (const payment of payments) {
    const history = paymentsByOrder.get(payment.orderId) ?? [];
    history.push(payment);
    paymentsByOrder.set(payment.orderId, history);
  }

  const customers = new Map();
  for (const order of orders) {
    if (order.status !== 'ready' && order.status !== 'partial') continue;
    const history = paymentsByOrder.get(order.id) ?? [];
    const paid = history.reduce((sum, payment) => sum + payment.amount, 0);
    const balance = order.total - paid;
    if (balance <= 0) continue;

    const customer = customers.get(order.customerId) ?? {
      id: order.customerId,
      name: order.customer,
      phone: order.phone,
      balance: 0,
      orders: [],
    };
    customer.balance += balance;
    customer.orders.push({ order, history, paid, balance });
    customers.set(customer.id, customer);
  }
  return [...customers.values()].sort((a, b) => b.balance - a.balance || a.name.localeCompare(b.name, 'ru'));
}

export function Debts({ orders, payments, loading, error, onOrder }) {
  const customers = error || loading || payments === null ? null : customerDebts(orders, payments);
  return <>
    <div className="heading"><h1>Долги</h1></div>
    {error ? <p className="panel error" role="alert">Не удалось загрузить данные о задолженности.</p>
      : customers === null ? <p className="panel" role="status">Загрузка…</p>
      : customers.length === 0 ? <p className="panel">По готовым заказам долгов нет.</p>
      : <section className="panel stack">
        <h2>Общий долг {money.format(customers.reduce((sum, customer) => sum + customer.balance, 0) / 100)}</h2>
        {customers.map(customer => <details key={customer.id} className="history-order">
          <summary>{customer.name}{customer.phone && ' · ' + customer.phone} · {money.format(customer.balance / 100)}</summary>
          <div className="stack">
            {customer.orders.map(({ order, history, paid, balance }) => <div key={order.id} className="order-payments stack">
              <div className="actions"><button type="button" onClick={() => onOrder(order.id)}>
                Заказ № {order.id} · {order.car}{order.plate && ' · ' + order.plate}
              </button></div>
              <p>Оплачено {money.format(paid / 100)} · Осталось {money.format(balance / 100)}</p>
              {history.length === 0 ? <p className="muted">Платежей пока нет.</p> : <ul className="items" aria-label="История оплаты">
                {history.map(payment => <li key={payment.id}>
                  <span>{calendarDate.format(new Date(payment.paidOn + 'T00:00:00'))}</span>
                  <strong>{money.format(payment.amount / 100)}</strong>
                </li>)}
              </ul>}
            </div>)}
          </div>
        </details>)}
      </section>}
  </>;
}
