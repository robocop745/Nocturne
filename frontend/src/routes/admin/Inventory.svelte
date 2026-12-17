<script lang="ts">
  import { goto } from '$app/navigation';
  import { tr } from '$lib/i18n.svelte';
  import { post, ApiError } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  let filter = $state(''),
    paths = $state<string[]>([]),
    title = $state(''),
    description = $state(''),
    tags = $state(''),
    error = $state(''),
    busy = $state(false);
  const inventory = resource<{ running: boolean; paths: string[] }>(
    () => 'admin/inventory?q=' + encodeURIComponent(filter),
    250,
  );
  const image = (p: string) => /\.(jpe?g|png|webp|avif|tiff?)$/i.test(p);
  const video = $derived(paths.find((p) => !image(p)));
  $effect(() => {
    if (!inventory.data?.running) return;
    const timer = setInterval(inventory.retry, 2000);
    return () => clearInterval(timer);
  });
  async function submit(scan: boolean) {
    busy = true;
    error = '';
    try {
      if (scan) {
        await post('admin/inventory', {});
        paths = [];
        inventory.retry();
      } else {
        const data = await post<{ id: number }>('admin/curate', {
          paths,
          title,
          description,
          tags: tags
            .split(',')
            .map((t) => t.trim())
            .filter(Boolean),
        });
        await goto('/scenes/' + data.id);
      }
    } catch (e) {
      error =
        e instanceof ApiError && e.status === 422
          ? tr('Ausgewählte Medien konnten nicht gelesen werden.')
          : (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <div class="row flex-wrap">
    <h2>{tr('Offene Medien')}</h2>
    <button
      class="soft"
      disabled={busy || inventory.data?.running}
      onclick={() => submit(true)}
    >
      {inventory.data?.running ? tr('Wird geladen …') : tr('Lokaler Scan')}
    </button>
  </div>
  <p class="muted">
    {tr(
      'Wähle ein Video, Bilder oder beides. Die Bilder bilden ein Foto-Set. Originale bleiben unverändert.',
    )}
  </p>
  <input
    aria-label={tr('Pfad filtern')}
    placeholder={tr('Pfad filtern')}
    bind:value={filter}
  />
  <Status source={inventory} />
  {#if inventory.data && !inventory.data.running}
    {@const files = inventory.data.paths ?? []}
    {#if files.length}
      <div class="row flex-wrap">
        <button
          class="accent min-h-11"
          onclick={() =>
            (paths = [...new Set([...paths, ...files.filter(image)])])}
        >
          {tr('Alle angezeigten Bilder auswählen')}
        </button>
        <button class="soft" onclick={() => (paths = [])}>
          {tr('Zurücksetzen')}
        </button>
      </div>
      {#if files.length === 500}<p>
          {tr('Erste 500 Dateien. Filtere nach einem Ordner.')}
        </p>{/if}
      <div class="max-h-64 overflow-auto">
        {#each files as path (path)}
          <label
            class="flex items-center gap-3 min-h-11 border-t border-white/10"
          >
            <input
              type="checkbox"
              checked={paths.includes(path)}
              onchange={(e) =>
                (paths = e.currentTarget.checked
                  ? [...paths, path]
                  : paths.filter((p) => p !== path))}
              disabled={busy || (!!video && path !== video && !image(path))}
            />
            <code>{path}</code>
          </label>
        {/each}
      </div>
    {:else}<p>{tr('Keine offenen Dateien gefunden.')}</p>{/if}
  {/if}
  {#if paths.length}
    {#if paths.length > 500}<p role="alert">
        {tr('Maximal 500 Dateien pro Auswahl.')}
      </p>{/if}
    <form
      class="grid gap-3"
      onsubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
    >
      <details>
        <summary>
          {tr('Ausgewählt')} · {paths.length}
        </summary>{#each paths as path}<code class="block">{path}</code>{/each}
      </details>
      <label>
        {tr('Anzeigename')}<input bind:value={title} required maxlength="240" />
      </label>
      <label>
        {tr('Beschreibung')}<input bind:value={description} maxlength="2000" />
      </label>
      <label>
        {tr('Gemeinsame Tags mit Komma trennen')}<input bind:value={tags} />
      </label>
      <button
        class="primary"
        disabled={busy ||
          paths.length > 500 ||
          !title.trim() ||
          !!inventory.data?.running}
      >
        {busy ? tr('Wird verarbeitet …') : tr('In Bibliothek aufnehmen')}
      </button>
    </form>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
  <a class="accent" href="/library?manual=1">{tr('Manuell identifiziert')} →</a>
</section>

<style>
  code {
    overflow-wrap: anywhere;
    min-width: 0;
  }
  label input[type='checkbox'] {
    width: 20px;
    height: 20px;
    flex: none;
    accent-color: var(--violet);
  }
</style>
