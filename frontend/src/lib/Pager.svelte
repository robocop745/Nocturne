<script lang="ts">
  import { page } from '$app/state';
  import { tr } from '$lib/i18n.svelte';
  let {
    total,
    field = 'page',
    label,
  }: { total: number; field?: string; label: string } = $props();
  const current = $derived(Number(page.url.searchParams.get(field) || 1));
  const pages = $derived(Math.ceil(total / 36));
  function link(target: number) {
    const url = new URL(page.url);
    if (target === 1) url.searchParams.delete(field);
    else url.searchParams.set(field, String(target));
    return url.pathname + url.search;
  }
</script>

{#if pages > 1 || current > 1}
  <nav
    class="mt-5 flex flex-wrap items-center justify-center gap-4"
    aria-label={label}
  >
    {#if current > 1}<a class="soft" href={link(current - 1)}>
        {tr('Zurück')}
      </a>{/if}
    <span class="muted">{current} / {Math.max(pages, current)}</span>
    {#if current < pages}<a class="soft" href={link(current + 1)}>
        {tr('Weiter')}
      </a>{/if}
  </nav>
{/if}
