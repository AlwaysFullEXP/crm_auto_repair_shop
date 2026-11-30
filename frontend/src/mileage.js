import { orderVisitTimestamp } from './shared.js';

const kilometers = new Intl.NumberFormat('ru-RU');

export function formatMileage(value) {
  return kilometers.format(Number(value)) + ' км';
}

export function mileageByVehicle(orders, now = Date.now()) {
  const vehicles = new Map();
  for (const order of orders) {
    if (!order.vehicleId || order.mileage == null || order.mileage === '' || order.status === 'cancelled') continue;
    const timestamp = orderVisitTimestamp(order);
    if (!Number.isFinite(timestamp) || timestamp > now) continue;
    if (!vehicles.has(order.vehicleId)) vehicles.set(order.vehicleId, []);
    vehicles.get(order.vehicleId).push({ orderId: order.id, mileage: order.mileage, timestamp });
  }
  for (const history of vehicles.values()) {
    history.sort((a, b) => b.timestamp - a.timestamp || b.orderId - a.orderId);
  }
  return vehicles;
}
