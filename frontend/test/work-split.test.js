import test from 'node:test';
import assert from 'node:assert/strict';
import { equalShares, splitAmounts, workEmployees } from '../src/shared.js';

test('Доли от фонда и список исполнителей', () => {
  const split = { rate: 5000, shares: [{ employeeId: 1, percent: 6000 }, { employeeId: 2, percent: 4000 }] };
  assert.deepEqual(splitAmounts(1000000, split), { pool: 500000, amounts: [300000, 200000], percent: 10000 });
  assert.deepEqual(workEmployees({ employeeId: 3 }, { split }), [1, 2]);
  assert.deepEqual(workEmployees({ employeeId: 3 }, {}), [3]);
});

test('Деление на троих сохраняет все копейки', () => {
  const shares = equalShares([{}, {}, {}]);
  const result = splitAmounts(101, { rate: 5000, shares });
  assert.equal(result.percent, 10000);
  assert.equal(result.amounts.reduce((sum, amount) => sum + amount), 51);
});
