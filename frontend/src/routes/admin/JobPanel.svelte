<script lang="ts">
  import { tr, jobError } from '$lib/i18n.svelte';
  import { onMount } from 'svelte';
  import { api, post, ApiError } from '$lib/catalog';
  let { scan }: { scan: boolean } = $props();
  type Run = {
    running: boolean;
    started_at?: string;
    finished_at?: string;
    processed: number;
    failed?: number;
    error?: string;
    completed?: number;
    instances?: number;
    stage?: string;
  };
  type Worker = { running: boolean; scan: Run };
  const stages: Record<string, string> = {
    waiting: tr('Wartet auf den Index'),
    scenes: tr('Szenen'),
    performers: tr('Performer'),
    swap: tr('Indizes austauschen'),
    done: tr('Indizes aktiviert'),
  };
  let run = $state<Run>(),
    occupied = $state(false),
    sending = $state(false),
    error = $state(''),
    notice = $state('');
  let controller: AbortController | undefined;
  async function refresh() {
    controller?.abort();
    const { signal } = (controller = new AbortController());
    try {
      if (scan) {
        const worker = await api<Worker>('admin/whisparr/status', { signal });
        if (signal.aborted) return;
        run = worker.scan;
        occupied = worker.running;
      } else {
        const value = await api<Run>('admin/search/status', { signal });
        if (signal.aborted) return;
        run = value;
      }
      error = '';
    } catch (e) {
      if (!signal.aborted)
        error =
          scan && e instanceof ApiError && e.status === 503
            ? tr('Whisparr nicht verfügbar. ENCRYPTION_KEY prüfen.')
            : (e as Error).message;
    }
  }
  async function start() {
    sending = true;
    notice = '';
    try {
      await post(scan ? 'admin/whisparr/scan' : 'admin/search/reindex', {});
    } catch (e) {
      notice =
        e instanceof ApiError && e.status === 422
          ? tr('Lege zuerst unter Whisparr eine Instanz an.')
          : (e as Error).message;
    } finally {
      await refresh();
      sending = false;
    }
  }
  onMount(() => {
    void refresh();
    const timer = setInterval(() => {
      if (!document.hidden && !sending) void refresh();
    }, 3000);
    return () => {
      clearInterval(timer);
      controller?.abort();
    };
  });
</script>

<section
  class="panel"
  aria-label={scan ? tr('Bibliotheks-Scan') : 'Meilisearch'}
>
  <h2>{scan ? tr('Bibliotheks-Scan') : 'Meilisearch'}</h2>
  <p class="muted text-sm">
    {scan
      ? tr(
          'Alle Whisparr-Instanzen, Videodateien und begleitenden Fotoordner prüfen.',
        )
      : tr('Szenen und Performer aus PostgreSQL neu indizieren.')}
  </p>
  {#if error}<p role="alert">{error}</p>
  {:else if run}
    <div aria-live="polite">
      <strong
        class="badge"
        class:good={!!run.finished_at && !run.error}
        class:accent={run.running}
        class:text-rose-300={!!run.error}
      >
        {run.running
          ? tr('Läuft …')
          : run.error
            ? tr('Mit Fehlern beendet')
            : run.finished_at
              ? tr('Abgeschlossen')
              : tr('Noch kein Lauf')}
      </strong>
      {#if run.running}<progress
          aria-label={scan ? tr('Bibliotheks-Scan') : 'Meilisearch'}
          max={run.instances || 1}
          value={scan && run.completed ? run.completed : undefined}
        ></progress>{/if}
      {#if run.started_at}
        <p class="muted text-sm">
          {run.finished_at ? tr('Beendet') : tr('Gestartet')} · {new Date(
            run.finished_at ?? run.started_at,
          ).toLocaleString(tr('de-DE'))}
        </p>
        {#if scan}
          <p>{run.processed} {tr('Szenen ·')} {run.failed} {tr('Fehler')}</p>
          <p>
            {run.completed}
            {tr('von')}
            {run.instances}
            {tr('Instanzen geprüft')}
          </p>
        {:else}
          <p>{run.processed} {tr('Dokumente ·')} {stages[run.stage ?? '']}</p>
        {/if}
        {#if run.error}<p role="alert">{jobError(run.error)}</p>{/if}
      {/if}
      {#if occupied && !run.running}<p>
          {tr('Webhook wird verarbeitet.')}
        </p>{/if}
    </div>
  {/if}
  {#if notice}<p role="alert">{notice}</p>{/if}
  <button
    class="soft self-end"
    disabled={sending || !run || run.running || occupied || !!error}
    onclick={start}
  >
    {scan ? tr('Bibliothek scannen') : tr('Meilisearch neu indizieren')}
  </button>
</section>
