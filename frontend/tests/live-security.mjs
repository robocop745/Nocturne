// Run only from TestSecurity against its disposable user and isolated Go router.
import { chromium } from '@playwright/test';
import { createServer } from 'node:http';
import { once } from 'node:events';
import { createHmac } from 'node:crypto';
import assert from 'node:assert/strict';
const { handler } = await import('../build/handler.js');
const server = createServer(handler).listen(0, '127.0.0.1');
await once(server, 'listening');
const origin = 'http://127.0.0.1:' + server.address().port;
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH,
});
function totp(secret) {
  const bits = Array.from(secret, (c) =>
    'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0'),
  ).join('');
  const key = Buffer.from(bits.match(/.{8}/g).map((v) => parseInt(v, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const hash = createHmac('sha1', key).update(counter).digest();
  return String(
    (hash.readUInt32BE(hash.at(-1) & 15) & 0x7fffffff) % 1000000,
  ).padStart(6, '0');
}
try {
  const page = await browser.newPage({
    locale: 'de-DE',
    viewport: { width: 390, height: 844 },
  });
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  const main = await page.goto(origin + '/admin');
  assert.equal(main.headers()['x-frame-options'], 'DENY');
  assert.match(main.headers()['content-security-policy'], /nonce-/);
  await page.getByLabel('Benutzername').fill(process.env.TEST_ADMIN);
  await page
    .getByLabel('Passwort', { exact: true })
    .fill(process.env.TEST_PASS);
  await page.getByText('Anmelden', { exact: true }).click();
  await page.getByLabel('Aktuelles Passwort').fill(process.env.TEST_PASS);
  await page.getByText('QR-Code erstellen').click();
  await page.waitForFunction(
    () => document.querySelector('img[alt*="Authenticator"]')?.naturalWidth > 0,
  );
  const secret = await page.locator('code').innerText();
  await page.getByLabel('Bestätigungscode').fill(totp(secret));
  await page.getByText('2FA aktivieren').click();
  assert.equal((await page.locator('pre').innerText()).split('\n').length, 10);
  await page.getByText('Codes gesichert').click();
  await page.getByText('NVIDIA NVENC').waitFor();
  await page.getByRole('button', { name: 'Konten', exact: true }).click();
  await page.getByText('Konto anlegen').click();
  await page.getByLabel('Benutzername').fill(process.env.TEST_USER);
  await page
    .getByLabel('Passwort', { exact: true })
    .fill(process.env.TEST_PASS);
  await page.getByLabel('Whitelist erzwingen').check();
  await page.getByLabel('Maximale Bitrate').fill('6');
  await page.getByLabel('Mobiles Limit').fill('2');
  await page.getByLabel('Parallele Transcodes').fill('1');
  await page.getByLabel('Maximale Auflösung').selectOption({ label: '720p' });
  await page.getByLabel('Ausgabecodec').selectOption('hevc');
  await page.getByText('Konto speichern').click();
  await page.getByText('Konto gespeichert.').waitFor();
  await page.getByText(process.env.TEST_USER, { exact: true }).click();
  assert.equal(await page.getByLabel('Maximale Bitrate').inputValue(), '6');
  assert.equal(await page.getByLabel('Mobiles Limit').inputValue(), '2');
  assert.equal(await page.getByLabel('Parallele Transcodes').inputValue(), '1');
  assert.equal(
    await page
      .getByLabel('Maximale Auflösung')
      .locator('option:checked')
      .innerText(),
    '720p',
  );
  assert.equal(await page.getByLabel('Ausgabecodec').inputValue(), 'hevc');
  assert.equal(await page.getByLabel('Whitelist erzwingen').isChecked(), true);
  await page.getByRole('button', { name: 'Whisparr', exact: true }).click();
  await page.getByText('Instanz anlegen').click();
  assert.equal(await page.getByLabel('Nocturne-Pfad').inputValue(), '/media');
  await page.goto(origin + '/profile');
  await page.getByText(/Dieses Gerät/).waitFor();
  await page.getByLabel('Sprache').selectOption('en');
  await page.getByText('Profile & security').waitFor();
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
  server.closeAllConnections();
  server.close();
}
