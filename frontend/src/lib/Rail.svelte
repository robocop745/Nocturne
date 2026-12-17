<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import Card from './Card.svelte';
  import type { Scene, PhotoSet } from './catalog';
  let {
    title,
    items,
    resume = false,
    href,
  }: {
    title: string;
    items: (Scene | PhotoSet)[];
    resume?: boolean;
    href?: string;
  } = $props();
  let rail = $state<HTMLDivElement>(),
    width = $state(0),
    total = $state(0);
  function measure(node: HTMLDivElement) {
    const observer = new ResizeObserver(() => (total = node.scrollWidth));
    observer.observe(node);
    return { destroy: () => observer.disconnect() };
  }
  function shift(direction: number) {
    if (!rail) return;
    const step = (rail.children[1] as HTMLElement | undefined)?.offsetLeft;
    const first = (rail.children[0] as HTMLElement | undefined)?.offsetLeft;
    if (step === undefined || first === undefined) return;
    const stride = step - first;
    const visible = Math.max(1, Math.round(width / stride));
    rail.scrollBy({ left: stride * visible * direction, behavior: 'smooth' });
  }
</script>

<section class="rail-section">
  <div class="row mb-4">
    <h2>
      {#if href}<a class="flex items-center gap-1" {href}>
          {title}<ChevronRight size={18} />
        </a>{:else}{title}{/if}
    </h2>
    {#if items.length && total > width}<div class="flex">
        <button
          aria-label={tr('Zurück')}
          class="icon"
          onclick={() => shift(-1)}
        >
          <ChevronLeft />
        </button><button
          aria-label={tr('Weiter')}
          class="icon"
          onclick={() => shift(1)}
        >
          <ChevronRight />
        </button>
      </div>{/if}
  </div>
  <div class="rail" bind:this={rail} bind:clientWidth={width} use:measure>
    {#each items as item}<Card {item} {resume} />{/each}
  </div>
</section>
