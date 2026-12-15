<script lang="ts">
  import ScanLink from '$lib/ScanLink.svelte';
  import { tr } from '$lib/i18n.svelte';
  import Card from '$lib/Card.svelte';
  import Status from '$lib/Status.svelte';
  import type { PhotoSet } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  const sets = resource<PhotoSet[]>(() => 'photos');
</script>

<h1>{tr('Foto-Sets')}</h1>
<Status source={sets} />
<div class="cards">
  {#each sets.data ?? [] as item}<Card {item} />{/each}
</div>
{#if sets.data?.length === 0}<div class="empty">
    {tr('Keine Foto-Sets vorhanden')}
    <ScanLink />
  </div>{/if}
