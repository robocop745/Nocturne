// Standalone contract fixture. Never imported by the application.
import { createServer } from 'node:http';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
const dir = mkdtempSync(join(tmpdir(), 'nocturne-e2e-'));
const ffmpeg = (...args) =>
  execFileSync('ffmpeg', ['-loglevel', 'error', ...args], { cwd: dir });
ffmpeg(
  '-f',
  'lavfi',
  '-i',
  'testsrc2=size=480x270:rate=15',
  '-t',
  '32',
  '-c:v',
  'libx264',
  '-preset',
  'ultrafast',
  '-g',
  '30',
  '-movflags',
  '+faststart',
  'test.mp4',
);
ffmpeg(
  '-i',
  'test.mp4',
  '-c',
  'copy',
  '-hls_time',
  '2',
  '-hls_list_size',
  '0',
  'test.m3u8',
);
ffmpeg('-i', 'test.mp4', '-frames:v', '1', '-c:v', 'libwebp', 'test.webp');
process.on('exit', () => rmSync(dir, { recursive: true, force: true }));
const url = '/api/media/test.webp?signature=test';
const performer = { id: 1, name: 'Robin', image: url, count: 1 },
  studio = { id: 4, name: 'Aurora', count: 1 };
const tag = { id: 2, name: 'Blau', source: 'stashdb', count: 1 };
const pictures = [1, 2, 3].map((id) => ({
  id,
  width: 480,
  height: 270,
  thumbnail: url,
  original: url + '&id=' + id,
}));
const set = {
  id: 6,
  scene_id: 3,
  title: 'Lichtstudie',
  count: pictures.length,
  cover: url,
  pictures,
};
const scene = {
  id: 3,
  title: 'Polarlicht',
  duration_seconds: 32,
  progress_seconds: 5,
  studio,
  performers: [performer],
  tags: [tag],
  height: 1080,
  width: 1920,
  poster: url,
  favorite: false,
  has_pictures: true,
  picture_count: 3,
  sets: [set],
  can_tag: true,
  trickplay: '/api/media/preview.vtt',
};
const profile = {
  image: url,
  aliases: ['Alias'],
  metadata: { Land: 'Island' },
  scenes: [scene],
  sets: [set],
};
const user = { username: 'test', role: 'admin' };
const routes = {
  mixes: [],
  health: { postgres: true, meilisearch: true },
  'auth/me': user,
  'auth/sessions': [],
  'auth/login': user,
  home: { resume: [scene], recent: [scene], favorites: [], sets: [set] },
  photos: { sets: [set], total: 1 },
  performers: [performer],
  studios: [studio],
  'performers/1': { ...performer, ...profile },
  'studios/4': { ...studio, ...profile, studios: [studio] },
  'scenes/3': scene,
  suggest: { scenes: [scene], performers: [performer], tags: [tag] },
  'scenes/3/interaction': {},
  'scenes/3/tags': { id: 7, name: 'Privat', source: 'custom' },
};
let libraryPath = '/media';
createServer(async (req, res) => {
  const { pathname, searchParams: p } = new URL(req.url, 'http://localhost');
  const path = pathname.slice(5);
  function send(data, type = 'application/json') {
    res.setHeader('content-type', type);
    res.end(type === 'application/json' ? JSON.stringify(data) : data);
  }
  if (path === 'admin/library') {
    if (req.method === 'GET') return send({ path: libraryPath });
    let body = '';
    for await (const chunk of req) body += chunk;
    const value = JSON.parse(body).path;
    if (!value.startsWith('/media/')) return res.writeHead(422).end();
    libraryPath = value;
    return res.writeHead(204).end();
  }
  if (path === 'webhooks/whisparr' && req.method === 'POST') {
    res.writeHead(503, { 'Retry-After': '10' }).end();
    return;
  }
  if (path === 'search') {
    const count = p.has('exclude') ? 0 : 1;
    return send({
      scenes: count ? [scene] : [],
      total: count,
      facets: {
        tags: [tag],
        studios: [studio],
        performers: [performer],
        resolutions: [{ id: 1080, name: '1080p', count }],
      },
    });
  }
  if (path === 'scenes/3/playback') {
    const mode =
      p.get('quality') === 'original'
        ? 'direct'
        : p.get('quality') === '1080'
          ? 'remux'
          : 'transcode';
    return send({
      mode,
      encoder: mode === 'transcode' ? 'nvenc' : undefined,
      offset_seconds:
        mode === 'transcode' ? Number(p.get('offset_seconds')) : 0,
      url:
        '/api/media/test.' +
        (mode === 'direct' ? 'mp4' : 'm3u8') +
        '?signature=test',
    });
  }
  if (path === 'media/preview.vtt')
    return send(
      'WEBVTT\n\n00:00:00.000 --> 00:00:32.000\ntest.webp?signature=test#xywh=0,0,160,90',
      'text/vtt',
    );
  if (/^media\/test\d*\.(mp4|ts|m3u8|webp)$/.test(path)) {
    const ext = path.split('.')[1];
    if (ext !== 'ts' && p.get('signature') !== 'test') {
      res.writeHead(403).end();
      return;
    }
    let bytes = readFileSync(join(dir, path.slice(6)));
    const range = req.headers.range?.match(/^bytes=(\d+)-(\d*)$/);
    if (range) {
      const start = +range[1],
        end = range[2] ? +range[2] : bytes.length - 1;
      res.statusCode = 206;
      res.setHeader('accept-ranges', 'bytes');
      res.setHeader(
        'content-range',
        'bytes ' + start + '-' + end + '/' + bytes.length,
      );
      bytes = bytes.subarray(start, end + 1);
    }
    return send(
      bytes,
      {
        mp4: 'video/mp4',
        ts: 'video/mp2t',
        m3u8: 'application/vnd.apple.mpegurl',
        webp: 'image/webp',
      }[ext],
    );
  }
  if (!Object.hasOwn(routes, path)) {
    res.writeHead(404).end();
    return;
  }
  send(routes[path]);
}).listen(4187, '127.0.0.1');
