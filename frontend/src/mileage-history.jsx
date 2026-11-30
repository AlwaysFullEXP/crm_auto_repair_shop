import React from 'react';
import { formatMileage } from './mileage.js';
import { calendarDate } from './shared.js';

export function MileageHistory({ readings }) {
  return <details className="history-order">
    <summary>История пробега{readings[0] && ' · ' + formatMileage(readings[0].mileage)}</summary>
    {readings.length === 0 ? <p className="muted">Показаний пока нет.</p> :
      <ul className="items">{readings.map(reading => <li key={reading.orderId}>
        <span>{calendarDate.format(reading.timestamp)} · заказ № {reading.orderId}</span>
        <strong>{formatMileage(reading.mileage)}</strong>
      </li>)}</ul>}
  </details>;
}
