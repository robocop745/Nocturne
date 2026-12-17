<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { page } from '$app/state';
  import Status from '$lib/Status.svelte';
  import type { Entity } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  let offset = $state(0);
  let term = $state(''),
    sort = $state('name');
  let kind = $derived(page.params.kind!);
  const list = resource<Entity[]>(() => kind);
  let items = $derived(
    (list.data ?? [])
      .filter((x) => x.name.toLowerCase().includes(term.toLowerCase()))
      .sort((a, b) =>
        sort === 'count'
          ? (b.count ?? 0) - (a.count ?? 0)
          : a.name.localeCompare(b.name, tr('de-DE')) *
            (sort === 'reverse' ? -1 : 1),
      ),
  );
  $effect(() => {
    void items;
    offset = 0;
  });
</script>

<h1 class="flex flex-wrap gap-3 items-center">
  {kind === 'performers' ? tr('Performer') : 'Studios'}{#if list.data}<span
      class="muted text-base font-medium tracking-normal"
    >
      {items.length}
    </span>{/if}
</h1>
<div class="directory-tools">
  <input
    type="search"
    bind:value={term}
    aria-label={tr('Namen filtern')}
    placeholder={tr('Namen filtern …')}
  />
  <select aria-label={tr('Sortierung')} bind:value={sort}>
    <option value="name">A – Z</option><option value="reverse">
      Z – A
    </option><option value="count">{tr('Meiste Szenen')}</option>
  </select>
</div>
<Status source={list} />
{#if list.data}
  <div class="profiles" class:studios={kind === 'studios'}>
    {#each items.slice(offset, offset + 60) as item}
      <a href="/{kind}/{item.id}" class="panel">
        <div class="portrait">
          {#if item.image}<img
              src={item.image}
              alt=""
              loading="lazy"
            />{:else}{item.name[0]}{/if}
        </div>
        <h3>{item.name}</h3>
        <span class="muted text-sm">
          {item.count ?? 0}
          {item.count === 1 ? tr('Szene') : tr('Szenen')}
        </span>
      </a>
    {:else}<p>{tr('Keine Treffer')}</p>{/each}
  </div>
  {#if items.length > 60}
    <div class="flex justify-center gap-3 items-center flex-wrap my-6">
      <button
        class="soft"
        disabled={!offset}
        onclick={() => {
          offset -= 60;
          window.scrollTo(0, 0);
        }}
      >
        {tr('Zurück')}
      </button>
      <span>
        {offset + 1}–{Math.min(offset + 60, items.length)} / {items.length}
      </span>
      <button
        class="soft"
        disabled={offset + 60 >= items.length}
        onclick={() => {
          offset += 60;
          window.scrollTo(0, 0);
        }}
      >
        {tr('Weiter')}
      </button>
    </div>
  {/if}
{/if}

<style>
  .directory-tools {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 12px;
    max-width: 660px;
    margin-bottom: 24px;
  }
  @media (max-width: 420px) {
    .directory-tools {
      grid-template-columns: minmax(0, 1fr) 100px;
      gap: 8px;
    }
  }
</style>
