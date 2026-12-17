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
        eta_seconds: number;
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
  <div class="actions">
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
      {#if ops?.photos}
        {@const p = ops.photos}
        <h3>{tr('Foto-Sets neu einlesen')}</h3>
        <p class="muted">
          {p.running
            ? tr('Läuft …')
            : p.finished
              ? new Date(p.finished).toLocaleString(tr('de-DE'))
              : '–'} · {p.processed} / {p.total} · {p.failed}
          {tr('Fehler')}
        </p>
        {#if p.total}<progress class="w-full" max={p.total} value={p.processed}
          ></progress>{/if}
        <button
          class="soft"
          disabled={busy || p.running}
          onclick={() => start('photos')}
        >
          {tr('Foto-Scan starten')}
        </button>
      {/if}
      {#if ops?.trickplay}
        {@const t = ops.trickplay}
        <h3>Trickplay · {t.running} / {t.workers} {tr('Worker aktiv')}</h3>
        <p class="muted">
          {t.completed}
          {tr('seit Start geprüft')} · {t.pending}
          {tr('ausstehend ·')}
          {t.failed}
          {tr('Fehler')}
        </p>
        {#if t.eta_seconds > 0}<p>
            {tr('Geschätzte Restzeit')} ≈ {Math.ceil(t.eta_seconds / 60)} min
          </p>{/if}
        <button
          class="soft"
          disabled={busy}
          onclick={() => start('queue', { paused: !t.paused })}
        >
          {t.paused ? tr('Trickplay fortsetzen') : tr('Trickplay pausieren')}
        </button>
      {/if}
      {#if ops}
        <details>
          <summary class="cursor-pointer">
            {tr('Speicher und Diagnose')}
          </summary>
          {#if ops.cache}<p>
              Cache · {Math.round(ops.cache.used / 1048576)} / {ops.cache.max /
                1048576} MiB · HLS {Math.round(ops.cache.hls / 1048576)} MiB
            </p>{/if}
          {#if ops.database}
            {@const db = ops.database}
            <p>
              PostgreSQL · {db.scenes}
              {tr('Szenen')} · {db.performers}
              {tr('Performer')} · {db.images}
              {tr('Fotos')} · {db.connections}
              {tr('Verbindungen aktiv')}
            </p>
            <p>
              {tr('Fehlende Verweise')} · {db.missing_posters} Poster · {db.missing_portraits}
              Portraits
            </p>
          {/if}
          <p>
            Meilisearch · {ops.search?.scenes ?? '–'}
            {tr('Szenen')} · {ops.search?.performers ?? '–'}
            {tr('Performer')}
          </p>
          <h3>{tr('Letzte API-Laufzeiten')}</h3>
          {#each Object.entries(ops.api_ms) as [route, ms]}<p
              class="text-sm break-all"
            >
              {route} · {ms} ms
            </p>{/each}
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
