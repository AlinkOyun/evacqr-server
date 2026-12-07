// Тонкая обёртка над fetch: JSON, CSRF-токен, единый тип ошибки.
let csrfToken = null;

export function setCsrf(token) { csrfToken = token; }

export class ApiError extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

export async function api(method, url, body) {
  const opts = { method, credentials: 'same-origin', headers: {} };
  if (body instanceof FormData) {
    opts.body = body;
  } else if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  if (method !== 'GET' && csrfToken) opts.headers['X-CSRF-Token'] = csrfToken;

  let res;
  try {
    res = await fetch(url, opts);
  } catch {
    throw new ApiError(0, 'Нет связи с сервером');
  }
  if (res.status === 204) return null;
  let data = null;
  if ((res.headers.get('content-type') || '').includes('json')) {
    data = await res.json().catch(() => null);
  }
  if (!res.ok) throw new ApiError(res.status, (data && data.error) || `Ошибка ${res.status}`);
  return data;
}
