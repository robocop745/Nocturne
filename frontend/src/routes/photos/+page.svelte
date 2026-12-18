<script lang="ts">
  import ScanLink from '$lib/ScanLink.svelte';
  import { tr } from '$lib/i18n.svelte';
  import Density from '$lib/Density.svelte';
  import Card from '$lib/Card.svelte';
  import Pager from '$lib/Pager.svelte';
  import { page } from '$app/state';
  import Status from '$lib/Status.svelte';
  import type { PhotoSet } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  let compact = $state(false);
  const sets = resource<{ sets: PhotoSet[]; total: number }>(
    () =>
      'photos?page=' +
      encodeURIComponent(page.url.searchParams.get('page') || '1'),
  );
</script>

<div class="row mb-5">
  <h1 class="!mb-0">{tr('Foto-Sets')}</h1>
  <Density bind:compact />
</div>
<Status source={sets} />
<div class="cards" class:compact>
  {#each sets.data?.sets ?? [] as item}<Card {item} />{/each}
</div>
{#if sets.data?.total === 0 && !sets.loading}<div class="empty">
    {tr('Keine Foto-Sets vorhanden')}
    <ScanLink />
  </div>{/if}

{#if sets.data && !sets.loading}
  <Pager total={sets.data.total} label={tr('Foto-Sets')} />
{/if}
