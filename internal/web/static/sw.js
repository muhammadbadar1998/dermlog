const CACHE_NAME = 'dermlog-shell-v20';
const SHELL_ASSETS = [
  '/',
  '/index.html',
  '/manifest.webmanifest',
  '/css/app.css',
  '/js/app.js',
  '/js/api.js',
  '/js/dom.js',
  '/js/scenery.js',
  '/js/chart.js',
  '/js/views/login.js',
  '/js/views/log.js',
  '/js/views/history.js',
  '/js/views/report.js',
  '/js/views/situations.js',
  '/js/views/explore.js',
  '/js/views/settings.js',
  '/icons/icon.svg',
  '/icons/icon-192.png',
  '/icons/icon-512.png'
];

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME)
      .then((cache) => cache.addAll(SHELL_ASSETS.map((url) => new Request(url, { cache: 'no-cache' }))))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Never cache private API data, auth flows, or health checks.
  if (
    url.pathname.startsWith('/api/') ||
    url.pathname.startsWith('/auth/') ||
    url.pathname.startsWith('/oauth/') ||
    url.pathname.startsWith('/.well-known/') ||
    url.pathname === '/mcp' ||
    url.pathname.startsWith('/mcp/') ||
    url.pathname === '/healthz'
  ) {
    return;
  }

  // Network-first for HTML, JS, and CSS so un-hashed ES module graphs never mix stale & fresh files.
  const isCode =
    req.mode === 'navigate' ||
    url.pathname === '/' ||
    url.pathname === '/index.html' ||
    url.pathname.endsWith('.js') ||
    url.pathname.endsWith('.css');

  if (isCode) {
    event.respondWith(
      fetch(req, { cache: 'no-cache' })
        .then((res) => {
          if (res.ok) {
            const clone = res.clone();
            const key = (req.mode === 'navigate' || url.pathname === '/') ? '/index.html' : req;
            caches.open(CACHE_NAME).then((cache) => cache.put(key, clone));
          }
          return res;
        })
        .catch(() => caches.match((req.mode === 'navigate' || url.pathname === '/') ? '/index.html' : req))
    );
    return;
  }

  // Stale-while-revalidate for icons and other static shell assets.
  event.respondWith(
    caches.match(req).then((cached) => {
      const network = fetch(req)
        .then((res) => {
          if (res.ok) {
            const clone = res.clone();
            caches.open(CACHE_NAME).then((cache) => cache.put(req, clone));
          }
          return res;
        })
        .catch(() => cached);
      return cached || network;
    })
  );
});
