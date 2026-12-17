<script lang="ts">
  import type { Snippet } from 'svelte';
  import { MediaQuery } from 'svelte/reactivity';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import { tr } from './i18n.svelte';

  let {
    children,
    heading,
    tools,
    kind,
    count,
    selected = '',
  }: {
    children: Snippet;
    heading: Snippet;
    tools?: Snippet;
    kind: 'resume' | 'rail' | 'mixes' | 'shortcuts';
    count: number;
    selected?: string;
  } = $props();
  const reduced = new MediaQuery('(prefers-reduced-motion: reduce)');
  let strip: HTMLDivElement;
  let width = $state(0),
    distance = $state(0),
    left = $state(0);
  const mixes = $derived(kind === 'mixes' || kind === 'shortcuts');
  const featured = $derived(kind === 'resume');
  function measure() {
    left = strip.scrollLeft;
    distance = strip.scrollWidth - strip.clientWidth;
  }
  $effect(() => {
    // Recalculate the page boundaries when the list or its container changes.
    void count;
    if (width) measure();
  });
  $effect(() => {
    if (!mixes) return;
    void selected;
    void count;
    const active = strip.querySelector<HTMLElement>('[aria-current="page"]');
    strip.scrollLeft = active?.parentElement?.offsetLeft ?? 0;
  });
  function move(direction: number) {
    const [first, second] = strip.children;
    if (!second) return;
    const stride =
      second.getBoundingClientRect().left - first.getBoundingClientRect().left;
    if (stride <= 0) return;
    const perPage = Math.max(1, Math.round(width / stride));
    strip.scrollBy({
      left: stride * perPage * direction,
      behavior: reduced.current ? 'instant' : 'smooth',
    });
  }
</script>

<section
  class:rail-section={!mixes}
  class:featured
  class:mixes
  class:shortcuts={kind === 'shortcuts'}
  class="carousel"
>
  <div class="row heading">
    {@render heading()}
    {#if distance > 1}
      <div class="pager">
        {#if featured}<span aria-live="polite">
            {Math.round(
              Math.max(0, Math.min(1, left / distance)) * (count - 1),
            ) + 1} / {count}
          </span>{/if}
        <button
          class="icon"
          aria-label={mixes ? tr('Vorheriger Mix') : tr('Zurück')}
          disabled={left <= 1}
          onclick={() => move(-1)}
        >
          <ChevronLeft size={19} />
        </button>
        <button
          class="icon"
          aria-label={mixes ? tr('Nächster Mix') : tr('Weiter')}
          disabled={left >= distance - 1}
          onclick={() => move(1)}
        >
          <ChevronRight size={19} />
        </button>
      </div>
    {/if}
  </div>
  {@render tools?.()}
  <div
    class={mixes ? 'strip' : 'rail'}
    bind:this={strip}
    bind:clientWidth={width}
    onscroll={measure}
  >
    {@render children()}
  </div>
</section>

<style>
  .carousel {
    --gap: 16px;
    container-type: inline-size;
    position: relative;
    margin-bottom: clamp(24px, 2.4vw, 40px);
  }
  .heading {
    min-height: 44px;
    margin-bottom: 10px;
    gap: 8px;
    flex-wrap: wrap;
  }
  .heading :global(h2) {
    margin-right: auto;
    font-size: clamp(1.05rem, 0.95rem + 0.6cqi, 1.45rem);
    display: flex;
    align-items: center;
    gap: 10px;
    overflow-wrap: anywhere;
  }
  .heading :global(h2 > svg) {
    color: var(--violet);
  }
  .pager {
    display: flex;
    align-items: center;
    gap: 5px;
  }
  .pager span {
    font-size: 13px;
    font-variant-numeric: tabular-nums;
    margin-right: 8px;
  }
  .pager button {
    background: #ffffff0b;
    border: 1px solid var(--line);
    border-radius: 50%;
    width: 36px;
    min-height: 36px;
  }
  .pager button:disabled {
    opacity: 0.38;
  }
  .pager button:enabled:hover {
    background: var(--wash);
    border-color: #bca3ff66;
  }
  .rail,
  .strip {
    position: relative;
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: calc(
      (100% - (var(--columns) - 1) * var(--gap)) / var(--columns)
    );
    gap: var(--gap);
    overflow-x: auto;
    scroll-snap-type: x mandatory;
    scrollbar-width: none;
    overflow-anchor: none;
  }
  .rail,
  .strip {
    --columns: 1;
  }
  .featured .rail {
    gap: 0;
  }
  .featured {
    background: #191829;
    border-radius: 22px;
    isolation: isolate;
    overflow: hidden;
    margin-bottom: 18px;
  }
  .featured .heading {
    position: absolute;
    inset: 0 0 auto;
    padding: 16px clamp(18px, 3cqi, 48px) 32px;
    z-index: 1;
    background: linear-gradient(#0b091791, transparent);
    pointer-events: none;
  }
  .featured .pager {
    pointer-events: auto;
    background: #0a0916b8;
    border-radius: 32px;
    padding: 4px 4px 4px 16px;
    backdrop-filter: blur(16px);
  }
  .featured .heading :global(h2) {
    font-size: 12px;
    letter-spacing: 0.11em;
    text-transform: uppercase;
    color: #e3d8ff;
    text-shadow: 0 1px 5px #090915;
  }
  .shortcuts {
    margin-bottom: 20px;
  }
  .shortcuts .heading {
    margin-bottom: 4px;
  }
  .shortcuts .heading :global(h2) {
    font-size: 1rem;
  }
  @container (min-width:540px) {
    .strip,
    .carousel:not(.featured) .rail {
      --columns: 2;
    }
  }
  @container (min-width:780px) {
    .strip,
    .carousel:not(.featured) .rail {
      --columns: 3;
    }
  }
  @container (min-width:1030px) {
    .carousel:not(.featured) .rail {
      --columns: 4;
    }
  }
  @container (min-width:1350px) {
    .carousel:not(.featured) .rail {
      --columns: 5;
    }
  }
  @container (min-width:1630px) {
    .carousel:not(.featured) .rail {
      --columns: 6;
    }
  }
  @container (max-width:540px) {
    .heading {
      gap: 4px;
      margin-bottom: 6px;
    }
    .heading :global(h2 > svg),
    .pager span {
      display: none;
    }
    .featured .heading {
      padding: 10px 12px 30px 16px;
    }
    .featured .pager {
      padding: 0;
    }
    .pager {
      gap: 0;
    }
    .pager button {
      background: none;
      border-color: transparent;
    }
  }
  @media (pointer: coarse), (max-width: 840px) {
    .pager button {
      width: 44px;
      min-height: 44px;
    }
  }
</style>
