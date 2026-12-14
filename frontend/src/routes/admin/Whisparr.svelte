<script lang="ts">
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
      message = 'Kopiert.';
    } catch {
      message = 'Bitte den Wert manuell kopieren.';
    }
  }
  async function run(action: string, id = 0) {
    if (
      action === 'rotate' &&
      !confirm('Bisherigen Webhook-Token sofort ungültig machen?')
    )
      return;
    if (
      action === 'delete' &&
      !confirm(
        'Instanz mit allen Szenen und dem zugehörigen Verlauf aus der Datenbank löschen?',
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
        message = 'Instanz gespeichert.';
        list.retry();
      } else if (action === 'delete') {
        await api(path + '?id=' + id, { method: 'DELETE' });
        instance = undefined;
        key = '';
        list.retry();
        message = 'Instanz gelöscht.';
      } else {
        const result = await post<Result>(
          path + '/' + action,
          action === 'test' ? data : { id },
        );
        if (result?.webhook_token) token = result.webhook_token;
        message =
          action === 'test'
            ? 'Verbindung erfolgreich.'
            : action === 'sync'
              ? 'Vollimport gestartet.'
              : 'Token erneuert.';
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
    <button class="primary" onclick={() => edit()}>Instanz anlegen</button>
  </div>
  <Status source={list} />
  {#each list.data ?? [] as item}
    <strong>{item.url}</strong>
    <div class="actions">
      <button class="soft" onclick={() => edit(item)}>Bearbeiten</button>
      <button
        class="soft"
        disabled={busy || status.data?.running}
        onclick={() => run('sync', item.id)}
      >
        Full-Sync
      </button>
      <button
        class="soft"
        disabled={busy}
        onclick={() => run('rotate', item.id)}
      >
        Token erneuern
      </button>
      <button
        class="soft text-rose-300"
        disabled={busy}
        onclick={() => run('delete', item.id)}
      >
        Löschen
      </button>
    </div>
  {/each}
  {#if status.data?.scan.finished_at && !status.data.scan.running}
    <p>
      Letzter Scan · {new Date(status.data.scan.finished_at).toLocaleString(
        'de-DE',
      )} · {status.data.scan.processed} verarbeitet · {status.data.scan.failed} Fehler
    </p>
  {/if}
  {#if status.data}<p class="muted">
      {status.data.running ? 'Import läuft' : 'Letzter Auftrag'} · {status.data
        .processed} verarbeitet · {status.data.queued} ausstehend · {status.data
        .failed} Fehler
    </p>
    {#if status.data.error}<p role="alert">{status.data.error}</p>{/if}{/if}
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
      Instanz-URL<input
        type="url"
        required
        placeholder="http://whisparr:6969"
        bind:value={instance.url}
      />
    </label>
    <label>
      API-Key<input
        type="password"
        autocomplete="new-password"
        required={!instance.id}
        placeholder={instance.id ? 'Leer lassen bei unveränderter URL' : ''}
        bind:value={key}
      />
    </label>
    <h3>Pfadzuordnungen</h3>
    {#each instance.mappings as map, i}
      <div class="pair">
        <label>
          Whisparr-Pfad<input required bind:value={map.from} />
        </label><label>
          Nocturne-Pfad<input required bind:value={map.to} />
        </label>
      </div>
      <button
        type="button"
        class="soft"
        onclick={() => instance?.mappings.splice(i, 1)}
      >
        Zuordnung entfernen
      </button>
    {/each}
    <button
      type="button"
      class="soft"
      onclick={() => instance?.mappings.push({ from: '', to: '/media' })}
    >
      Pfad hinzufügen
    </button>
    <div class="actions">
      <button
        type="button"
        class="soft"
        disabled={busy}
        onclick={() => run('test')}
      >
        Verbindung testen
      </button>
      <button disabled={busy} class="primary">Instanz speichern</button>
    </div>
  </form>
{/if}
<p role="status">{message}</p>
<section class="panel">
  <h2>Webhook</h2>
  <code>{hook}</code><button class="soft" onclick={() => copy(hook)}>
    URL kopieren
  </button>
  <p class="muted">
    Sende den Token im Header X-Webhook-Token. Er wird nur bei Erstellung oder
    Rotation angezeigt.
  </p>
  {#if token}<code class="break-all">{token}</code>
    <div class="actions">
      <button class="soft" onclick={() => copy(token)}>
        Token kopieren
      </button><button class="soft" onclick={() => (token = '')}>
        Ausblenden
      </button>
    </div>{/if}
</section>
