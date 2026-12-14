import { env } from '$env/dynamic/private';
import { error, type RequestHandler } from '@sveltejs/kit';

const proxy: RequestHandler = async ({ request, params }) => {
 const path = params.path ?? '';
 if (!['health','auth/login','auth/logout','auth/me'].includes(path)) error(404);
 const headers = new Headers();
 for (const key of ['origin','content-type','cookie']) {
  const value = request.headers.get(key);
  if (value) headers.set(key,value);
 }
 const upstream = await fetch((env.API_ORIGIN || 'http://127.0.0.1:8080')+'/api/'+path,{
  method: request.method, headers, redirect:'error', signal:AbortSignal.timeout(10000),
  body: request.method==='POST' ? await request.arrayBuffer() : undefined
 }).catch(()=>error(503,'API nicht erreichbar'));
 const result = new Headers({'cache-control':'no-store'});
 for (const key of ['content-type','set-cookie']) {
  const value = upstream.headers.get(key);
  if (value) result.set(key,value);
 }
 return new Response(upstream.body,{status:upstream.status,headers:result});
};
export const GET = proxy;
export const POST = proxy;
