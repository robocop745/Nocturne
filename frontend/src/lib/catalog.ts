export type Entity = {
  id: number;
  name: string;
  image?: string;
  count?: number;
};
export type Profile = Entity & {
  aliases?: string[];
  metadata?: Record<string, string>;
  studios?: Entity[];
  scenes: Scene[];
  sets: PhotoSet[];
};
export type Tag = Entity & { source: 'stashdb' | 'whisparr' | 'custom' };
export type Photo = {
  id: number;
  width: number;
  height: number;
  thumbnail: string;
  original: string;
};
export type PhotoSet = {
  id: number;
  scene_id: number;
  title: string;
  count: number;
  cover: string;
};
export type Scene = {
  id: number;
  title: string;
  poster?: string;
  duration_seconds: number;
  width: number;
  height: number;
  studio?: Entity;
  performers: Entity[];
  has_pictures: boolean;
  picture_count: number;
  progress_seconds: number;
  favorite: boolean;
  rating?: number;
};
export type Detail = Scene & {
  release_date?: string;
  video_codec?: string;
  audio_codec?: string;
  tags: Tag[];
  can_tag: boolean;
  sets: (PhotoSet & { pictures: Photo[] })[];
  trickplay?: string;
};
export type Home = {
  resume: Scene[];
  recent: Scene[];
  sets: PhotoSet[];
  favorites: Scene[];
};
export type Results = {
  scenes: Scene[];
  total: number;
  facets: Record<'tags' | 'performers' | 'studios' | 'resolutions', Entity[]>;
};
export type Suggestions = {
  scenes: Scene[];
  performers: Entity[];
  tags: Entity[];
};
export type Stream = {
  encoder?: 'nvenc' | 'cpu';
  mode: 'direct' | 'remux' | 'transcode';
  url: string;
  offset_seconds: number;
};
export type User = {
  mfa?: boolean;
  enroll?: boolean;
  username: string;
  role: 'admin' | 'user';
};
export function time(seconds: number) {
  const n = Math.max(0, Math.floor(seconds) || 0);
  return [
    ...(n >= 3600 ? [Math.floor(n / 3600)] : []),
    Math.floor(n / 60) % 60,
    n % 60,
  ]
    .map((x) => String(x).padStart(2, '0'))
    .join(':');
}
export const resolution = (height: number) =>
  height >= 2160 ? '4K' : height ? height + 'p' : '';
export class ApiError extends Error {
  constructor(readonly status: number) {
    const messages: Record<number, string> = {
      400: 'Bitte prüfe die Eingaben.',
      401: 'Name, Passwort oder Sicherheitscode falsch.',
      409: 'Konflikt. Prüfe den aktuellen Stand und versuche es erneut.',
      403: 'Zugriff verweigert.',
      404: 'Diese Ressource ist nicht verfügbar.',
      429: 'Zu viele Versuche. Bitte kurz warten.',
      501: 'Die Medien-API ist auf diesem Server noch nicht eingerichtet.',
    };
    super(messages[status] ?? 'Dienst momentan nicht erreichbar.');
  }
}
export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch('/api/' + path, { cache: 'no-store', ...init });
  if (!res.ok) {
    if (path === 'health' && res.status === 503) {
      const report = await res.json().catch(() => null);
      if (
        typeof report?.postgres === 'boolean' &&
        typeof report?.meilisearch === 'boolean'
      )
        return report;
    }
    if (res.status === 401 && path !== 'auth/login' && path !== 'auth/me')
      window.dispatchEvent(new Event('sessionexpired'));
    throw new ApiError(res.status);
  }
  return res.status === 204 || res.status === 202
    ? (undefined as T)
    : res.json();
}
export function post<T = void>(path: string, data: unknown, keepalive = false) {
  return api<T>(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(data),
    keepalive,
  });
}
