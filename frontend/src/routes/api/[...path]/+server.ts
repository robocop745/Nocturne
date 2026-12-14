import { env } from '$env/dynamic/private';
import { error, type RequestHandler } from '@sveltejs/kit';

const read =
  /^(health|auth\/me|home|search|suggest|photos|(?:studios|performers)(?:\/\d+)?|scenes\/\d+(?:\/playback)?|media\/[a-zA-Z0-9_-]+(?:\/[a-zA-Z0-9_-]+)*(?:\.[a-zA-Z0-9]+)?)$/;
const write = /^(auth\/(?:login|logout)|scenes\/\d+\/(?:interaction|tags))$/;

const proxy: RequestHandler = async ({ request, params, url }) => {
  const path = params.path ?? '';
  const post = request.method === 'POST';
  if (!(post ? write : read).test(path)) error(404);
  const media = path.startsWith('media/');
  const headers = new Headers();
  for (const key of ['origin', 'content-type', 'cookie', 'range', 'if-range']) {
    const value = request.headers.get(key);
    if (value) headers.set(key, value);
  }
  headers.set('accept-encoding', 'identity');
  const upstream = await fetch(
    (env.API_ORIGIN || 'http://127.0.0.1:8080') + '/api/' + path + url.search,
    {
      method: request.method,
      headers,
      redirect: 'error',
      signal: media
        ? request.signal
        : AbortSignal.any([request.signal, AbortSignal.timeout(30000)]),
      body: post ? await request.arrayBuffer() : undefined,
    },
  ).catch(() => error(503, 'API nicht erreichbar'));
  if (
    upstream.status === 404 &&
    ['home', 'search', 'suggest', 'studios', 'performers', 'photos'].includes(
      path,
    )
  )
    error(501);
  const result = new Headers({
    'cache-control': 'private, no-store',
    'x-content-type-options': 'nosniff',
    'referrer-policy': 'no-referrer',
  });
  for (const key of [
    'content-type',
    'set-cookie',
    'content-range',
    'accept-ranges',
    'etag',
    'last-modified',
    'content-disposition',
  ]) {
    const value = upstream.headers.get(key);
    if (value) result.set(key, value);
  }
  if (
    !upstream.headers.has('content-encoding') &&
    upstream.headers.has('content-length')
  )
    result.set('content-length', upstream.headers.get('content-length')!);
  return new Response(upstream.body, {
    status: upstream.status,
    headers: result,
  });
};
export const GET = proxy;
export const POST = proxy;
