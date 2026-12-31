// Only content-hashed build files are cached: their URL changes whenever their
// content does. Pages and API calls always go to the network, so a deploy is
// picked up on the next load.
const CACHE_NAME = "docked-v2";
const MAX_CACHED_ASSETS = 200;

const cacheAsset = async (request, response) => {
  const cache = await caches.open(CACHE_NAME);
  await cache.put(request, response);
  // Keys are in insertion order, so this drops files from the oldest builds.
  const keys = await cache.keys();
  const excess = keys.slice(0, Math.max(0, keys.length - MAX_CACHED_ASSETS));
  await Promise.all(excess.map((key) => cache.delete(key)));
};

// Replace an older worker without waiting for its tabs to close.
self.addEventListener("install", () => self.skipWaiting());

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) =>
        Promise.all(names.filter((name) => name !== CACHE_NAME).map((name) => caches.delete(name)))
      )
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (
    request.method !== "GET" ||
    url.origin !== self.location.origin ||
    !url.pathname.startsWith("/assets/")
  ) {
    return;
  }

  event.respondWith(
    caches.match(request).then(async (cached) => {
      if (cached) return cached;
      const response = await fetch(request);
      const isHtml = (response.headers.get("Content-Type") || "").includes("text/html");
      if (response.status === 200 && !isHtml) {
        event.waitUntil(cacheAsset(request, response.clone()).catch(() => {}));
      }
      return response;
    })
  );
});
