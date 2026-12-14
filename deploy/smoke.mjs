import assert from 'node:assert/strict';
const { PUBLIC_ORIGIN: origin, ADMIN_PASSWORD: password, ADMIN_USER: username = 'admin' } = process.env;
assert(origin && password, 'PUBLIC_ORIGIN and ADMIN_PASSWORD required');
const call = (path, options={}) => fetch(origin+'/api/'+path,options);
const login = (value, site=origin) => call('auth/login',{
 method:'POST', headers:{origin:site,'content-type':'application/json'},
 body:JSON.stringify({username,password:value})
});
for (const path of ['/', '/robots.txt', '/moon.svg', '/api/health']) {
  const response = await fetch(origin + path);
  assert.equal(response.status, 200);
  assert.equal(response.headers.get('x-robots-tag'), 'noindex, nofollow, noarchive');
  assert.equal(response.headers.get('x-frame-options'), 'DENY');
  assert.equal(response.headers.get('referrer-policy'), 'no-referrer');
  assert.equal(response.headers.get('x-content-type-options'), 'nosniff');
  assert.match(response.headers.get('content-security-policy'), /frame-ancestors 'none'/);
  const body = await response.text();
  if (path === '/') assert.match(body, /Nocturne/);
  if (path === '/robots.txt') assert.match(body, /Disallow: \//);
}
assert.deepEqual(await (await call('health')).json(),{postgres:true,meilisearch:true});
assert.equal((await call('auth/me')).status,401);
assert.equal((await login('invalid','https://invalid.example')).status,403);
assert.equal((await login('invalid')).status,401);
const result = await login(password);
assert.equal(result.status,200);
assert.equal((await result.json()).role,'admin');
const session = result.headers.get('set-cookie');
assert.match(session,/HttpOnly/i);
assert.match(session,/SameSite=Strict/i);
if(origin.startsWith('https:')) assert.match(session,/; Secure/i);
const headers = {origin,cookie:session.split(';')[0]};
assert.equal((await (await call('auth/me',{headers})).json()).username,username);
assert.equal((await call('auth/logout',{method:'POST',headers})).status,204);
assert.equal((await call('auth/me',{headers})).status,401);
console.log('UI, health, origin, password, cookie and session revocation passed');
