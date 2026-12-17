export const money = new Intl.NumberFormat('ru-RU', { style: 'currency', currency: 'RUB' });
export const date = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium', timeStyle: 'short' });
export const calendarDate = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium' });

export function orderVisitTimestamp(order) {
  return Date.parse(order.visitAt || order.createdAt);
}
const quantityNumber = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 3 });

export function quantityValue(value) {
  const text = String(value).trim().replace(',', '.');
  return /^\d+(?:\.\d{1,3})?$/.test(text) ? Number(text) : NaN;
}

export function quantityLabel(quantity, unit) {
  return quantityNumber.format(quantity) + (unit === 'l' ? ' л' : ' шт.');
}

export function itemAmount(price, quantity) {
  return Math.round((price ?? 0) * Math.round(quantity * 1000) / 1000);
}

export function newRequestId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('');
}

export function downloadFile(file, filename) {
  const url = URL.createObjectURL(file);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

export async function request(path, method = 'GET', body) {
  const response = await fetch(path, {
    method,
    ...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error);
  return data;
}

export function localDateValue(value) {
  return [value.getFullYear(), value.getMonth() + 1, value.getDate()]
    .map(part => String(part).padStart(2, '0')).join('-');
}


export function workEmployeeId(order, item) {
  return item.employeeId || order.employeeId;
}

export function workEmployees(order, item) {
  return item.split?.shares.map(share => share.employeeId) ?? [workEmployeeId(order, item)];
}

export function equalShares(shares) {
  return shares.map((share, i) => ({ ...share,
    percent: Math.floor(10000 / shares.length) + Number(i < 10000 % shares.length) }));
}

export function splitAmounts(total, split) {
  const pool = Math.round(total * split.rate / 10000);
  let percent = 0;
  let paid = 0;
  const amounts = split.shares.map(share => {
    percent += Number(share.percent);
    const target = Math.round(pool * percent / 10000);
    const amount = target - paid;
    paid = target;
    return amount;
  });
  return { pool, amounts, percent };
}
