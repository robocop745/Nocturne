<script lang="ts">
  import { matchesTag } from '$lib/tagSearch';
  import { tr } from './i18n.svelte';
  import { post, type Tag } from './catalog';
  import { resource } from './resource.svelte';
  import { getSession } from './session';
  import Status from './Status.svelte';
  let {
    scene,
    set = 0,
    tags,
    change,
  }: {
    scene: number;
    set?: number;
    tags: Tag[];
    change: (next: Tag[]) => void;
  } = $props();
  const session = getSession();
  let filter = $state(''),
    open = $state(false),
    busy = $state(false),
    error = $state(''),
    name = $state(''),
    shared = $state(false);
  const labels = resource<Tag[]>(() => (open ? 'labels' : ''));
  async function toggle(tag?: Tag) {
    busy = true;
    error = '';
    try {
      const creating = !tag;
      if (!tag) {
        const created = await post<{ id: number }>('labels', {
          action: 'create',
          name,
          shared,
        });
        tag = {
          id: created.id,
          name: name.trim(),
          source: shared ? 'local' : 'custom',
        };
        labels.retry();
      }
      const id = tag.id;
      const remove = tags.some((t) => t.id === id);
      if (!remove || !creating) {
        await post('labels', {
          action: remove ? 'remove' : 'assign',
          id,
          scene,
          set,
        });
        if (tag.source === 'local') {
          location.reload();
          return;
        }
        change(remove ? tags.filter((t) => t.id !== id) : [...tags, tag]);
      }
      name = '';
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<details bind:open class="my-3">
  <summary class="accent cursor-pointer py-3">
    {set ? tr('Tags für dieses Foto-Set') : tr('Tags zuweisen oder entfernen')}
  </summary>
  {#if open}
    <div class="panel grid gap-3">
      <p class="muted text-sm">
        {tr(
          'Gemeinsame Tags steuern den Zugriff auf die gesamte Szene einschließlich aller Foto-Sets.',
        )}
      </p>
      <Status source={labels} />
      {#if (labels.data?.length ?? 0) > 0}
        <input
          type="search"
          aria-label={tr('Namen filtern')}
          placeholder={tr('Namen filtern …')}
          bind:value={filter}
        />
      {/if}
      <div class="flex flex-wrap gap-2">
        {#each (labels.data ?? []).filter( (t) => matchesTag(t.name, filter) ) as tag}
          {@const assigned = tags.some((t) => t.id === tag.id)}
          <button
            class="soft min-h-11 break-all"
            disabled={busy}
            aria-pressed={assigned}
            onclick={() => toggle(tag)}
          >
            {assigned ? '−' : '+'}
            {tag.name} · {tag.source === 'local'
              ? tr('Gemeinsam')
              : tr('Privat')}
          </button>
        {/each}
      </div>
      <form
        class="flex flex-wrap items-center gap-2"
        onsubmit={(e) => {
          e.preventDefault();
          toggle();
        }}
      >
        <input
          class="flex-1 basis-44"
          aria-label={tr('Neuer Tag')}
          placeholder={tr('Neuer Tag')}
          maxlength="64"
          required
          bind:value={name}
        />
        {#if session()?.role === 'admin'}<label>
            <input type="checkbox" bind:checked={shared} />
            {tr('Gemeinsam')}
          </label>{/if}
        <button class="primary" disabled={busy || !name.trim()}>
          {tr('Zuweisen')}
        </button>
      </form>
      <a class="accent" href="/tags">{tr('Tags verwalten')} →</a>
      {#if error}<p role="alert">{error}</p>{/if}
    </div>
  {/if}
</details>

<style>
  button[aria-pressed='true'] {
    background: var(--wash);
    color: var(--violet);
  }
  input[type='checkbox'] {
    width: 20px;
    height: 20px;
    vertical-align: middle;
  }
</style>
