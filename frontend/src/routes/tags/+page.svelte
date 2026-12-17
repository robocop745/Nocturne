<script lang="ts">
  import { matchesTag } from '$lib/tagSearch';
  import TagTargets from '$lib/TagTargets.svelte';
  let selected = $state(0);
  import { tr } from '$lib/i18n.svelte';
  import { post, type Tag, ApiError } from '$lib/catalog';
  import { getSession } from '$lib/session';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  const session = getSession();
  const labels = resource<Tag[]>(() => 'labels');
  let name = $state(''),
    shared = $state(false),
    busy = $state(false),
    error = $state(''),
    filter = $state('');
  async function save(action: string, tag?: Tag) {
    if (
      action === 'delete' &&
      !confirm(tr('Tag und alle Zuordnungen löschen?') + ' ' + tag?.name)
    )
      return;
    const value =
      action === 'rename' ? prompt(tr('Neuer Name'), tag?.name) : name;
    if (action === 'rename' && !value?.trim()) return;
    busy = true;
    error = '';
    try {
      await post('labels', { id: tag?.id, action, name: value, shared });
      if (action === 'create') name = '';
      labels.retry();
    } catch (e) {
      error =
        e instanceof ApiError && e.status === 409
          ? tr('Name vergeben oder Tag in Zugriffsregeln verwendet.')
          : (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="manage">
  <a href="/library" class="accent">← {tr('Bibliothek')}</a>
  <h1 class="mt-4">{tr('Tags verwalten')}</h1>
  <p class="muted">
    {tr(
      'Private Tags siehst nur du. Öffne eine Szene oder ein Foto-Set, um Tags zuzuweisen.',
    )}
  </p>
  {#if session()?.role === 'admin'}<p class="muted">
      {tr(
        'Gemeinsame Tags steuern den Zugriff auf die gesamte Szene einschließlich aller Foto-Sets.',
      )}
    </p>{/if}
  <form
    class="panel"
    onsubmit={(e) => {
      e.preventDefault();
      save('create');
    }}
  >
    <label>
      {tr('Neuer Tag')}<input bind:value={name} maxlength="64" required />
    </label>
    {#if session()?.role === 'admin'}<label>
        <input type="checkbox" bind:checked={shared} />
        {tr('Gemeinsam')}
      </label>{/if}
    <button class="primary" disabled={busy || !name.trim()}>
      {tr('Tag erstellen')}
    </button>
  </form>
  {#if error}<p role="alert">{error}</p>{/if}
  <input
    aria-label={tr('Namen filtern')}
    placeholder={tr('Namen filtern …')}
    bind:value={filter}
  />
  <Status source={labels} />
  {#each (labels.data ?? []).filter( (t) => matchesTag(t.name, filter) ) as tag (tag.id)}
    <div class="row flex-wrap border-b border-white/10 py-4">
      <div class="min-w-0">
        <a class="accent font-semibold break-all" href="/library?tag={tag.id}">
          {tag.name}
        </a>
        <p class="muted text-sm">
          {tag.source === 'local' ? tr('Gemeinsam') : tr('Privat')}
        </p>
      </div>
      <div class="actions">
        <button
          class="soft"
          aria-expanded={tag.id === selected}
          onclick={() => (selected = tag.id === selected ? 0 : tag.id)}
        >
          {tr('Zuordnungen')}
        </button><button
          class="soft"
          disabled={busy}
          onclick={() => save('rename', tag)}
        >
          {tr('Umbenennen')}
        </button>
        <button
          class="soft"
          disabled={busy}
          onclick={() => save('delete', tag)}
        >
          {tr('Löschen')}
        </button>
      </div>
    </div>
    {#if selected === tag.id}<TagTargets {tag} />{/if}
  {/each}
</div>
