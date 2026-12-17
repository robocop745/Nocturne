<script lang="ts">
  import { page } from '$app/state';
  import { tr } from '$lib/i18n.svelte';
  import { onMount } from 'svelte';
  import { api, post } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  import JobPanel from './JobPanel.svelte';
  import LibraryPath from './LibraryPath.svelte';
  import Issues from './Issues.svelte';
  import Accounts from './Accounts.svelte';
  import Whisparr from './Whisparr.svelte';
  let tab = $derived<string>(
      page.url.searchParams.get('tab') === 'whisparr' ? 'Whisparr' : 'System',
    ),
    message = $state(''),
    error = $state(''),
    busy = $state(false);
  const health = resource<Record<string, boolean>>(() => 'health');
  type System = {
    operations?: {
      cache?: { used: number; max: number; hls: number };
      database?: {
        scenes: number;
        performers: number;
        images: number;
        missing_posters: number;
        missing_portraits: number;
        connections: number;
      };
      search?: { scenes: number; performers: number };
      photos?: {
        running: boolean;
        processed: number;
        total: number;
        failed: number;
        finished?: string;
      };
      trickplay?: {
        workers: number;
        running: number;
        pending: number;
        failed: number;
        paused: boolean;
        completed: number;
        checked?: number;
        eta_seconds: number;
        playback_hold?: boolean;
        cuda?: boolean;
        cuda_requested?: boolean;
        last_method?: string;
        active?: { scene_id: number; method: string; seconds: number }[];
      };
      api_ms: Record<string, number>;
    };
    nvenc: boolean;
    maintenance: boolean;
    require_all: boolean;
    require_admins: boolean;
    streams: { mode: string; quality: string; encoder: string }[];
  };
  let system = $state<System>();
  async function refresh() {
    try {
      system = await api<System>('admin/system');
      error = '';
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(() => {
    void refresh();
    const timer = setInterval(() => {
      if (tab === 'System' && !document.hidden) void refresh();
    }, 5000);
    return () => clearInterval(timer);
  });
  function methodLabel(method: string) {
    if (!method) return tr('Wartet');
    return (method.startsWith('cuda-') ? 'CUDA' : 'CPU') + ' · ' +
      (method.endsWith('-full') ? tr('Vollständige Dekodierung') : tr('Schlüsselbilder'));
  }
  function remaining(seconds: number) {
    const m = Math.ceil(seconds / 60);
    return [
      m >= 1440 && Math.floor(m / 1440) + ' ' + tr('Tg.'),
      m >= 60 && (Math.floor(m / 60) % 24) + ' ' + tr('Std.'),
      (m % 60) + ' ' + tr('Min.'),
    ]
      .filter(Boolean)
      .join(' ');
  }
  let ops = $derived(system?.operations);
  async function start(path: string, body: Record<string, boolean> = {}) {
    if (
      path === 'cache' &&
      !confirm(tr('Alle HLS-Sitzungen beenden und deren Cache löschen?'))
    )
      return;
    busy = true;
    message = '';
    try {
      await post('admin/' + path, body);
      message =
        path === 'cache'
          ? tr('HLS-Sitzungen beendet.')
          : tr('Auftrag angenommen.');
      await refresh();
    } catch (e) {
      message = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="manage">
  <h1>Administration</h1>
  <div class="actions admin-nav">
    {#each ['System', tr('Konten'), 'Whisparr', tr('Meldungen')] as name}<button
        class="soft"
        aria-pressed={tab === name}
        onclick={() => (tab = name)}
      >
        {name}
      </button>{/each}
  </div>
  {#if tab === 'System'}
    <section class="panel">
      <div class="row flex-wrap">
        <h2>{tr('Systemstatus')}</h2>
        <button
          class="soft"
          onclick={() => {
            health.retry();
            refresh();
          }}
        >
          {tr('Aktualisieren')}
        </button>
      </div>
      <Status source={health} />
      {#each Object.entries(health.data ?? {}) as [key, ok]}
        <div class="row">
          <strong>{key}</strong><span
            class="badge"
            class:good={ok}
            class:bad={!ok}
          >
            {ok ? tr('Erreichbar') : tr('Ausgefallen')}
          </span>
        </div>
      {/each}
      {#if error}<p role="alert">{error}</p>{/if}
      {#if system}
        <div class="row">
          <strong>NVIDIA NVENC</strong><span>
            {system.nvenc ? tr('Verfügbar') : tr('Inaktiv · CPU')}
          </span>
        </div>
        <div class="row">
          <strong>{tr('2FA-Pflicht')}</strong><span>
            {system.require_all
              ? tr('Alle Konten')
              : system.require_admins
                ? tr('Administratoren')
                : 'Optional'}
          </span>
        </div>
      {/if}
    </section>
    <section class="panel">
      <h2>{tr('Aktive Streams ·')} {system?.streams.length ?? 0}</h2>
      <p class="muted text-sm">
        {tr(
          'Laufende Direct-Play-Übertragungen und HLS-Sitzungen der letzten drei Minuten. Aktualisierung alle fünf Sekunden.',
        )}
      </p>
      {#each system?.streams ?? [] as stream}
        <div class="row">
          <strong>
            {stream.mode === 'direct'
              ? 'Direct Play'
              : stream.mode === 'remux'
                ? 'HLS Remux'
                : 'HLS Transcode'}
            {stream.encoder.toUpperCase()}
          </strong>{stream.quality === 'original'
            ? 'Original'
            : stream.quality + 'p'}
        </div>
      {:else}<p>{tr('Keine aktiven Übertragungen')}</p>{/each}
    </section>
    <LibraryPath />
    <div class="pair">
      <JobPanel scan={true} />
      <JobPanel scan={false} />
    </div>
    <section class="panel">
      <h2>{tr('Wartung')}</h2>
      <div class="pair">
        {#if ops?.photos}
          {@const p = ops.photos}
          <article>
            <div class="line">
              <h3>{tr('Foto-Sets neu einlesen')}</h3>
              <span
                class="badge"
                class:good={p.running}
                class:bad={!p.running && p.failed > 0}
              >
                {p.running
                  ? tr('Läuft …')
                  : p.finished || p.total
                    ? tr('Abgeschlossen')
                    : tr('Bereit')}
              </span>
            </div>
            <strong>
              {p.processed} / {p.total}
              <span class="muted text-sm"> · {p.failed} {tr('Fehler')}</span>
            </strong>
            <progress
              aria-label={tr('Foto-Scan')}
              max={p.total || 1}
              value={p.processed}
            ></progress>
            {#if p.finished && !p.running}
              <p class="muted">
                {new Date(p.finished).toLocaleString(tr('de-DE'))}
              </p>
            {/if}
            <button
              class="soft"
              disabled={busy || p.running}
              onclick={() => start('photos')}
            >
              {tr('Foto-Scan starten')}
            </button>
          </article>
        {/if}
        {#if ops?.trickplay}
          {@const t = ops.trickplay}
          {@const done = t.checked ?? t.completed}
          {@const total = done + t.running + t.pending}
          {@const held = t.paused || t.playback_hold}
          <article>
            <div class="line">
              <h3>Trickplay</h3>
              <span
                class="badge"
                class:good={!held && t.running > 0}
                class:bad={t.failed > 0 && done === total}
              >
                {t.paused
                  ? tr('Manuell pausiert')
                  : t.playback_hold
                    ? tr('Automatische Pause während der Wiedergabe')
                    : t.running
                      ? tr('Läuft …')
                      : t.pending
                        ? tr('Wartet')
                        : total
                          ? tr('Abgeschlossen')
                          : tr('Bereit')}
              </span>
            </div>
            <div class="line">
              <strong>{done} / {total}</strong><span class="muted text-sm">
                {tr('Seit Backend-Start')}
              </span>
            </div>
            <progress
              aria-label={tr('Trickplay-Fortschritt')}
              max={total || 1}
              value={done}
            ></progress>
            <p class="muted text-sm">
              {t.running} / {t.workers}
              {tr('Worker aktiv')} · {t.pending}
              {tr('ausstehend ·')}
              {t.failed}
              {tr('Fehler')}
            </p>
            {#if !held && t.eta_seconds > 0}
              <p class="accent">
                {tr('Geschätzte Restzeit')} ≈ {remaining(t.eta_seconds)}
              </p>
            {/if}
            <p class="muted text-sm">
              {t.cuda
                ? 'NVIDIA CUDA'
                : t.cuda_requested
                  ? tr('CUDA nicht verfügbar') + ' · CPU'
                  : 'CPU'}
              {#each t.active ?? [] as task (task.scene_id)}
                <br />{tr('Szene')} #{task.scene_id} · {Math.floor(task.seconds / 60)}:{String(task.seconds % 60).padStart(2, '0')} · {methodLabel(task.method)}
              {/each}
              {#if t.last_method}
                <br />{tr('Letzte Vorschau')} · {methodLabel(t.last_method)}
              {/if}
            </p>
            <button
              class="soft"
              disabled={busy}
              onclick={() => start('queue', { paused: !t.paused })}
            >
              {t.paused
                ? tr('Trickplay fortsetzen')
                : tr('Trickplay pausieren')}
            </button>
          </article>
        {/if}
      </div>
      {#if ops}
        <details>
          <summary class="cursor-pointer font-semibold py-3">
            {tr('Speicher und Diagnose')}
          </summary>
          <div class="pair">
            {#if ops.cache}
              {@const c = ops.cache}
              <article>
                <h3>{tr('Cache-Belegung')}</h3>
                <strong>
                  {Math.round(c.used / 1048576)} / {c.max / 1048576} MiB
                </strong>
                <progress
                  aria-label={tr('Cache-Belegung')}
                  value={c.used}
                  max={c.max || 1}
                ></progress>
                <p class="muted">HLS · {Math.round(c.hls / 1048576)} MiB</p>
              </article>
            {/if}
            <article>
              {#if ops.database}
                {@const db = ops.database}
                <h3>PostgreSQL</h3>
                <p>
                  {db.scenes}
                  {tr('Szenen')} · {db.performers}
                  {tr('Performer')} · {db.images}
                  {tr('Fotos')}
                </p>
                <p class="muted">
                  {db.connections}
                  {tr('Verbindungen aktiv')}<br />{tr('Fehlende Verweise')} · {db.missing_posters}
                  Poster · {db.missing_portraits} Portraits
                </p>
              {/if}
              <h3>Meilisearch</h3>
              <p>
                {ops.search?.scenes ?? '–'}
                {tr('Szenen')} · {ops.search?.performers ?? '–'}
                {tr('Performer')}
              </p>
            </article>
          </div>
          <h3 class="mt-5">{tr('Letzte API-Laufzeiten')}</h3>
          <div class="timings">
            {#each Object.entries(ops.api_ms).sort((a, b) => b[1] - a[1]) as [route, ms]}
              <p class="line text-sm break-all">
                <span>{route} ·</span> <strong>{ms} ms</strong>
              </p>
            {/each}
          </div>
        </details>
      {/if}
      <div class="actions">
        <button
          class="soft"
          disabled={busy || system?.maintenance}
          onclick={() => start('previews')}
        >
          {system?.maintenance
            ? tr('Prüfung läuft …')
            : tr('Fehlende Thumbnails und Trickplay erzeugen')}
        </button>
        <button
          class="soft text-rose-300"
          disabled={busy}
          onclick={() => start('cache')}
        >
          {tr('Transcode-Cache leeren')}
        </button>
      </div>
      <p role="status">{message}</p>
    </section>
  {:else if tab === tr('Konten')}<Accounts />
  {:else if tab === tr('Meldungen')}<Issues />{:else}<Whisparr />{/if}
</div>

<style>
  article {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.75rem;
    padding: clamp(1rem, 2vw, 1.5rem);
    background: #ffffff05;
    border: 1px solid #ffffff0f;
    border-radius: 1rem;
    font-variant-numeric: tabular-nums;
    min-width: 0;
  }
  .line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.4rem;
    width: 100%;
  }
  article button {
    margin-top: auto;
  }
  article strong {
    font-size: 1.2rem;
  }
  progress {
    width: 100%;
    height: 0.55rem;
    accent-color: var(--violet);
  }
  .timings {
    max-height: 18rem;
    overflow: auto;
    font-variant-numeric: tabular-nums;
  }
  .timings p {
    border-bottom: 1px solid #ffffff12;
    padding: 0.55rem 0.3rem;
  }
</style>
