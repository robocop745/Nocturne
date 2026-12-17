<script lang="ts">
  import ScanLink from '$lib/ScanLink.svelte';
  import { tr } from '$lib/i18n.svelte';
  import Density from '$lib/Density.svelte';
  import Card from '$lib/Card.svelte';
  import Status from '$lib/Status.svelte';
  import type { PhotoSet } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  let compact = $state(false);
  const sets = resource<PhotoSet[]>(() => 'photos');
</script>

<div class="row mb-5">
  <h1 class="!mb-0">{tr('Foto-Sets')}</h1>
  <Density bind:compact />
</div>
<Status source={sets} />
<div class="cards" class:compact>
  {#each sets.data ?? [] as item}<Card {item} />{/each}
</div>
{#if sets.data?.length === 0}<div class="empty">
    {tr('Keine Foto-Sets vorhanden')}
    <ScanLink />
  </div>{/if}
