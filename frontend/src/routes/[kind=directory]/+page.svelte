<script lang="ts">
  import { page } from '$app/state';
  import Status from '$lib/Status.svelte';
  import type { Entity } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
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
          : a.name.localeCompare(b.name, 'de') * (sort === 'reverse' ? -1 : 1),
      ),
  );
</script>

<h1>{kind === 'performers' ? 'Performer' : 'Studios'}</h1>
<div class="flex gap-3 mb-6">
  <input
    type="search"
    bind:value={term}
    aria-label="Namen filtern"
    placeholder="Namen filtern …"
  />
  <select aria-label="Sortierung" bind:value={sort}>
    <option value="name">A – Z</option><option value="reverse">
      Z – A
    </option><option value="count">Meiste Szenen</option>
  </select>
</div>
<Status source={list} />
{#if list.data}
  <div class="profiles">
    {#each items as item}
      <a href="/{kind}/{item.id}" class="panel">
        <div class="portrait">
          {#if item.image}<img
              src={item.image}
              alt=""
              loading="lazy"
            />{:else}{item.name[0]}{/if}
        </div>
        <h3>{item.name}</h3>
        <span class="muted text-sm">{item.count ?? 0} Szenen</span>
      </a>
    {:else}<p>Keine Treffer</p>{/each}
  </div>
{/if}
