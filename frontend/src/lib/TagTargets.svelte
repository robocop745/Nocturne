<script lang="ts">
  import { tr } from './i18n.svelte';
  import { post, type Detail, type Results, type Tag } from './catalog';
  import { resource } from './resource.svelte';
  import Status from './Status.svelte';
  let { tag }: { tag: Tag } = $props();
  let query = $state(''),
    scene = $state(0),
    busy = $state(false),
    error = $state('');
  const matches = resource<Results>(
    () =>
      query.trim() && !scene
        ? 'search?q=' + encodeURIComponent(query.trim())
        : '',
    250,
  );
  const detail = resource<Detail>(() => (scene ? 'scenes/' + scene : ''));
  async function toggle(remove: boolean, set: number) {
    error = '';
    busy = true;
    try {
      await post('labels', {
        action: remove ? 'remove' : 'assign',
        id: tag.id,
        scene,
        set,
      });
      detail.retry();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

{#snippet target(name: string, tags: Tag[], set = 0)}
  {@const active = tags.some((t) => t.id === tag.id)}
  <button
    class="soft min-h-11 break-all"
    aria-pressed={active}
    disabled={busy || detail.loading}
    onclick={() => toggle(active, set)}
  >
    {active ? '−' : '+'}
    {name} · {active ? tr('Entfernen') : tr('Zuweisen')}
  </button>
{/snippet}
<div class="panel">
  <label>
    {tr('Szene oder Foto-Set suchen')}
    <input
      type="search"
      bind:value={query}
      oninput={() => {
        scene = 0;
        error = '';
      }}
      disabled={busy}
    />
  </label>
  {#if scene}
    <Status source={detail} />
    {#if detail.data && !detail.loading}
      {@render target(detail.data.title, detail.data.tags)}
      {#each detail.data.sets as set}
        {@render target(
          tr('Foto-Sets') + ' · ' + set.title + ' #' + set.id,
          set.tags ?? [],
          set.id,
        )}
      {/each}
    {/if}
    <button class="accent" disabled={busy} onclick={() => (scene = 0)}>
      {tr('Zurück')}
    </button>
  {:else if query.trim()}
    <Status source={matches} />
    {#if matches.data && !matches.loading}
      {#each matches.data.scenes as item}
        <button class="soft break-all" onclick={() => (scene = item.id)}>
          {item.title} · #{item.id}
        </button>
      {:else}<p>{tr('Keine Treffer')}</p>{/each}
    {/if}
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
</div>
