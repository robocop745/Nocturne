<script lang="ts">
  import { tr, jobError } from '$lib/i18n.svelte';
  import { onMount } from 'svelte';
  import { api, post } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  type Instance = {
    id: number;
    url: string;
    mappings: { from: string; to: string }[];
  };
  type Result = { webhook_token?: string };
  const path = 'admin/whisparr';
  const list = resource<Instance[]>(() => path);
  let instance = $state<Instance>(),
    key = $state(''),
    token = $state(''),
    message = $state(''),
    busy = $state(false),
    hook = $state('');
  const status = resource<{
    running: boolean;
    queued: number;
    scan: {
      finished_at?: string;
      processed: number;
      failed: number;
      running: boolean;
    };
    processed: number;
    failed: number;
    error?: string;
  }>(() => path + '/status');
  onMount(() => {
    hook = location.origin + '/api/webhooks/whisparr';
    const timer = setInterval(status.retry, 5000);
    return () => clearInterval(timer);
  });
  function edit(item?: Instance) {
    instance = item
      ? structuredClone($state.snapshot(item))
      : { id: 0, url: '', mappings: [{ from: '/data/media', to: '/media' }] };
    key = '';
    message = '';
  }
  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      message = tr('Kopiert.');
    } catch {
      message = tr('Bitte den Wert manuell kopieren.');
    }
  }
  async function run(action: string, id = 0) {
    if (
      action === 'rotate' &&
      !confirm(tr('Bisherigen Webhook-Token sofort ungültig machen?'))
    )
      return;
    if (
      action === 'delete' &&
      !confirm(
        tr(
          'Instanz mit allen Szenen und dem zugehörigen Verlauf aus der Datenbank löschen?',
        ),
      )
    )
      return;
    busy = true;
    message = '';
    try {
      const data = { ...instance, api_key: key };
      if (action === 'save') {
        const result = await api<Result>(path, {
          method: instance?.id ? 'PUT' : 'POST',
          headers: { 'content-type': 'application/json' },
          body: JSON.stringify(data),
        });
        if (result.webhook_token) token = result.webhook_token;
        key = '';
        instance = undefined;
        message = tr('Instanz gespeichert.');
        list.retry();
      } else if (action === 'delete') {
        await api(path + '?id=' + id, { method: 'DELETE' });
        instance = undefined;
        key = '';
        list.retry();
        message = tr('Instanz gelöscht.');
      } else {
        const result = await post<Result>(
          path + '/' + action,
          action === 'test' ? data : { id },
        );
        if (result?.webhook_token) token = result.webhook_token;
        message =
          action === 'test'
            ? tr('Verbindung erfolgreich.')
            : action === 'sync'
              ? tr('Vollimport gestartet.')
              : tr('Token erneuert.');
        status.retry();
      }
    } catch (e) {
      message = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <div class="row flex-wrap">
    <h2>Whisparr v3</h2>
    <button class="primary" onclick={() => edit()}>
      {tr('Instanz anlegen')}
    </button>
  </div>
  <Status source={list} />
  {#each list.data ?? [] as item}
    <strong>{item.url}</strong>
    <div class="actions">
      <button class="soft" onclick={() => edit(item)}>
        {tr('Bearbeiten')}
      </button>
      <button
        class="soft"
        disabled={busy || status.data?.running}
        onclick={() => run('sync', item.id)}
      >
        {tr('Full-Sync')}
      </button>
      <button
        class="soft"
        disabled={busy}
        onclick={() => run('rotate', item.id)}
      >
        {tr('Token erneuern')}
      </button>
      <button
        class="soft text-rose-300"
        disabled={busy}
        onclick={() => run('delete', item.id)}
      >
        {tr('Löschen')}
      </button>
    </div>
  {/each}
  {#if status.data?.scan.finished_at && !status.data.scan.running}
    <p>
      {tr('Letzter Scan ·')}
      {new Date(status.data.scan.finished_at).toLocaleString(tr('de-DE'))} · {status
        .data.scan.processed}
      {tr('verarbeitet ·')}
      {status.data.scan.failed}
      {tr('Fehler')}
    </p>
  {/if}
  {#if status.data}<p class="muted">
      {status.data.running ? tr('Import läuft') : tr('Letzter Auftrag')} · {status
        .data.processed}
      {tr('verarbeitet ·')}
      {status.data.queued}
      {tr('ausstehend ·')}
      {status.data.failed}
      {tr('Fehler')}
    </p>
    {#if status.data.error}<p role="alert">
        {jobError(status.data.error)}
      </p>{/if}{/if}
</section>
{#if instance}
  <form
    class="panel"
    onsubmit={(e) => {
      e.preventDefault();
      run('save');
    }}
  >
    <label>
      {tr('Instanz-URL')}<input
        type="url"
        required
        placeholder="http://whisparr:6969"
        bind:value={instance.url}
      />
    </label>
    <label>
      {tr('API-Key')}<input
        type="password"
        autocomplete="new-password"
        required={!instance.id}
        placeholder={instance.id ? tr('Leer lassen bei unveränderter URL') : ''}
        bind:value={key}
      />
    </label>
    <h3>{tr('Pfadzuordnungen')}</h3>
    <p class="muted">
      {tr('Die Zuordnung übersetzt Pfade. Den Bibliothekspfad legst du unter System fest.')}
    </p>
    {#each instance.mappings as map, i}
      <div class="pair">
        <label>
          {tr('Whisparr-Pfad')}<input required bind:value={map.from} />
        </label><label>
          {tr('Nocturne-Pfad')}<input required bind:value={map.to} />
        </label>
      </div>
      <button
        type="button"
        class="soft"
        onclick={() => instance?.mappings.splice(i, 1)}
      >
        {tr('Zuordnung entfernen')}
      </button>
    {/each}
    <button
      type="button"
      class="soft"
      onclick={() => instance?.mappings.push({ from: '', to: '/media' })}
    >
      {tr('Pfad hinzufügen')}
    </button>
    <div class="actions">
      <button
        type="button"
        class="soft"
        disabled={busy}
        onclick={() => run('test')}
      >
        {tr('Verbindung testen')}
      </button>
      <button disabled={busy} class="primary">{tr('Instanz speichern')}</button>
    </div>
  </form>
{/if}
<p role="status">{message}</p>
<section class="panel">
  <h2>Webhook</h2>
  <code>{hook}</code><button class="soft" onclick={() => copy(hook)}>
    {tr('URL kopieren')}
  </button>
  <p class="muted">
    {tr(
      'Sende den Token im Header X-Webhook-Token. Er wird nur bei Erstellung oder Rotation angezeigt.',
    )}
  </p>
  {#if token}<code class="break-all">{token}</code>
    <div class="actions">
      <button class="soft" onclick={() => copy(token)}>
        {tr('Token kopieren')}
      </button><button class="soft" onclick={() => (token = '')}>
        {tr('Ausblenden')}
      </button>
    </div>{/if}
</section>
