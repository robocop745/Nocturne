<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { page } from '$app/state';
  import Pager from '$lib/Pager.svelte';
  import Status from '$lib/Status.svelte';
  import Density from '$lib/Density.svelte';
  import Card from '$lib/Card.svelte';
  import type { Profile } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  let compact = $state(false);
  const profile = resource<Profile>(
    () => page.params.kind + '/' + page.params.id + page.url.search,
  );
</script>

<Status source={profile} />
{#if profile.data && !profile.loading}
  {@const p = profile.data}
  <div class="profile-header">
    <div class="portrait" class:logo={page.params.kind === 'studios'}>
      {#if p.image}<img src={p.image} alt="" />{:else}{p.name[0]}{/if}
    </div>
    <div>
      <h1>{p.name}</h1>
      {#if p.aliases?.length}<p class="muted">{p.aliases.join(' · ')}</p>{/if}
      {#each Object.entries(p.metadata ?? {}) as [name, value]}<p>
          <span class="muted">
            {name === 'Geschlecht' ? tr('Geschlecht') : name}
          </span>
          · {value}
        </p>{/each}
    </div>
  </div>
  {#if p.studios?.length}<h2>{tr('Sub-Studios')}</h2>
    <div class="pills mb-8">
      {#each p.studios as studio}<a href="/studios/{studio.id}">
          {studio.name}
        </a>{/each}
    </div>{/if}
  <div class="row mb-4">
    <h2>{tr('Szenen (')}{p.count ?? p.scenes.length})</h2>
    <Density bind:compact />
  </div>
  <div class="cards" class:compact>
    {#each p.scenes as item}<Card {item} />{/each}
  </div>
  <Pager total={p.count ?? p.scenes.length} label={tr('Szenen')} />
  <h2 class="mt-10 mb-4">{tr('Foto-Sets (')}{p.set_count ?? p.sets.length})</h2>
  <div class="cards" class:compact>
    {#each p.sets as item}<Card {item} />{/each}
  </div>
  <Pager
    total={p.set_count ?? p.sets.length}
    field="set_page"
    label={tr('Foto-Sets')}
  />
{/if}

<style>
  .profile-header {
    display: grid;
    grid-template-columns: clamp(72px, 16vw, 144px) minmax(0, 1fr);
    gap: clamp(14px, 2vw, 28px);
    align-items: center;
    margin-bottom: 28px;
    overflow-wrap: anywhere;
  }
  .profile-header h1 {
    margin-bottom: 8px;
  }
  .logo {
    aspect-ratio: 1.55;
    border-radius: 12px;
    background: #ffffff0b;
  }
  .logo img {
    object-fit: contain;
  }
</style>
