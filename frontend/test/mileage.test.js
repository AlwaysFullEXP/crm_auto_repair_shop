import assert from 'node:assert/strict';
import test from 'node:test';
import { formatMileage, mileageByVehicle } from '../src/mileage.js';

test('mileage follows visit dates and keeps each valid reading with its vehicle', () => {
  const now = Date.parse('2026-11-30T23:00:00Z');
  const history = mileageByVehicle([
    { id: 5, vehicleId: 1, mileage: '25000', status: 'new', visitAt: '2026-12-02T11:00' },
    { id: 4, vehicleId: 1, mileage: '20000', status: 'cancelled', visitAt: '2026-11-25T11:00' },
    { id: 3, vehicleId: 1, mileage: '10000', status: 'active', visitAt: '2026-11-12T11:00' },
    { id: 2, vehicleId: 1, mileage: '15000', status: 'closed', visitAt: '2026-11-22T11:00' },
    { id: 7, vehicleId: 1, mileage: '', status: 'new', visitAt: '2026-11-29T11:00' },
    { id: 1, vehicleId: 1, mileage: '0', status: 'closed', createdAt: '2026-10-22T08:00:00Z' },
    { id: 6, vehicleId: 2, mileage: '70000', status: 'closed', createdAt: '2026-11-26T08:00:00Z' },
  ], now);

  assert.deepEqual(history.get(1).map(({ orderId, mileage }) => [orderId, mileage]), [[2, '15000'], [3, '10000'], [1, '0']]);
  assert.equal(history.get(2)[0].mileage, '70000');
  assert.equal(formatMileage(history.get(1).at(-1).mileage), '0 км');
});
