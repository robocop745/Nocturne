import { env } from '$env/dynamic/private';
import { error, type RequestHandler } from '@sveltejs/kit';

const read =
  /^(labels|admin\/library|admin\/inventory|mixes|tags|admin\/search\/status|admin\/(?:users|issues|system)|admin\/whisparr(?:\/status)?|health|auth\/(?:me|sessions)|home|search|suggest|photos|(?:studios|performers)(?:\/\d+)?|scenes\/\d+(?:\/playback)?|media\/[a-zA-Z0-9_-]+(?:\/[a-zA-Z0-9_-]+)*(?:\.[a-zA-Z0-9]+)?)$/;
const write =
  /^(labels|admin\/library|admin\/(?:inventory|curate)|mixes(?:\/delete)?|admin\/(?:queue|retry|photos|trickplay|users|previews|cache)|admin\/search\/reindex|webhooks\/whisparr|admin\/whisparr(?:\/(?:test|sync|scan|rotate))?|auth\/(?:login|logout|setup|activate|revoke|language)|scenes\/\d+\/(?:interaction|tags|stop))$/;

const proxy: RequestHandler = async ({
  request,
  params,
  url,
  getClientAddress,
}) => {
  const path = params.path ?? '';
  const post = !['GET', 'HEAD'].includes(request.method);
  if (['PUT', 'DELETE'].includes(request.method) && path !== 'admin/whisparr')
    error(404);
  if (!(post ? write : read).test(path)) error(404);
  const media = path.startsWith('media/');
  const headers = new Headers();
  for (const key of [
    'origin',
    'content-type',
    'cookie',
    'x-webhook-token',
    'range',
    'if-range',
  ]) {
    const value = request.headers.get(key);
    if (value) headers.set(key, value);
  }
  // Append the actual socket peer. Go discards every hop left of the first untrusted IP.
  const peer = getClientAddress();
  const prior =
    request.headers.get('x-forwarded-for') || request.headers.get('x-real-ip');
  headers.set('x-forwarded-for', prior ? prior + ', ' + peer : peer);
  headers.set('user-agent', request.headers.get('user-agent') || '');
  headers.set('accept-encoding', 'identity');
  const upstream = await fetch(
    (env.API_ORIGIN || 'http://127.0.0.1:8080') + '/api/' + path + url.search,
    {
      method: request.method,
      headers,
      redirect: 'error',
      signal: media
        ? request.signal
        : AbortSignal.any([
            request.signal,
            AbortSignal.timeout(path === 'admin/curate' ? 250000 : 30000),
          ]),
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
    'retry-after',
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
export const PUT = proxy;
export const DELETE = proxy;
