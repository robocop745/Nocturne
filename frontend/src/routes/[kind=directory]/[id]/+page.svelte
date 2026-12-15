<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { page } from '$app/state';
  import Status from '$lib/Status.svelte';
  import Card from '$lib/Card.svelte';
  import type { Profile } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  const profile = resource<Profile>(
    () => page.params.kind + '/' + page.params.id,
  );
</script>

<Status source={profile} />
{#if profile.data && !profile.loading}
  {@const p = profile.data}
  <div class="flex flex-wrap gap-6 items-center mb-9">
    <div class="portrait">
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
  <h2 class="mb-4">{tr('Szenen (')}{p.scenes.length})</h2>
  <div class="cards">
    {#each p.scenes as item}<Card {item} />{/each}
  </div>
  <h2 class="mt-10 mb-4">{tr('Foto-Sets (')}{p.sets.length})</h2>
  <div class="cards">
    {#each p.sets as item}<Card {item} />{/each}
  </div>
{/if}
