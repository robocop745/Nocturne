/// <reference lib="webworker" />
import { build, files, version } from '$service-worker';
const sw = self as unknown as ServiceWorkerGlobalScope;
const cacheName = 'nocturne-ui-' + version;
const assets = new Set([...build, ...files]);
sw.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(cacheName).then((cache) => cache.addAll([...assets])),
  );
});
sw.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((k) => k.startsWith('nocturne-ui-') && k !== cacheName)
            .map((k) => caches.delete(k)),
        ),
      ),
  );
});
sw.addEventListener('fetch', (event) => {
  const req = event.request,
    url = new URL(req.url);
  if (
    req.method !== 'GET' ||
    url.origin !== sw.location.origin ||
    url.pathname.startsWith('/api/')
  )
    return;
  if (req.mode === 'navigate') {
    event.respondWith(
      fetch(req).catch(
        async () =>
          (await caches.match(
            sw.navigator.language.startsWith('en')
              ? '/offline-en.html'
              : '/offline.html',
          )) || Response.error(),
      ),
    );
  } else if (!url.search && assets.has(url.pathname)) {
    event.respondWith(
      caches
        .open(cacheName)
        .then(async (cache) => (await cache.match(req)) || fetch(req)),
    );
  }
});
