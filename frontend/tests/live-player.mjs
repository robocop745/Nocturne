// Launched from the isolated Go integration test after npm run build.
import { chromium } from '@playwright/test';
import { createServer } from 'node:http';
import { once } from 'node:events';
import assert from 'node:assert/strict';
const { handler } = await import('../build/handler.js');
const server = createServer(handler).listen(0, '127.0.0.1');
await once(server, 'listening');
const origin = 'http://127.0.0.1:' + server.address().port;
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH,
});
try {
  const page = await browser.newPage({ locale: 'de-DE' });
  await page.context().addCookies([
    {
      name: 'nocturne_session',
      value: process.env.TEST_SESSION,
      url: origin,
      httpOnly: true,
    },
  ]);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('response', (r) => {
    if (r.status() >= 400) errors.push([r.status(), new URL(r.url()).pathname]);
  });
  page.setDefaultTimeout(15000);
  await page.addInitScript(() => {
    const canPlay = HTMLMediaElement.prototype.canPlayType;
    HTMLMediaElement.prototype.canPlayType = function(type) {
      return type === 'application/vnd.apple.mpegurl' ? 'maybe' : canPlay.call(this,type);
    };
  });
  await page.goto(origin + process.argv[2]);
  const video = page.locator('video');
  await page.locator('.surface').click();
  await page.getByText('Direct Play', { exact: true }).waitFor();
  await page.waitForFunction(
    () => document.querySelector('video')?.readyState >= 2,
  );
  await video.evaluate((v) => { v.pause(); v.currentTime = 0; });
  await page.getByLabel('Zeitposition').hover();
  await page.locator('.tip image').waitFor();
  await page.getByLabel('Qualität').selectOption('480');
  await page.getByText('CPU', { exact: true }).waitFor();
  await page.waitForFunction(
    () => document.querySelector('video')?.videoHeight === 480,
  );
  assert.ok(await video.evaluate(v=>v.currentSrc.startsWith('blob:')));
  await page.locator('h1').click();
  const sought = page.waitForResponse((r) =>
    r.url().includes('offset_seconds=10.000'),
  );
  await page.keyboard.press('l');
  assert.equal((await (await sought).json()).offset_seconds, 10);
  await page.waitForFunction(
    () => document.querySelector('video')?.readyState >= 2,
  );
  await page.keyboard.press('k');
  await page.waitForFunction(
    () => document.querySelector('video')?.currentTime > 0.1,
  );
  assert.equal(await video.evaluate((v) => v.error), null);
  await page.getByLabel('Bild 1 öffnen').click();
  await page.waitForFunction(
    () => document.querySelector('.canvas img')?.naturalWidth === 480,
  );
  const download = page.waitForEvent('download');
  await page.getByLabel('Herunterladen').click();
  assert.equal(await (await download).failure(), null);
  if (process.env.TEST_MEILI_URL) {
    await page.goto(origin + '/admin');
    const scan = page.getByRole('region', { name: 'Bibliotheks-Scan' });
    const reindex = page.getByRole('region', { name: 'Meilisearch' });
    const accepted = page.waitForResponse((r) =>
      r.url().endsWith('/whisparr/scan'),
    );
    await scan.getByRole('button').click();
    assert.equal((await accepted).status(), 202);
    await scan.getByText('Läuft …').waitFor();
    await scan.getByText('Abgeschlossen').waitFor();
    await scan.getByText('1 von 1 Instanzen geprüft').waitFor();
    await reindex.getByRole('button').click();
    await reindex.getByText('Abgeschlossen').waitFor();
    await reindex.getByText(/Dokumente · Indizes aktiviert/).waitFor();
    await page.goto(origin + '/library?pictures=1');
    await page.getByRole('button', { name: 'Mix speichern' }).click();
    await page.getByLabel('Mix-Name').fill('Fotos');
    await page.getByRole('button', { name: 'Speichern', exact: true }).click();
    await page.getByText('Mix gespeichert.').waitFor();
    await page.goto(origin + '/');
    await page.getByRole('link', { name: 'Fotos', exact: true }).click();
    await page.locator('.cards .card').first().waitFor();
    assert.equal(new URL(page.url()).searchParams.get('pictures'), '1');
    page.once('dialog', (dialog) => dialog.accept());
    await page.getByRole('button', { name: 'Mix löschen Fotos' }).click();
    await page.getByText('Mix gelöscht.').waitFor();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
  server.closeAllConnections();
  server.close();
}
