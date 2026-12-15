<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import CloudOff from '@lucide/svelte/icons/cloud-off';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  let {
    source,
  }: { source: { error: string; loading: boolean; retry: () => void } } =
    $props();
</script>

{#if source.error}
  <div class="empty" role="alert">
    <CloudOff size={32} />
    <p>{source.error}</p>
    <button class="soft" onclick={source.retry}>
      <RotateCw size={16} />{tr('Erneut versuchen')}
    </button>
  </div>
{:else if source.loading}
  <div
    role="status"
    class="flex items-center justify-center gap-2 py-12 text-zinc-400"
  >
    <LoaderCircle class="animate-spin" size={18} />{tr('Wird geladen …')}
  </div>
{/if}
