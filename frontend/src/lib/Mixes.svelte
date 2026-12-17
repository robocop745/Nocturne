<script lang="ts">
  import { page } from '$app/state';
  import { tr } from './i18n.svelte';
  import { post, ApiError } from './catalog';
  import { resource } from './resource.svelte';
  import ArrowUpRight from '@lucide/svelte/icons/arrow-up-right';
  import Bookmark from '@lucide/svelte/icons/bookmark';
  import Images from '@lucide/svelte/icons/images';
  import Sparkles from '@lucide/svelte/icons/sparkles';
  import Heart from '@lucide/svelte/icons/heart';
  import Trash from '@lucide/svelte/icons/trash-2';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Plus from '@lucide/svelte/icons/plus';

  let { library = false }: { library?: boolean } = $props();
  type Mix = { id: number; name: string; query: string };
  const saved = resource<Mix[]>(() => 'mixes');
  const presets = $derived([
    {
      name: tr('Ungesehen in 4K'),
      query: 'height=2160&unseen=1',
      icon: Sparkles,
      tone: 'purple',
      description: tr('Neue Szenen in Ultra HD.'),
    },
    {
      name: tr('Szenen mit Foto-Set'),
      query: 'pictures=1',
      icon: Images,
      tone: 'mint',
      description: tr('Vom Video direkt zur Galerie.'),
    },
    {
      name: tr('Ungesehene Favoriten'),
      query: 'favorite=1&unseen=1',
      icon: Heart,
      tone: 'pink',
      description: tr('Für später markiert und noch offen.'),
    },
  ]);
  const mixes = $derived([
    ...(saved.data ?? []).map((item) => ({
      item,
      name: item.name,
      query: item.query,
      icon: Bookmark,
      tone: 'sky',
      description: tr('Deine gespeicherten Filter'),
    })),
    ...presets.map((preset) => ({ ...preset, item: undefined })),
  ]);
  let query = $derived.by(() => {
    const params = new URLSearchParams(page.url.searchParams);
    params.delete('page');
    params.sort();
    return params.toString();
  });
  let strip: HTMLDivElement;
  let position = $state(0);
  function step() {
    return (
      (strip.children[1] as HTMLElement).offsetLeft -
      (strip.children[0] as HTMLElement).offsetLeft
    );
  }
  function navigate(delta: number) {
    strip.scrollBy({ left: delta * step(), behavior: 'smooth' });
  }
  $effect(() => {
    if (saved.data && strip) {
      const active = strip.querySelector<HTMLElement>('.current');
      strip.scrollLeft = active?.offsetLeft ?? 0;
      position = Math.round(strip.scrollLeft / step());
    }
  });
  let name = $state(''),
    editing = $state(false),
    busy = $state(false),
    message = $state('');
  async function update(item?: Mix) {
    if (busy || (item && !confirm(tr('Mix löschen?') + ' ' + item.name)))
      return;
    busy = true;
    message = '';
    try {
      if (item) await post('mixes/delete', { id: item.id });
      else await post('mixes', { name: name.trim(), query });
      message = item ? tr('Mix gelöscht.') : tr('Mix gespeichert.');
      name = '';
      editing = false;
      saved.retry();
    } catch (e) {
      message =
        e instanceof ApiError && e.status === 409
          ? tr('Dieser Mix-Name ist bereits vergeben.')
          : (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="mixes" aria-label={tr('Mixe')}>
  <div class="row">
    <h2>{tr('Mixe')}</h2>
    {#if library}
      <button
        class="accent flex gap-1 items-center text-sm"
        disabled={!query || busy}
        aria-expanded={editing}
        onclick={() => {
          editing = !editing;
          message = '';
        }}
      >
        <Plus size={17} />{tr('Mix speichern')}
      </button>
    {:else}<a href="/library" class="accent text-sm">
        {tr('Mixe verwalten')}
      </a>{/if}
    <div class="pager">
      <button
        class="icon"
        aria-label={tr('Vorheriger Mix')}
        disabled={position === 0}
        onclick={() => navigate(-1)}
      >
        <ChevronLeft size={20} />
      </button>
      <button
        class="icon"
        aria-label={tr('Nächster Mix')}
        disabled={position >= mixes.length - 1}
        onclick={() => navigate(1)}
      >
        <ChevronRight size={20} />
      </button>
    </div>
  </div>
  {#if library && editing && query}
    <form
      onsubmit={(e) => {
        e.preventDefault();
        update();
      }}
    >
      <input
        aria-label={tr('Mix-Name')}
        placeholder={tr('Mix-Name')}
        required
        maxlength="64"
        bind:value={name}
      />
      <button class="primary" disabled={!name.trim() || busy}>
        {tr('Speichern')}
      </button>
    </form>
  {/if}
  {#if saved.error}<button class="soft" onclick={saved.retry}>
      {tr('Erneut versuchen')}
    </button>{/if}
  {#if message}<p role="status" class="muted text-sm">{message}</p>{/if}
  <div
    class="strip"
    bind:this={strip}
    onscroll={() => (position = Math.round(strip.scrollLeft / step()))}
  >
    {#each mixes as mix (mix.item?.id ?? mix.query)}
      {@const current = library && query === mix.query}
      <div class="mix {mix.tone}" class:current>
        <a
          href={'/library?' + mix.query}
          aria-label={mix.name}
          aria-current={current ? 'page' : undefined}
        >
          <svg
            class="waves"
            viewBox="0 0 360 160"
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            {#each Array(22) as _, i}
              <path
                d={`M-5 ${54 + i * 2} C125 ${-84 + i * 5} 158 ${220 - i * 6} 365 ${-4 + i * 3}`}
              />
            {/each}
          </svg>
          <span class="symbol"><mix.icon size={23} /></span>
          <span class="launch"><ArrowUpRight size={19} /></span>
          <strong title={mix.name}>{mix.name}</strong>
          <span class="description">{mix.description}</span>
        </a>
        {#if library && mix.item}
          <button
            disabled={busy}
            aria-label={tr('Mix löschen') + ' ' + mix.name}
            onclick={() => update(mix.item)}
          >
            <Trash size={16} />
          </button>
        {/if}
      </div>
    {/each}
  </div>
</section>

<style>
  .mixes {
    margin-bottom: 1.55rem;
  }
  .row {
    margin-bottom: 6px;
  }
  .row :is(button, a),
  .mix button {
    min-height: 44px;
    display: inline-flex;
    align-items: center;
  }
  form {
    display: flex;
    gap: 8px;
    max-width: 440px;
    margin-bottom: 12px;
  }
  input {
    min-width: 0;
  }

  .strip {
    position: relative;
    display: flex;
    gap: clamp(12px, 1.3vw, 22px);
    overflow-x: auto;
    scrollbar-width: thin;
    scrollbar-color: #ffffff24 transparent;
    padding-block: 4px 10px;
    scroll-snap-type: x proximity;
    overflow-anchor: none;
  }
  .mix {
    --ink: #94cdff;
    --base: #163964;
    flex: 1 0 min(86%, 15.5rem);
    min-width: 0;
    position: relative;
    scroll-snap-align: start;
    border-radius: 20px;
    overflow: hidden;
    background:
      radial-gradient(ellipse at 86% -40%, var(--ink), transparent 58%),
      linear-gradient(165deg, var(--base) 30%, #10111c 115%);
    border: 1px solid #ffffff20;
    transition:
      border-color 0.2s,
      transform 0.2s;
  }
  .purple {
    --ink: #c5abff;
    --base: #493086;
  }
  .mint {
    --ink: #7af2dc;
    --base: #105155;
  }
  .pink {
    --ink: #ffafcc;
    --base: #792e53;
  }
  .waves {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    stroke: var(--ink);
    stroke-width: 1;
    fill: none;
    opacity: 0.39;
    mask-image: linear-gradient(35deg, transparent 30%, black 85%);
    transition: scale 0.4s;
  }
  .mint .waves {
    transform: scaleY(-1) translateY(28%);
  }
  .pink .waves {
    transform: scaleX(-1) translateY(-12%);
  }
  .mix a {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    height: 100%;
    padding: clamp(16px, 1.6vw, 26px);
    color: white;
    outline-offset: -4px;
    border-radius: inherit;
  }
  .symbol,
  .launch {
    position: relative;
    display: grid;
    place-items: center;
    border-radius: 50%;
    background: #10102080;
    color: var(--ink);
    width: 42px;
    height: 42px;
    margin-bottom: clamp(20px, 2vw, 36px);
  }
  .launch {
    position: absolute;
    top: 16px;
    right: 16px;
    width: 31px;
    height: 31px;
    background: var(--ink);
    color: #111222;
    transition: transform 0.2s;
  }
  .mix strong {
    position: relative;
    margin-top: auto;
    max-width: 100%;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: clamp(1.05rem, 1.45vw, 1.36rem);
    letter-spacing: -0.03em;
  }
  .description {
    position: relative;
    font-size: 0.875rem;
    color: #f6f5ffe0;
    margin-top: 3px;
  }
  .mix button {
    position: absolute;
    top: 10px;
    right: 52px;
    width: 44px;
    justify-content: center;
    color: white;
    border-radius: 50%;
    background: #10102070;
  }
  .mix button:hover {
    background: #92274b;
  }
  .mix:is(:hover, :focus-within, .current) {
    border-color: var(--ink);
  }
  .current {
    box-shadow: inset 0 0 0 2px var(--ink);
  }
  .pager {
    display: none;
  }
  @media (max-width: 840px) {
    .mixes {
      margin-bottom: 1.1rem;
    }
    .row {
      gap: 0.4rem;
      margin-bottom: 4px;
      flex-wrap: wrap;
    }
    .row h2 {
      margin-right: auto;
      font-size: 1.15rem;
    }
    .row .accent {
      font-size: 0.825rem;
    }
    .row .accent:disabled {
      display: none;
    }
    .pager {
      display: flex;
    }
    .pager button {
      width: 44px;
    }
    .pager button:disabled {
      opacity: 0.32;
    }
    .strip {
      scrollbar-width: none;
      scroll-snap-type: x mandatory;
      padding: 0;
    }
    .mix {
      flex: 0 0 100%;
      border-radius: 16px;
    }
    .mix a {
      display: grid;
      grid-template-columns: 36px minmax(0, 1fr) 28px;
      grid-template-rows: auto auto;
      gap: 3px 12px;
      padding: 16px 14px;
      align-content: center;
    }
    .symbol,
    .launch {
      grid-row: 1 / 3;
      align-self: center;
      margin: 0;
      width: 36px;
      height: 36px;
    }
    .launch {
      position: relative;
      inset: auto;
      grid-column: 3;
      width: 28px;
      height: 28px;
    }
    .mix strong,
    .description {
      grid-column: 2;
      margin: 0;
    }
    .mix strong {
      font-size: 1rem;
      white-space: normal;
      overflow-wrap: anywhere;
      line-height: 1.3;
    }
    .description {
      font-size: 0.8rem;
      line-height: 1.35;
    }
    .mix:has(button) .launch {
      display: none;
    }
    .mix:has(button) a {
      padding-right: 22px;
    }
    .mix button {
      right: 6px;
      top: calc(50% - 22px);
    }
  }
  @media (hover: hover) and (prefers-reduced-motion: no-preference) {
    .mix:hover {
      transform: translateY(-3px);
    }
    .mix:hover .launch {
      transform: translate(2px, -2px);
    }
    .mix:hover .waves {
      scale: 1.08;
    }
  }
</style>
