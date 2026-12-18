import { test, expect } from '@playwright/test';
test('dashboard, autocomplete, URL filters and history', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByText('Weiterschauen')).toBeVisible();
  await page.getByLabel('Suche', { exact: true }).fill('pol');
  await page.locator('.suggest').getByText('Blau').click();
  await expect(page).toHaveURL(/tag=2/);
  await page.getByRole('button', { name: 'Blau eingeschlossen' }).click();
  await expect(page).toHaveURL(/exclude=2/);
  await expect(page.getByText('Keine passenden Szenen')).toBeVisible();
  await page.getByRole('button', { name: 'Blau ausgeschlossen' }).click();
  await expect(
    page.getByRole('button', { name: 'Blau neutral' }),
  ).toBeVisible();
  await page.goBack();
  await expect(
    page.getByRole('button', { name: 'Blau ausgeschlossen' }),
  ).toBeVisible();
  const performers = page
    .locator('.filter-panel')
    .getByRole('button', { name: 'Performer', exact: true });
  await expect(performers).toHaveAttribute('aria-expanded', 'false');
  await performers.click();
  await page.reload();
  await expect(performers).toHaveAttribute('aria-expanded', 'true');
  await page
    .getByRole('group', { name: 'Performer verknüpfen' })
    .getByText('OR')
    .click();
  await expect(page).toHaveURL(/performer_mode=OR/);
  await page.getByLabel('Suche', { exact: true }).fill('test');
  await expect(page).toHaveURL(/q=test/);
});
test('quality selector keeps its label after each stream switch', async ({ page }) => {
  await page.goto('/scenes/3');
  await page.locator('.surface').click();
  await expect(page.getByText('Direct Play', { exact: true })).toBeVisible();
  const quality = page.getByLabel('Qualität');
  for (const value of ['480', '720', '1080', 'original']) {
    const playback = page.waitForResponse((response) =>
      response.url().includes('/playback?quality=' + value + '&'),
    );
    await quality.selectOption(value);
    await playback;
    await expect(quality).toHaveValue(value);
    await expect(quality.locator('option:checked')).toHaveText(
      value === 'original' ? 'Original' : value + 'p',
    );
  }
});

// The local 32s fixture can be fully buffered before a seek. Model a cold target.
async function clearBufferedRanges(page) {
  await page.locator('video').evaluate(video => {
    Object.defineProperty(video, 'buffered', { get: () => ({ length: 0 }) });
  });
}

test('resume, progress, trickplay, quality and transcode seek', async ({
  page,
}) => {
  const saves = [];
  page.on('request', (req) => {
    if (req.url().endsWith('/interaction')) saves.push(req.postDataJSON());
  });
  await page.goto('/');
  await page.locator('.rail').first().getByText('Polarlicht').click();
  const video = page.locator('video');
  await expect
    .poll(() => video.evaluate((v) => v.currentTime))
    .toBeGreaterThanOrEqual(5);
  await expect.poll(() => video.evaluate((v) => v.paused)).toBe(false);
  await page.keyboard.press('k');
  await expect.poll(() => saves[0]?.progress_seconds).toBeGreaterThanOrEqual(5);
  await page.getByLabel('Zeitposition').hover();
  await expect(page.locator('.tip image')).toHaveAttribute(
    'href',
    /test.webp\?signature=test/,
  );
  const quality = page.getByLabel('Qualität');
  await quality.selectOption('1080');
  await expect(page.getByText('Remux', { exact: true })).toBeVisible();
  await expect
    .poll(() => video.evaluate((v) => v.readyState))
    .toBeGreaterThan(0);
  await quality.selectOption('720');
  await expect(page.getByText('NVENC')).toBeVisible();
  await expect(page.getByLabel('Zeitposition')).toBeEnabled();
  await page.locator('h1').click();
  await clearBufferedRanges(page);
  const playback = page.waitForRequest((r) =>
    r.url().includes('/playback?quality=720'),
  );
  await page.keyboard.press('l');
  const req = await playback;
  expect(
    Number(new URL(req.url()).searchParams.get('offset_seconds')),
  ).toBeGreaterThanOrEqual(15);
});
test('profile, gallery, keyboard and user actions', async ({ page }) => {
  await page.goto('/performers');
  await page.getByText('Robin').click();
  await expect(page.getByText('Alias')).toBeVisible();
  await page.getByText('Lichtstudie').click();
  await page.getByLabel('Bild 1 öffnen').click();
  await page.keyboard.press('ArrowRight');
  await expect(page.getByText('2 / 3')).toBeVisible();
  await page.keyboard.press('Escape');
  await page.getByLabel('Eigener Tag').fill('Privat');
  await page.getByLabel('Tag hinzufügen').click();
  await expect(page.getByText('Privat')).toBeVisible();
  await page.getByLabel('Favorit', { exact: true }).click();
  await expect(page.getByLabel('Favorit', { exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await page.getByLabel('4 Sterne').hover();
  await expect(page.locator('button.preview svg')).toHaveCount(4);
  await page.getByLabel('Eigener Tag').hover();
  await expect(page.locator('button.preview svg')).toHaveCount(0);
  await page.getByLabel('4 Sterne').click();
  await expect(page.getByLabel('4 Sterne')).toHaveAttribute(
    'aria-pressed',
    'true',
  );
});
test('mobile drawer and safe layout', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/library');
  await page.getByRole('button', { name: 'Filter', exact: true }).click();
  await page.getByRole('button', { name: 'Blau neutral' }).click();
  await page.getByText('Treffer anzeigen').click();
  await expect(page).toHaveURL(/tag=2/);
  await expect(page.locator('.bottom')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    375,
  );
});
test('proxy preserves signed range and rejects unrelated routes', async ({
  request,
}) => {
  const res = await request.get('/api/media/test.mp4?signature=test', {
    headers: { Range: 'bytes=0-63' },
  });
  expect(res.status()).toBe(206);
  expect((await res.body()).length).toBe(64);
  expect(res.headers()['content-range']).toMatch(/^bytes 0-63\//);
  expect((await request.get('/api/internal')).status()).toBe(404);
});
test('proxy forwards the retry delay when the webhook queue is full', async ({
  request,
}) => {
  const response = await request.post('/api/webhooks/whisparr', {
    data: { eventType: 'Download', movie: { id: 42 } },
  });
  expect(response.status()).toBe(503);
  expect(response.headers()['retry-after']).toBe('10');
});
test('service worker caches only UI assets and offers an offline fallback', async ({
  page,
  context,
}) => {
  await page.goto('/');
  await expect(page.getByText('Weiterschauen')).toBeVisible();
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  await page.reload();
  await expect(page.getByText('Weiterschauen')).toBeVisible();
  const paths = await page.evaluate(async () => {
    const keys = await caches.keys();
    return (await (await caches.open(keys[0])).keys()).map(
      (r) => new URL(r.url).pathname,
    );
  });
  expect(paths).toContain('/icon-512.png');
  expect(paths.some((path) => path.startsWith('/api/'))).toBe(false);
  await context.setOffline(true);
  await page.reload();
  await expect(page.getByText('Du bist offline')).toBeVisible();
});
test.describe('touch', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });
  test('touching the controls cancels a pending pause', async ({ page }) => {
    await page.goto('/scenes/3');
    const video = page.locator('video');
    const surface = page.locator('.surface');
    await surface.tap({ position: { x: 170, y: 65 } });
    await expect(video).toHaveJSProperty('paused', false);
    await surface.tap({ position: { x: 170, y: 65 } });
    await page.getByLabel('Lautstärke').tap();
    await page.waitForTimeout(400);
    await expect(video).toHaveJSProperty('paused', false);
    await page.getByLabel('Zeitposition').tap({ position: { x: 35, y: 12 } });
    await expect(video).toHaveJSProperty('paused', false);
    await expect(page.locator('.controls')).toHaveClass(/quiet/);
    await surface.tap({ position: { x: 155, y: 155 } });
    await page.waitForTimeout(400);
    await expect(video).toHaveJSProperty('paused', false);
  });

  test('double tap skips and swipe advances photos', async ({ page }) => {
    await page.goto('/scenes/3');
    await expect(page.getByLabel('Zeitposition')).toBeEnabled();
    const surface = page.locator('.surface');
    await surface.tap({ position: { x: 278, y: 62 } });
    await surface.tap({ position: { x: 278, y: 62 } });
    await expect
      .poll(() => page.locator('video').evaluate((v) => v.currentTime))
      .toBeCloseTo(10);
    await page.getByLabel('Bild 1 öffnen').tap();
    const session = await page.context().newCDPSession(page);
    const touch = (type, points) =>
      session.send('Input.dispatchTouchEvent', { type, touchPoints: points });
    await touch('touchStart', [{ x: 310, y: 400 }]);
    await touch('touchMove', [{ x: 60, y: 400 }]);
    await touch('touchEnd', []);
    await expect(page.getByText('2 / 3')).toBeVisible();
    await touch('touchStart', [
      { x: 135, y: 400 },
      { x: 235, y: 400 },
    ]);
    await touch('touchMove', [
      { x: 85, y: 400 },
      { x: 285, y: 400 },
    ]);
    await touch('touchEnd', []);
    await expect(page.locator('.canvas img')).toHaveCSS(
      'transform',
      /matrix\(2,/,
    );
  });
});
test('actual slider position is used when restarting a transcode', async ({
  page,
}) => {
  await page.goto('/scenes/3');
  await expect(page.getByLabel('Zeitposition')).toBeEnabled();
  await page.getByLabel('Qualität').selectOption('480');
  await page.locator('.surface').click();
  await expect(page.getByText('NVENC')).toBeVisible();
  const slider = page.getByLabel('Zeitposition');
  await expect(slider).toBeEnabled();
  await clearBufferedRanges(page);
  const playback = page.waitForRequest(
    (r) => r.url().includes('/playback?quality=480'),
    { timeout: 4000 },
  );
  await slider.click();
  const url = new URL((await playback).url());
  expect(Number(url.searchParams.get('offset_seconds'))).toBeCloseTo(16, 0);
});
test('expired session, login, account roles and unavailable catalogue', async ({
  page,
}) => {
  await page.route('**/api/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.route('**/api/auth/login', (r) =>
    r.fulfill({ json: { role: 'user', username: 'test' } }),
  );
  await page.route('**/api/home', (r) => r.fulfill({ status: 501 }));
  await page.goto('/');
  await page.getByLabel('Benutzername').fill('test');
  await page.getByLabel('Passwort', { exact: true }).fill('test');
  await page.getByRole('button', { name: 'Anmelden' }).click();
  await expect(page.getByText(/Medien-API/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Admin' })).toHaveCount(0);
});

test.describe('language preferences', () => {
  test.use({ locale: 'en-US' });
  test('browser default, media names and account preference', async ({
    page,
  }) => {
    await page.goto('/');
    await expect(page.getByText('Continue watching')).toBeVisible();
    await expect(
      page.locator('.rail').first().getByText('Polarlicht'),
    ).toBeVisible();
    await page.goto('/scenes/3');
    await expect(page.getByText('Blau', { exact: true })).toBeVisible();
    await expect(page.getByLabel('Quality')).toBeVisible();
    await page.getByRole('button', { name: /Resume/ }).click();
    await expect
      .poll(() => page.locator('video').evaluate((v) => v.currentTime))
      .toBeGreaterThanOrEqual(5);
    let language = '';
    await page.route('**/api/auth/me', (route) =>
      route.fulfill({ json: { role: 'admin', username: 'test', language } }),
    );
    await page.route('**/api/auth/language', (route) => {
      language = route.request().postDataJSON().language;
      return route.fulfill({ status: 204 });
    });
    await page.goto('/profile');
    await page.getByLabel('Language').selectOption('de');
    await expect(page.getByText('Profil & Sicherheit')).toBeVisible();
    await page.goto('/');
    await expect(page.getByText('Weiterschauen')).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', 'de');
  });
  test('mobile issue list and rescan', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 815 });
    await page.route('**/api/admin/**', (route) => {
      const path = new URL(route.request().url()).pathname;
      return route.fulfill({
        json: path.endsWith('issues')
          ? {
              issues: [
                {
                  instance_id: 1,
                  movie_id: 12,
                  delivery_id: 8,
                  attempts: 4,
                  file_id: 9,
                  event: 'Rename',
                  reason: 'ffprobe',
                  path: '/media/Sommer.mp4',
                  seen_at: '2026-01-02T03:04:05Z',
                },
              ],
            }
          : path.endsWith('status')
            ? { running: false, scan: { running: false } }
            : { streams: [] },
      });
    });
    await page.goto('/admin');
    await page.getByRole('button', { name: 'Issues' }).click();
    await expect(
      page.getByText('FFprobe could not analyze the file'),
    ).toBeVisible();
    await expect(page.getByText('/media/Sommer.mp4')).toBeVisible();
    await expect(page.getByText(/Webhook #8/)).toBeVisible();
    const delivery = page.waitForRequest('**/api/admin/retry');
    await page.getByRole('button', { name: 'Retry', exact: true }).click();
    expect((await delivery).postDataJSON()).toEqual({
      instance_id: 1,
      movie_id: 12,
      delivery_id: 8,
    });
    const scan = page.waitForRequest(
      (r) => r.method() === 'POST' && r.url().endsWith('/whisparr/scan'),
    );
    await page.getByRole('button', { name: 'Scan library' }).click();
    await scan;
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(375);
  });
});

test('save, reopen and delete a mix with repeated filters', async ({
  page,
}) => {
  let mixes = [];
  await page.route('**/api/mixes**', (route) => {
    const req = route.request();
    if (req.method() === 'GET') return route.fulfill({ json: mixes });
    if (req.url().endsWith('/delete')) {
      mixes = mixes.filter((m) => m.id !== req.postDataJSON().id);
      return route.fulfill({ status: 204 });
    }
    const mix = { ...req.postDataJSON(), id: 7 };
    mixes.push(mix);
    return route.fulfill({ status: 201, json: mix });
  });
  await page.goto(
    '/library?tag=2&tag=4&exclude=8&performer=1&performer=5&performer_mode=OR&page=2',
  );
  await page.getByLabel('Metadaten prüfen').selectOption('thumbnail');
  await expect(page).toHaveURL(/missing=thumbnail/);
  await page.getByRole('button', { name: 'Mix speichern' }).click();
  await page.getByLabel('Mix-Name').fill('Meine Auswahl');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByText('Mix gespeichert.')).toBeVisible();
  await page.goto('/');
  await page.getByRole('link', { name: 'Meine Auswahl' }).click();
  await expect(page.getByLabel('Metadaten prüfen')).toHaveValue('thumbnail');
  const params = new URL(page.url()).searchParams;
  expect(params.getAll('tag')).toEqual(['2', '4']);
  expect(params.getAll('performer')).toEqual(['1', '5']);
  expect(params.get('performer_mode')).toBe('OR');
  expect(params.get('exclude')).toBe('8');
  expect(params.has('page')).toBe(false);
  page.once('dialog', (d) => d.accept());
  await page.getByRole('button', { name: 'Mix löschen Meine Auswahl' }).click();
  await expect(page.getByRole('link', { name: 'Meine Auswahl' })).toHaveCount(
    0,
  );
});
test('one-handed quick mix, play and gallery on small screens', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 680 });
  const fits = async () =>
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(320);
  await page.goto('/');
  await page.getByRole('link', { name: 'Ungesehen in 4K' }).click();
  await expect(page).toHaveURL(/height=2160&unseen=1/);
  await expect(
    page.getByRole('button', { name: 'Ungesehen', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await fits();
  await page.goto('/scenes/3');
  await page.getByRole('button', { name: /Fortsetzen/ }).click();
  await expect(page.locator('.scene-actions').getByText('Pause')).toBeVisible();
  await fits();
  await page.getByRole('button', { name: 'Zur Galerie' }).click();
  await expect(page.locator('#gallery')).toBeInViewport();
  await expect
    .poll(() => page.locator('video').evaluate((v) => v.currentTime))
    .toBeGreaterThanOrEqual(5);
});

test('empty dashboard links directly to the Whisparr tab for admins', async ({
  page,
}) => {
  await page.route('**/api/home', (r) =>
    r.fulfill({ json: { resume: [], recent: [], sets: [], favorites: [] } }),
  );
  await page.route('**/api/admin/whisparr', (r) => r.fulfill({ json: [] }));
  await page.goto('/');
  await expect(page.locator('.vacancies h2')).toHaveText([
    'Weiterschauen',
    'Zuletzt hinzugefügt',
    'Neue Foto-Sets',
    'Favoriten',
  ]);
  await page.setViewportSize({ width: 320, height: 680 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    320,
  );
  await page.getByRole('link', { name: 'Whisparr & Scan' }).click();
  await expect(
    page.getByRole('heading', { name: 'Whisparr v3' }),
  ).toBeVisible();
});

test('regular accounts see localized empty hints without admin actions', async ({
  page,
}) => {
  await page.route('**/api/auth/me', (r) =>
    r.fulfill({ json: { role: 'user', username: 'test', language: 'en' } }),
  );
  await page.goto('/');
  await expect(
    page.getByText('Select the heart on a scene to save it here.'),
  ).toBeVisible();
  await expect(page.locator('.rail')).toHaveCount(3);
  await expect(page.locator('a[href^="/admin"]')).toHaveCount(0);
});

test('mobile inventory selects a photo set and opens the gallery without a player', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  const paths = ['/media/Unidentified/1.jpg', '/media/Unidentified/2.jpg'];
  await page.route('**/api/admin/**', (route) => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith('curate')) {
      expect(route.request().postDataJSON()).toMatchObject({
        title: 'Abend',
        paths,
        tags: ['Travel', 'Sky'],
      });
      return route.fulfill({ json: { id: 3 } });
    }
    return route.fulfill({
      json: {
        running: false,
        paths,
        issues: [],
        streams: [],
        scan: { running: false },
      },
    });
  });
  await page.route('**/api/scenes/3', async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      json: {
        ...(await response.json()),
        title: 'Abend',
        manual: true,
        photo_only: true,
      },
    });
  });
  await page.goto('/admin');
  await page.getByRole('button', { name: 'Meldungen' }).click();
  await page.getByText('Alle angezeigten Bilder auswählen').click();
  await page.getByLabel('Anzeigename').fill('Abend');
  await page
    .getByLabel('Gemeinsame Tags mit Komma trennen')
    .fill('Travel, Sky');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    360,
  );
  await page.getByText('In Bibliothek aufnehmen').click();
  await expect(page.getByRole('heading', { name: 'Abend' })).toBeVisible();
  await expect(page.locator('video')).toHaveCount(0);
  await page.getByLabel('Bild 1 öffnen').click();
  await expect(page.getByText('1 / 3')).toBeVisible();
});
test('manage a private label, assign it to a set and remove it', async ({
  page,
}) => {
  let labels = [];
  const actions = [];
  await page.route('**/api/labels', (route) => {
    if (route.request().method() === 'GET')
      return route.fulfill({ json: labels });
    const data = route.request().postDataJSON();
    actions.push(data);
    if (data.action === 'create' || data.action === 'rename')
      labels = [{ id: 7, name: data.name, source: 'custom' }];
    if (data.action === 'delete') labels = [];
    return route.fulfill({ json: { id: 7 } });
  });
  await page.goto('/library');
  await page.getByRole('button', { name: 'Manuell identifiziert' }).click();
  await expect(page).toHaveURL(/manual=1/);
  await page.getByText('Tags verwalten').click();
  await page.getByLabel('Neuer Tag').fill('Trip');
  await page.getByText('Tag erstellen').click();
  page.once('dialog', (d) => d.accept('Journey'));
  await page.getByText('Umbenennen').click();
  await expect(page.getByText('Journey')).toBeVisible();
  await page.getByText('Zuordnungen').click();
  await page.getByLabel('Szene oder Foto-Set suchen').fill('Polarlicht');
  await page.getByRole('button', { name: /Polarlicht/ }).click();
  await page.getByRole('button', { name: /Polarlicht.*Zuweisen/ }).click();
  await expect
    .poll(() => actions.at(-1))
    .toEqual({ action: 'assign', id: 7, scene: 3, set: 0 });
  await page.goto('/scenes/3');
  await page.getByText('Tags für dieses Foto-Set').click();
  await page.getByRole('button', { name: /Journey/ }).click();
  await expect(page.getByRole('link', { name: 'Journey' })).toBeVisible();
  await page.getByRole('button', { name: /Journey/ }).click();
  await expect(page.getByRole('link', { name: 'Journey' })).toHaveCount(0);
  expect(actions.slice(3)).toEqual(
    ['assign', 'remove'].map((action) => ({ action, id: 7, scene: 3, set: 6 })),
  );
  await page.goto('/tags');
  page.once('dialog', (d) => d.accept());
  await page.getByText('Löschen').click();
  await expect(page.getByText('Journey')).toHaveCount(0);
});

test('nested photo filters keep lightbox navigation and downloads in the selected folder', async ({
  page,
}) => {
  const paths = [
    '01.jpg',
    'Editors Picks/Set 2/01.jpg',
    'Editors Picks/Set 2/10.jpg',
    'Set 10/01.jpg',
  ];
  await page.route('**/api/scenes/3', async (route) => {
    const response = await route.fetch();
    const scene = await response.json();
    const set = scene.sets[0];
    set.pictures = paths.map((relative_path, i) => ({
      ...set.pictures[0],
      id: i + 1,
      relative_path,
      original: '/api/media/test.webp?signature=test&id=' + (i + 1),
      view: '/api/media/test.webp?signature=test&view=' + (i + 1),
    }));
    scene.picture_count = set.count = paths.length;
    await route.fulfill({ json: scene });
  });
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/scenes/3');
  const grid = page.locator('.masonry button');
  const folder = page.getByRole('combobox', { name: 'Unterordner' });
  await expect(grid).toHaveCount(4);
  await folder.selectOption({ label: 'Editors Picks/Set 2' });
  await expect(grid).toHaveCount(2);
  await grid.first().click();
  const download = page.getByLabel('Herunterladen');
  await expect(download).toHaveAttribute('href', /id=2$/);
  await expect(page.locator('dialog[open] img')).toHaveAttribute('src', /view=2$/);
  await page.keyboard.press('ArrowRight');
  await expect(download).toHaveAttribute('href', /id=3$/);
  await page.keyboard.press('Escape');
  await folder.selectOption({ label: 'Set 10' });
  await grid.first().click();
  await expect(download).toHaveAttribute('href', /id=4$/);
  await page.keyboard.press('Escape');
  await folder.selectOption({ label: 'Hauptordner' });
  await expect(grid).toHaveCount(1);
  await folder.selectOption({ index: 0 });
  await expect(grid).toHaveCount(4);
});

test('gallery and quality selection stay idle until play', async ({ page }) => {
  const starts = [];
  page.on('request', r => {
    if (r.url().includes('/playback?')) starts.push(r.url());
  });
  await page.goto('/scenes/3?set=6');
  await page.getByLabel('Bild 1 öffnen').click();
  await page.keyboard.press('Escape');
  await page.getByLabel('Qualität').selectOption('720');
  await page.getByLabel('Zeitposition').click();
  await expect(page.locator('.bigplay')).toBeVisible();
  expect(starts).toHaveLength(0);
  await page.locator('.surface').click();
  await expect(page.getByText('NVENC')).toBeVisible();
  expect(starts).toHaveLength(1);
  expect(starts[0]).toContain('quality=720');
});

test('admin can validate and persist the library path on mobile', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/admin');
  const input = page.getByLabel('Bibliothekspfad');
  const save = page.getByRole('button', { name: 'Pfad speichern' });
  await expect(input).toHaveValue('/media');
  await input.fill('/outside');
  await save.click();
  await expect(page.getByText(/Wähle einen lesbaren Ordner/)).toBeVisible();
  await input.fill('/media/Meine Filme');
  await save.click();
  await expect(page.getByText(/Pfad gespeichert/)).toBeVisible();
  await page.reload();
  await expect(input).toHaveValue('/media/Meine Filme');
});

test('admin monitors photo scan and pauses the preview queue', async ({page})=>{
  let paused = false;
  await page.route('**/api/admin/system',r=>r.fulfill({json:{
    streams:[], operations:{photos:{running:false,total:15,processed:15,failed:1},
    trickplay:{workers:1,running:0,paused,pending:12,completed:3,failed:0,eta_seconds:90120,last_method:"cpu-keyframes"},
    api_ms:{'/api/search':125}}
  }}));
  await page.route('**/api/admin/queue',r=>{
    paused=r.request().postDataJSON().paused;
    return r.fulfill({status:204});
  });
  await page.goto('/admin');
  await expect(page.getByText(/1 Tg. 1 Std. 2 Min./)).toBeVisible();
  await expect(page.getByRole('progressbar', { name: 'Trickplay-Fortschritt' })).toHaveAttribute('value', '3');
  await expect(page.getByText(/CPU · Schlüsselbilder/)).toBeVisible();
  await page.getByText('Trickplay pausieren').click();
  await expect(page.getByText(/Geschätzte Restzeit/)).toHaveCount(0);
  await expect(page.getByText('Trickplay fortsetzen')).toBeVisible();
  await expect(page.getByText(/15 \/ 15/)).toBeVisible();
  await page.getByText('Speicher und Diagnose').click();
  await expect(page.getByText('/api/search · 125 ms')).toBeVisible();
});

test('directory uses bounded pages and resets them on filtering',async({page})=>{
  await page.route('**/api/performers',r=>r.fulfill({json:Array.from({length:65},(_,i)=>({id:i+1,name:'Person '+String(i+1).padStart(2,'0')}))}));
  await page.goto('/performers');
  await expect(page.locator('.profiles a')).toHaveCount(60);
  await page.getByRole('button',{name:'Weiter',exact:true}).click();
  await expect(page.locator('.profiles a')).toHaveCount(5);
  await page.getByLabel('Namen filtern').fill('Person 01');
  await expect(page.locator('.profiles a')).toHaveCount(1);
});

test('compact tag filter preserves the original label and ID', async ({ page }) => {
  await page.route('**/api/search*', (route) =>
    route.fulfill({
      json: {
        total: 0,
        scenes: [],
        facets: { tags: [{ id: 17, name: 'Ball Gag', count: 2 }, { id: 19, name: 'Blau' }] },
      },
    }),
  );
  await page.goto('/library');
  const input = page.getByRole('searchbox', { name: 'Tags · Namen filtern' });
  const tag = page.getByRole('button', { name: 'Ball Gag neutral' });
  for (const q of ['ball-gag', 'ball_gag', 'ballgag', 'BALLGAGS']) {
    await input.fill(q);
    await expect(tag).toBeVisible();
    await expect(page.getByRole('button', { name: 'Blau neutral' })).toHaveCount(0);
  }
  await tag.click();
  await expect(page).toHaveURL(/tag=17/);
});

test('mobile maintenance distinguishes playback hold and CPU fallback', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/admin/system', (route) =>
    route.fulfill({
      json: {
        streams: [],
        operations: {
          trickplay: {
            workers: 1, running: 0, pending: 10650, completed: 6, failed: 0,
            playback_hold: true, cuda_requested: true, cuda: false, eta_seconds: 90000,
          },
          api_ms: {},
        },
      },
    }),
  );
  await page.goto('/admin');
  await expect(page.getByText(/Automatische Pause während/)).toBeVisible();
  await expect(page.getByText(/CUDA nicht verfügbar/)).toBeVisible();
  await expect(page.getByText(/Geschätzte Restzeit/)).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
});

test('mobile rows snap to whole cards and all quick filters fit', async ({ page }) => {
  await page.route('**/api/home', async (route) => {
    const home = await (await route.fetch()).json();
    home.resume.push({ ...home.resume[0], id: 8, title: 'Nächste Szene' });
    await route.fulfill({ json: home });
  });
  for (const width of [320, 390, 433, 471]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/');
    const row = page.locator('.rail').first();
    await expect(row.locator('.card')).toHaveCount(2);
    for (const strip of [row, page.locator('.strip')]) {
      expect(await strip.evaluate(el => el.clientWidth === el.firstElementChild.offsetWidth)).toBe(true);
    }
    await page.getByRole('button', { name: 'Nächster Mix' }).click();
    await expect(page.getByRole('link', { name: 'Szenen mit Foto-Set' })).toBeInViewport({ratio: 0.99});
    await page.locator('.rail-section').first().getByRole('button', { name: 'Weiter' }).click();
    await expect(row.getByText('Nächste Szene')).toBeInViewport({ratio: 0.99});
    await page.goto('/library');
    const filters = page.getByRole('group', {name:'Schnellfilter'});
    await expect(filters.getByRole('button')).toHaveCount(4);
    expect(await filters.evaluate(el=>el.clientWidth === el.scrollWidth)).toBe(true);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBe(width);
  }
  await page.getByRole('button', { name: 'Filter', exact: true }).click();
  await expect(page.getByRole('link', {name:/Tags verwalten/})).toBeVisible();
  await page.getByLabel('Metadaten prüfen').selectOption('thumbnail');
  await expect(page).toHaveURL(/missing=thumbnail/);
});

test('player volume, mute and restore work across stream changes', async ({ page }) => {
  await page.goto('/scenes/3');
  const volume = page.getByRole('slider', { name: 'Lautstärke' });
  const mute = page.getByRole('button', { name: 'Ton umschalten' });
  const video = page.locator('video');
  await volume.click();
  await expect(volume).toHaveValue('50');
  await volume.press('ArrowLeft');
  await expect(video).toHaveJSProperty('volume', 0.49);
  await expect(video).toHaveJSProperty('currentTime', 0);
  await volume.press('m');
  await expect(video).toHaveJSProperty('muted', true);
  await expect(volume).toHaveValue('0');
  await mute.click();
  await expect(volume).toHaveValue('49');
  await volume.press('Home');
  await expect(mute).toHaveAttribute('aria-pressed', 'true');
  await mute.click();
  await expect(video).toHaveJSProperty('volume', 0.49);
  await page.locator('.surface').click();
  await expect(page.getByText('Direct Play', { exact: true })).toBeVisible();
  await page.getByLabel('Qualität').selectOption('720');
  await expect(page.getByText('NVENC')).toBeVisible();
  await expect(page.getByLabel('Zeitposition')).toBeEnabled();
  await expect(video).toHaveJSProperty('volume', 0.49);
  await mute.click();
  await page.reload();
  await expect(mute).toHaveAttribute('aria-pressed', 'true');
  await volume.press('ArrowRight');
  await expect(video).toHaveJSProperty('muted', false);
  await expect(video).toHaveJSProperty('volume', 0.01);
});

test.describe('mobile volume', () => {
  test.use({ hasTouch: true, viewport: { width: 320, height: 680 } });
  test('touch changes volume without seeking or clipping the toolbar', async ({ page }) => {
    await page.goto('/scenes/3');
    const volume = page.getByLabel('Lautstärke');
    for (const width of [320, 390, 433, 768]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(volume).toBeVisible();
      const bounds = await volume.boundingBox();
      expect(bounds.width).toBeGreaterThanOrEqual(44);
      expect(bounds.height).toBeGreaterThanOrEqual(44);
      expect(await page.locator('.controls').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
      await volume.tap();
      await expect(page.locator('video')).toHaveJSProperty('currentTime', 0);
      expect(Number(await volume.inputValue())).toBeCloseTo(50, -1);
    }
  });

  test('device-only volume still allows mute', async ({ page }) => {
    await page.addInitScript(() => {
      Object.defineProperty(HTMLMediaElement.prototype, 'volume', {
        get: () => 1,
        set: () => {},
      });
    });
    await page.goto('/scenes/3');
    const mute = page.getByLabel('Ton umschalten');
    await mute.tap();
    await expect(page.locator('video')).toHaveJSProperty('muted', true);
    await expect(page.getByLabel('Lautstärke')).toHaveCount(0);
  });
});

test('buffered HLS seeks reuse the active transcode with its scene offset', async ({ page }) => {
  const starts = [];
  page.on('request', r => {
    if (r.url().includes('/playback?')) starts.push(r.url());
  });
  await page.goto('/scenes/3');
  await page.locator('.surface').click();
  const video = page.locator('video');
  await expect.poll(() => video.evaluate(v => v.paused)).toBe(false);
  await page.keyboard.press('k');
  await page.getByLabel('Zeitposition').click();
  await page.getByLabel('Qualität').selectOption('720');
  await expect(page.getByText('NVENC')).toBeVisible();
  await expect.poll(() => video.evaluate(v => v.buffered.length && v.buffered.end(0))).toBeGreaterThan(11);
  await page.locator('h1').click();
  await page.keyboard.press('l');
  await expect.poll(() => video.evaluate(v => v.currentTime)).toBeCloseTo(10, 0);
  await expect.poll(async () => Number(await page.getByLabel('Zeitposition').inputValue())).toBeCloseTo(26, 0);
  expect(starts).toHaveLength(2);
});

test('live trickplay distinguishes the running scene from the previous decoder', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/admin/system', route => route.fulfill({
    json: { streams: [], operations: { api_ms: {}, trickplay: {
      workers: 1, running: 1, pending: 10598, completed: 2, failed: 0,
      cuda: true, last_method: 'cuda-keyframes',
      active: [{ scene_id: 57, seconds: 552, method: 'cuda-full' }],
    } } },
  }));
  await page.goto('/admin');
  await expect(page.getByText(/Szene #57 · 9:12 · CUDA · Vollständige Dekodierung/)).toBeVisible();
  await expect(page.getByText(/Letzte Vorschau · CUDA · Schlüsselbilder/)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
});

test('padded trickplay sheets retain their full canvas', async ({ page }) => {
  await page.route('**/preview.vtt*', route => route.fulfill({
    contentType: 'text/vtt',
    body: 'WEBVTT\n\nNOTE sheet-size 640 90\n\n00:00:00.000 --> 00:00:32.000\ntest.webp#xywh=320,0,160,90',
  }));
  await page.goto('/scenes/3');
  await page.getByLabel('Zeitposition').hover();
  await expect(page.locator('.tip image')).toHaveAttribute('width', '640');
});

test('double click toggles fullscreen without starting playback', async ({
  page,
}) => {
  await page.goto('/scenes/3');
  const surface = page.locator('.surface');
  await surface.dblclick();
  await expect(page.locator('.player:fullscreen')).toHaveCount(1);
  await surface.dblclick();
  await expect(page.locator('.player:fullscreen')).toHaveCount(0);
  await page.waitForTimeout(400);
  await expect(page.locator('video')).toHaveJSProperty('paused', true);
});

test('responsive navigation, resume actions and search shortcut', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 768 });
  await page.goto('/');
  const toggle = page.getByLabel('Seitenleiste umschalten');
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('link', { name: 'Fortsetzen' })).toHaveAttribute(
    'href', '/scenes/3?t=5',
  );
  await expect(page.getByRole('link', { name: 'Details' })).toHaveAttribute(
    'href', '/scenes/3',
  );
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await toggle.click();
  await page.reload();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await page.keyboard.press('/');
  const search = page.getByLabel('Suche', { exact: true });
  await expect(search).toBeFocused();
  await page.keyboard.type('a/b');
  await expect(search).toHaveValue('a/b');
});

test('compact grids and removable filters survive narrow screens and long names', async ({ page }) => {
  await page.route('**/api/search*', async (route) => {
    const data = await (await route.fetch()).json();
    data.scenes = Array.from({ length: 8 }, (_, id) => ({
      ...data.scenes[0], id, title: 'Lang'.repeat(30),
    }));
    data.total = data.scenes.length;
    return route.fulfill({ json: data });
  });
  await page.setViewportSize({ width: 320, height: 680 });
  await page.goto('/library?tag=2&studio=4');
  await page.getByRole('button', { name: 'Filter entfernen · Blau' }).click();
  await expect(page).toHaveURL(/library\?studio=4$/);
  await page.getByRole('button', { name: 'Kompakte Karten' }).click();
  const grid = page.locator('.cards');
  await expect(grid).toHaveClass(/compact/);
  const columns = () => grid.evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(' ').length);
  expect(await columns()).toBe(2);
  for (const width of [320, 768, 1024, 1440]) {
    await page.setViewportSize({ width, height: 800 });
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    expect(await columns()).toBeGreaterThanOrEqual(2);
  }
  await page.goto('/photos');
  await expect(grid).toHaveClass(/compact/);
  await page.getByRole('button', { name: 'Große Karten' }).click();
  await expect(grid).not.toHaveClass(/compact/);
});

test('account checkboxes show native state and submit independent values', async ({ page }) => {
  let saved;
  await page.route('**/api/admin/users', route => {
    if (route.request().method() === 'POST') {
      saved = route.request().postDataJSON();
      return route.fulfill({ status: 204 });
    }
    return route.fulfill({ json: { users: [], tags: [] } });
  });
  await page.goto('/admin');
  await page.getByRole('button', { name: 'Konten', exact: true }).click();
  await page.getByText('Konto anlegen').click();
  const enabled = page.getByRole('checkbox', { name: 'Konto aktiv' });
  const whitelist = page.getByRole('checkbox', { name: 'Whitelist erzwingen' });
  await expect(enabled).toBeChecked();
  await expect(whitelist).not.toBeChecked();
  for (const box of [enabled, whitelist]) {
    await expect(box).not.toHaveCSS('appearance', 'none');
    await expect(box).toHaveCSS('padding', '0px');
  }
  await page.getByText('Konto aktiv', { exact: true }).click();
  await whitelist.focus();
  await page.keyboard.press('Space');
  await expect(enabled).not.toBeChecked();
  await expect(whitelist).toBeChecked();
  await page.getByLabel('Benutzername').fill('tester');
  await page.getByLabel('Passwort', { exact: true }).fill('test-password-12345');
  await page.getByText('Konto speichern').click();
  await expect.poll(() => saved).toMatchObject({ enabled: false, whitelist: true, role: 'user' });
});

test('player retries an unacknowledged completion with one stable ID', async ({ page }) => {
  const keys = [];
  await page.route('**/interaction', route => {
    const body = route.request().postDataJSON();
    if (body.ended) {
      keys.push(body.playback_id);
      if (keys.length === 1) return route.fulfill({ status: 503 });
    }
    return route.fulfill({ status: 204 });
  });
  await page.goto('/scenes/3');
  await page.locator('.surface').click();
  const video = page.locator('video');
  await expect.poll(() => video.evaluate(v => v.paused)).toBe(false);
  await video.dispatchEvent('ended');
  await expect.poll(() => keys.length).toBe(2);
  expect(keys[0]).toMatch(/^[a-f0-9]{32}$/);
  expect(keys[1]).toBe(keys[0]);
});

test('profile pages preserve the independent scene and photo offsets', async ({page}) => {
  await page.route('**/api/studios/4*', async route => {
    const data = await (await route.fetch()).json();
    await route.fulfill({ json: { ...data, count: 72, set_count: 70 } });
  });
  await page.goto('/studios/4');
  await page.getByRole('navigation', {name:'Szenen'}).getByText('Weiter').click();
  await expect(page).toHaveURL(/4\?page=2$/);
  await page.getByRole('navigation', {name:'Foto-Sets'}).getByText('Weiter').click();
  await expect(page).toHaveURL(/page=2&set_page=2$/);
  await expect(page.getByText('2 / 2')).toHaveCount(2);
});

test('removed photo pages return to the last available page', async ({page}) => {
  await page.route('**/api/photos?*', route =>
    route.fulfill({ json: { sets: [], total: 37 } }),
  );
  await page.goto('/photos?page=8');
  await expect(page).toHaveURL(/photos\?page=2$/);
  await expect(page.getByText('2 / 2')).toBeVisible();
  await page.route('**/api/studios/4*', route => {
    const params = new URL(route.request().url()).searchParams;
    return route.fulfill({
      json: {
        name: params.has('set_page') ? 'Old page' : 'Current page',
        count: 72,
        set_count: 0,
        scenes: [],
        sets: [],
      },
    });
  });
  await page.goto('/studios/4?page=2&set_page=4');
  await expect(page).toHaveURL(/studios\/4\?page=2$/);
  await expect(page.getByRole('heading', { name: 'Current page' })).toBeVisible();
  await expect(page.getByText('2 / 2')).toBeVisible();
});
