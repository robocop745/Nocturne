<script lang="ts">
  import Card from '$lib/Card.svelte';
  import Status from '$lib/Status.svelte';
  import type { PhotoSet } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  const sets = resource<PhotoSet[]>(() => 'photos');
</script>

<h1>Foto-Sets</h1>
<Status source={sets} />
<div class="cards">
  {#each sets.data ?? [] as item}<Card {item} />{/each}
</div>
{#if sets.data?.length === 0}<div class="empty">
    Keine Foto-Sets vorhanden
  </div>{/if}
