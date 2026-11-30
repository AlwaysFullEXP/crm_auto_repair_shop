import React, { useState } from 'react';

export function bookingValues(fields) {
  const workPost = Number(fields.workPost);
  return { visitAt: fields.visitAt, visitEndAt: workPost ? fields.visitEndAt : '', workPost };
}

export function BookingFields({ booking, required = false, busy = false }) {
  const [post, setPost] = useState(booking?.workPost || (required ? 1 : 0));
  return <div className="fields booking-fields">
    <label>Начало визита<input name="visitAt" type="datetime-local" required={post > 0} readOnly={busy}
      defaultValue={booking?.visitAt ?? ''} /></label>
    <label>Рабочий пост<select name="workPost" value={post} disabled={busy} onChange={event => setPost(Number(event.target.value))}>
      {!required && <option value={0}>Без поста</option>}
      <option value={1}>Пост 1</option><option value={2}>Пост 2</option>
    </select></label>
    {post > 0 && <label>Конец записи<input name="visitEndAt" type="datetime-local" required readOnly={busy}
      defaultValue={booking?.visitEndAt ?? ''} /></label>}
  </div>;
}
