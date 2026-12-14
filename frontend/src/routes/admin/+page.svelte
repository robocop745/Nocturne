<script lang="ts">
  import Status from '$lib/Status.svelte';
  import { resource } from '$lib/resource.svelte';
  const health = resource<Record<string, boolean>>(() => 'health');
</script>

<h1>Systemstatus</h1>
<Status source={health} />
{#if health.data}
  {#each Object.entries(health.data) as [key, ok]}
    <div class="panel flex justify-between my-3">
      <strong>{key}</strong><span class:text-emerald-300={ok}>
        {ok ? 'Erreichbar' : 'Ausgefallen'}
      </span>
    </div>
  {/each}
  <button class="soft" onclick={health.retry}>Aktualisieren</button>
{/if}
