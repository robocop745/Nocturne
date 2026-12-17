<script lang="ts">
  import type { Component } from 'svelte';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Card from './Card.svelte';
  import Carousel from './Carousel.svelte';
  import type { Scene, PhotoSet } from './catalog';
  let {
    title,
    items,
    icon: Icon,
    href,
  }: {
    title: string;
    items: (Scene | PhotoSet)[];
    icon: Component<{ size: number }>;
    href?: string;
  } = $props();
</script>

<Carousel kind="rail" count={items.length}>
  {#snippet heading()}
    <h2>
      <Icon size={20} />
      {#if href}<a class="flex items-center gap-1" {href}>
          {title}<ChevronRight size={18} />
        </a>{:else}{title}{/if}
    </h2>
  {/snippet}
  {#each items as item}<Card {item} />{/each}
</Carousel>
