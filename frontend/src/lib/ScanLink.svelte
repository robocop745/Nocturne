<script lang="ts">
  import { getSession } from './session';
  import { tr } from './i18n.svelte';
  import FolderSync from '@lucide/svelte/icons/folder-sync';
  const session = getSession();
</script>

{#if session()?.role === 'admin'}
  <a class="soft" href="/admin?tab=whisparr">
    <FolderSync size={18} />{tr('Whisparr & Scan')}
  </a>
{/if}

<style>
  a.soft {
    min-height: 44px;
    color: var(--violet);
    font-size: 0.9rem;
  }
  a.soft:hover {
    background: var(--wash);
    color: white;
  }
</style>
