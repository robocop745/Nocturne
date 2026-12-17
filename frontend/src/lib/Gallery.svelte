<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Download from '@lucide/svelte/icons/download';
  import X from '@lucide/svelte/icons/x';
  import ZoomIn from '@lucide/svelte/icons/zoom-in';
  import ZoomOut from '@lucide/svelte/icons/zoom-out';
  import type { Photo } from './catalog';
  let { photos: all }: { photos: Photo[] } = $props();
  function folder(p: Photo) {
    const path = p.relative_path ?? '';
    return path.substring(0, path.lastIndexOf('/'));
  }
  const folders = $derived([...new Set(all.map(folder))]);
  let selected = $state<string | null>(null);
  const photos = $derived(
    selected === null ? all : all.filter((p) => folder(p) === selected),
  );
  let dialog: HTMLDialogElement;
  let index = $state(0),
    active = $state(false),
    interval = $state(0),
    zoom = $state(1),
    x = $state(0),
    y = $state(0);
  let photo = $derived(photos[index]);
  let originX = 0,
    originY = 0,
    lastX = 0,
    lastY = 0,
    initialZoom = 1,
    distance = 0;
  function scale(n: number) {
    zoom = Math.max(1, Math.min(n, 5));
    if (zoom === 1) x = y = 0;
  }
  function move(step: number) {
    scale(1);
    index = (index + step + photos.length) % photos.length;
  }
  function show(i: number) {
    index = i;
    scale(1);
    active = true;
    dialog.showModal();
  }
  function key(e: KeyboardEvent) {
    if (!active || e.target instanceof HTMLSelectElement) return;
    if (e.key === 'ArrowRight') move(1);
    if (e.key === 'ArrowLeft') move(-1);
  }
  function span(t: TouchList) {
    return Math.hypot(t[1].clientX - t[0].clientX, t[1].clientY - t[0].clientY);
  }
  function start(e: TouchEvent) {
    const t = e.touches;
    originX = t[0].clientX;
    originY = t[0].clientY;
    lastX = x;
    lastY = y;
    distance = t.length === 2 ? span(t) : 0;
    initialZoom = zoom;
  }
  function drag(e: TouchEvent) {
    const t = e.touches;
    if (distance && t.length === 2) scale((initialZoom * span(t)) / distance);
    else if (!distance && zoom > 1) {
      const bound = (v: number, dim: number) =>
        Math.max((-dim * (zoom - 1)) / 2, Math.min(v, (dim * (zoom - 1)) / 2));
      x = bound(lastX + t[0].clientX - originX, innerWidth);
      y = bound(lastY + t[0].clientY - originY, innerHeight);
    }
  }
  function end(e: TouchEvent) {
    if (distance || zoom > 1 || e.touches.length) return;
    const dx = e.changedTouches[0].clientX - originX;
    if (
      Math.abs(dx) >
      Math.max(46, Math.abs(e.changedTouches[0].clientY - originY))
    )
      move(dx > 0 ? -1 : 1);
  }
  $effect(() => {
    if (!active) return;
    for (const step of [-1, 1]) {
      const next = new Image();
      const adjacent = photos[(index + step + photos.length) % photos.length];
      next.src = adjacent.view ?? adjacent.original;
    }
    if (interval && zoom === 1) {
      const timer = setTimeout(() => move(1), interval * 1000);
      return () => clearTimeout(timer);
    }
  });
</script>

<svelte:window onkeydown={key} />
{#if folders.some(Boolean)}
  <label class="flex flex-wrap items-center gap-3 mb-4 text-sm muted">
    {tr('Unterordner')}
    <select class="max-w-full min-w-0" bind:value={selected}>
      <option value={null}>{tr('Alle Bilder')} ({all.length})</option>
      {#each folders as name}
        <option value={name}>{name || tr('Hauptordner')}</option>
      {/each}
    </select>
  </label>
{/if}
<div class="masonry">
  {#each photos as p, i (p.id)}
    <button
      aria-label="{tr('Bild')} {i + 1} {tr('öffnen')}"
      title={p.relative_path}
      onclick={() => show(i)}
    >
      <img
        src={p.thumbnail}
        width={p.width}
        height={p.height}
        loading="lazy"
        alt=""
      />
    </button>
  {/each}
</div>
<dialog
  bind:this={dialog}
  onclose={() => {
    active = false;
    interval = 0;
  }}
  aria-label={tr('Bildbetrachter')}
>
  {#if active}
    <div
      class="canvas"
      ontouchstart={start}
      ontouchmove={drag}
      ontouchend={end}
      role="group"
      aria-label={tr('Bild')}
    >
      {#key photo.id}<img
          src={photo.view ?? photo.original}
          alt="{tr('Bild')} {index + 1}"
          style:transform={'translate(' +
            x +
            'px,' +
            y +
            'px) scale(' +
            zoom +
            ')'}
        />{/key}
    </div>
    <div class="bar">
      <span>{index + 1} / {photos.length}</span>
      <select aria-label={tr('Diashow')} bind:value={interval}>
        <option value={0}>
          {tr('Diashow')}
        </option>{#each [3, 5, 10, 20] as sec}<option value={sec}>
            {sec} s
          </option>{/each}
      </select>
      <button
        aria-label={tr('Verkleinern')}
        class="icon"
        onclick={() => scale(zoom / 1.5)}
      >
        <ZoomOut />
      </button>
      <button
        aria-label={tr('Vergrößern')}
        class="icon"
        onclick={() => scale(zoom * 1.5)}
      >
        <ZoomIn />
      </button>
      <a
        class="icon"
        aria-label={tr('Herunterladen')}
        href={photo.original}
        download
      >
        <Download />
      </a>
      <button
        aria-label={tr('Schließen')}
        class="icon"
        onclick={() => dialog.close()}
      >
        <X />
      </button>
    </div>
    <button
      class="prev icon"
      aria-label={tr('Vorheriges Bild')}
      onclick={() => move(-1)}
    >
      <ChevronLeft />
    </button>
    <button
      class="next icon"
      aria-label={tr('Nächstes Bild')}
      onclick={() => move(1)}
    >
      <ChevronRight />
    </button>
  {/if}
</dialog>

<style>
  .masonry {
    columns: 240px;
    column-gap: 12px;
  }
  .masonry button {
    width: 100%;
    display: block;
    break-inside: avoid;
    margin-bottom: 12px;
  }
  .masonry img {
    width: 100%;
    height: auto;
    border-radius: 12px;
  }
  dialog {
    position: fixed;
    inset: 0;
    width: 100vw;
    height: 100dvh;
    max-width: none;
    max-height: none;
    background: #050508;
    color: white;
    overflow: hidden;
  }
  .canvas {
    height: 100%;
    touch-action: none;
  }
  .canvas img {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
  .bar {
    position: absolute;
    inset: 0 0 auto;
    display: flex;
    align-items: center;
    padding: calc(env(safe-area-inset-top) + 10px) 2vw 24px;
    background: linear-gradient(#000c, transparent);
  }
  .bar span {
    margin-right: auto;
    white-space: nowrap;
    font-size: 13px;
  }
  .bar select {
    font-size: 13px;
    padding: 7px;
    max-width: 28vw;
  }
  .prev,
  .next {
    position: absolute;
    top: 50%;
    background: #0007;
  }
  .prev {
    left: 2%;
  }
  .next {
    right: 2%;
  }
  @media (max-width: 540px) {
    .masonry {
      columns: 2;
    }
    .icon {
      width: 38px;
    }
  }
</style>
