import { createServer } from 'node:http';
import { handler } from './build/handler.js';

// Run before adapter-node's static file handler as well as Kit routes.
if (process.env.ADDRESS_HEADER)
  throw new Error(
    'Use TRUSTED_PROXIES on the backend instead of ADDRESS_HEADER',
  );
const server = createServer((req, res) => {
  res.setHeader('X-Robots-Tag', 'noindex, nofollow, noarchive');
  res.setHeader('X-Frame-Options', 'DENY');
  res.setHeader('X-Content-Type-Options', 'nosniff');
  res.setHeader('Referrer-Policy', 'no-referrer');
  res.setHeader(
    'Content-Security-Policy',
    "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; worker-src 'self'; connect-src 'self'; script-src 'self'",
  );
  handler(req, res);
});
server.listen(Number(process.env.PORT || 3000), process.env.HOST || '0.0.0.0');
for (const signal of ['SIGINT', 'SIGTERM'])
  process.once(signal, () => server.close());
