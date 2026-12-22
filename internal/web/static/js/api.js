let onUnauthorized = null;

export function setUnauthorizedHandler(fn) {
  onUnauthorized = fn;
}

async function request(method, path, body, options = {}) {
  const headers = {
    'X-Requested-With': 'fetch',
    ...(options.headers || {})
  };
  const init = {
    method,
    credentials: 'same-origin',
    headers
  };

  if (body instanceof FormData) {
    init.body = body;
  } else if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }

  const res = await fetch(path, init);
  if (res.status === 401 && !options.ignoreAuth && onUnauthorized) {
    onUnauthorized();
  }

  const ct = res.headers.get('content-type') || '';
  let data = null;
  if (ct.includes('application/json')) {
    data = await res.json();
  } else if (!res.ok) {
    data = { error: await res.text() };
  }

  if (!res.ok) {
    const err = new Error((data && data.error) || `Request failed (${res.status})`);
    err.status = res.status;
    throw err;
  }
  return data;
}

export const api = {
  get: (path, opts) => request('GET', path, undefined, opts),
  post: (path, body, opts) => request('POST', path, body, opts),
  put: (path, body, opts) => request('PUT', path, body, opts),
  patch: (path, body, opts) => request('PATCH', path, body, opts),
  del: (path, opts) => request('DELETE', path, undefined, opts),
  delJSON: (path, body, opts) => request('DELETE', path, body, opts),
  uploadPhoto: (entryId, file, caption = '', bodyArea = '') => {
    const fd = new FormData();
    fd.append('photo', file);
    if (caption) fd.append('caption', caption);
    if (bodyArea) fd.append('body_area', bodyArea);
    return request('POST', `/api/entries/${encodeURIComponent(entryId)}/photos`, fd);
  },
  exportURL: (format) => `/api/export?format=${encodeURIComponent(format)}`
};
