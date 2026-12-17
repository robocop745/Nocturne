<script lang="ts">
  import { onMount } from 'svelte';
  import { tr } from './i18n.svelte';
  import Large from '@lucide/svelte/icons/grid-2x2';
  import Small from '@lucide/svelte/icons/grid-3x3';

  let { compact = $bindable(false) }: { compact?: boolean } = $props();
  const key = 'nocturne.compactCards';
  onMount(() => {
    try {
      compact = localStorage.getItem(key) === '1';
    } catch {
      /* Optional preference */
    }
  });
  function change(value: boolean) {
    compact = value;
    try {
      localStorage.setItem(key, value ? '1' : '0');
    } catch {
      /* Keep the page setting */
    }
  }
</script>

<div class="density">
  {#each [false, true] as small}
    {@const label = small ? tr('Kompakte Karten') : tr('Große Karten')}
    <button
      title={label}
      aria-label={label}
      aria-pressed={compact === small}
      onclick={() => change(small)}
    >
      {#if small}<Small size={18} />{:else}<Large size={18} />{/if}
    </button>
  {/each}
</div>

<style>
  .density {
    display: flex;
    flex: none;
    border-radius: 12px;
    padding: 3px;
    background: #ffffff06;
    border: 1px solid var(--line);
  }
  button {
    display: grid;
    place-items: center;
    width: 36px;
    height: 32px;
    color: var(--muted);
    border-radius: 8px;
  }
  button:hover {
    color: white;
  }
  button[aria-pressed='true'] {
    background: #433660;
    color: #e3d8ff;
  }
  @media (pointer: coarse), (max-width: 840px) {
    button {
      width: 44px;
      height: 40px;
    }
  }
</style>
