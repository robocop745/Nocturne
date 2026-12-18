<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { onMount } from 'svelte';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  import Inventory from './Inventory.svelte';
  import JobPanel from './JobPanel.svelte';
  type Issue = {
    instance_id: number;
    movie_id: number;
    delivery_id?: number;
    attempts?: number;
    file_id?: number;
    seen_at: string;
    event: string;
    path: string;
    reason: string;
  };
  import { post } from '$lib/catalog';
  let retryMessage = $state('');
  async function retry(issue: Issue, dismiss = false) {
    if (
      dismiss &&
      !confirm(
        tr('Fehlgeschlagenen Webhook verwerfen? Die Szene bleibt unverändert.'),
      )
    )
      return;
    try {
      await post('admin/retry', {
        instance_id: issue.instance_id,
        movie_id: issue.movie_id,
        delivery_id: issue.delivery_id || undefined,
        dismiss: dismiss || undefined,
      });
      retryMessage = dismiss
        ? tr('Webhook verworfen.')
        : tr('Auftrag angenommen.');
      report.retry();
    } catch (e) {
      retryMessage = (e as Error).message;
    }
  }
  const report = resource<{ issues: Issue[] }>(() => 'admin/issues');
  const reasons: Record<string, string> = {
    cache_full: tr('Cache-Limit erreicht. Speicherplatz und Reserve prüfen.'),
    ambiguous: tr('Mehrere Videos im Ordner. Fotos bitte manuell zuordnen.'),
    retained: tr(
      'Foto-Set nicht eindeutig gefunden. Tags bleiben für die Szene wirksam.',
    ),
    timeout: tr('Zeitlimit erreicht'),
    unassigned: tr('Keine Zuordnung im Katalog'),
    read: tr('Datei oder Ordner nicht lesbar'),
    missing: tr('Pfad fehlt'),
    mapping: tr('Ungültige Pfadzuordnung'),
    ffprobe: tr('FFprobe konnte die Datei nicht analysieren'),
    thumbnail: tr('Vorschaubild fehlgeschlagen'),
    metadata: tr('Ungültige Metadaten oder Datenbankfehler'),
    file_pending: tr('Whisparr hat den Dateistatus noch nicht bestätigt.'),
    upstream: tr('Whisparr-Anfrage fehlgeschlagen'),
    queue: tr('Webhook-Warteschlange voll'),
    payload: tr('Ungültiges Webhook-Ereignis'),
  };
  onMount(() => {
    const timer = setInterval(() => {
      if (!document.hidden && !report.loading) report.retry();
    }, 5000);
    return () => clearInterval(timer);
  });
</script>

<Inventory />
<JobPanel scan={true} />
<section class="panel">
  <div class="row">
    <h2>{tr('Medien & Fehler')}</h2>
    <button class="soft" onclick={report.retry}>{tr('Aktualisieren')}</button>
  </div>
  <p class="muted text-sm">
    {tr(
      'Die letzten 500 offenen Meldungen. Nach einer Korrektur die Bibliothek erneut scannen.',
    )}
  </p>
  {#if !report.data}<Status source={report} />{/if}
  <p role="status">{retryMessage}</p>
  {#each report.data?.issues ?? [] as issue}
    <article class="border-t border-white/10 pt-4">
      <div class="row flex-wrap gap-2">
        <strong class="text-rose-200">
          {reasons[issue.reason] ?? 'Whisparr HTTP ' + issue.reason.slice(5)}
        </strong><time class="muted text-sm">
          {new Date(issue.seen_at).toLocaleString(tr('de-DE'))}
        </time>
      </div>
      <p class="muted">
        {issue.event === 'Inventory'
          ? tr('Dateiabgleich')
          : issue.event}{#if issue.instance_id}
          {tr('· Instanz')} {issue.instance_id}{/if}{#if issue.movie_id}
          {tr('· Film')} {issue.movie_id}{/if}
      </p>
      {#if issue.delivery_id}
        <p class="muted text-sm">
          Webhook #{issue.delivery_id} · {issue.attempts}
          {tr('Versuche')}{#if issue.file_id}
            · {tr('Datei-ID')} {issue.file_id}{/if}
        </p>
      {/if}
      {#if issue.path}<code>{issue.path}</code>{/if}
      {#if issue.movie_id && issue.instance_id}
        <button class="soft" onclick={() => retry(issue)}>
          {tr('Erneut versuchen')}
        </button>
        {#if issue.delivery_id}
          <button class="soft" onclick={() => retry(issue, true)}>
            {tr('Webhook verwerfen')}
          </button>
        {/if}
      {/if}
    </article>
  {:else}{#if report.data}<p>{tr('Keine offenen Meldungen')}</p>{/if}{/each}
</section>
