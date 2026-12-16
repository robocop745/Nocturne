<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { ApiError, post } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';

  const library = resource<{ path: string }>(() => 'admin/library');
  let path = $derived(library.data?.path ?? '');
  let busy = $state(false);
  let error = $state('');
  let saved = $state(false);

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    busy = true;
    saved = false;
    error = '';
    try {
      await post('admin/library', { path });
      saved = true;
      library.retry();
    } catch (e) {
      if (e instanceof ApiError && e.status === 422)
        error = tr(
          'Wähle einen lesbaren Ordner unter /media ohne symbolische Links im Ordnerpfad.',
        );
      else if (e instanceof ApiError && e.status === 409)
        error = tr('Ein Scan oder Sync läuft noch. Warte bis zum Abschluss.');
      else error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <h2><label for="library-path">{tr('Bibliothekspfad')}</label></h2>
  <p class="muted">
    {tr(
      'Ordner im Backend-Container für lokale Scans und Whisparr-Importe nach der Pfadzuordnung. Bereits importierte Medien bleiben sichtbar.',
    )}
  </p>
  <Status source={library} />
  {#if library.data}
    <form class="actions" onsubmit={save}>
      <input
        id="library-path"
        class="min-w-0 flex-1 basis-64"
        required
        placeholder="/media"
        spellcheck="false"
        autocapitalize="off"
        disabled={busy || library.loading}
        bind:value={path}
        oninput={() => {
          saved = false;
          error = '';
        }}
      />
      <button
        class="accent min-h-11"
        disabled={busy ||
          library.loading ||
          !path ||
          path === library.data.path}
      >
        {tr('Pfad speichern')}
      </button>
    </form>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if saved}<p role="status">
      {tr('Pfad gespeichert. Starte jetzt einen neuen Scan.')}
    </p>{/if}
</section>
