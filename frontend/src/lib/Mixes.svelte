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
  import Carousel from './Carousel.svelte';
  import Layers from '@lucide/svelte/icons/layers';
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

<Carousel
  kind={library ? 'shortcuts' : 'mixes'}
  selected={query}
  count={mixes.length}
>
  {#snippet heading()}
    <h2><Layers size={20} />{tr('Mixe')}</h2>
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
  {/snippet}
  {#snippet tools()}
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
  {/snippet}
  {#each mixes as mix (mix.item?.id ?? mix.query)}
    {@const current = library && query === mix.query}
    <div class="mix {mix.tone}" class:compact={library} class:current>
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
        {#if !library || !mix.item}<span class="launch">
            <ArrowUpRight size={19} />
          </span>{/if}
        <strong title={mix.name}>{mix.name}</strong>
        {#if !library}<span class="description">{mix.description}</span>{/if}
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
</Carousel>

<style>
  .accent {
    min-height: 44px;
    display: inline-flex;
    align-items: center;
    font-size: 0.86rem;
  }
  form {
    display: flex;
    gap: 8px;
    max-width: 440px;
    margin-bottom: 12px;
  }
  .mix {
    --ink: #94cdff;
    --base: #163964;

    min-width: 0;
    position: relative;
    scroll-snap-align: start;
    border-radius: 15px;
    overflow: hidden;
    background:
      radial-gradient(ellipse at 100% -65%, var(--ink), transparent 58%),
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
    opacity: 0.27;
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
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-content: center;
    align-items: center;
    padding: 18px 16px;
    column-gap: 12px;
    height: 100%;
    color: white;
    outline-offset: -4px;
    border-radius: inherit;
  }
  .symbol,
  .launch {
    display: grid;
    place-items: center;
    color: var(--ink);
    grid-row: 1 / 3;
    position: relative;
  }
  .symbol {
    width: 40px;
    height: 40px;
    border-radius: 13px;
    background: #100e2166;
  }
  .launch {
    grid-column: 3;
  }
  .mix strong,
  .description {
    position: relative;
    grid-column: 2;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .mix strong {
    font-size: 1rem;
    letter-spacing: -0.02em;
  }
  .description {
    margin-top: 4px;
    font-size: 13px;
    color: #f5f4ffdf;
  }
  .mix button {
    display: grid;
    place-items: center;
    position: absolute;
    top: calc(50% - 22px);
    right: 4px;
    width: 44px;
    height: 44px;
    border-radius: 12px;
  }
  .mix button:hover {
    background: #92274b;
  }
  .mix:is(:hover, :focus-within, .current) {
    border-color: var(--ink);
  }
  .current {
    box-shadow: inset 0 0 0 1px var(--ink);
  }
  .compact {
    border-radius: 12px;
  }
  .compact a {
    padding: 12px 14px;
    column-gap: 9px;
    min-height: 54px;
  }
  .compact strong {
    font-size: 14px;
  }
  .compact .symbol {
    width: auto;
    height: auto;
    background: none;
  }
  .compact .symbol :global(svg) {
    width: 18px;
  }
  .compact:has(button) a {
    padding-right: 44px;
  }
  @container (max-width:920px) {
    .mix a {
      column-gap: 9px;
      padding-inline: 12px;
    }
    .symbol {
      width: 34px;
      height: 34px;
    }
    .mix strong {
      font-size: 14px;
    }
    .description {
      font-size: 12px;
    }
  }
  @container (max-width:460px) {
    .accent {
      font-size: 13px;
    }
    .accent:disabled {
      display: none;
    }
    .mix a {
      padding-block: 13px;
    }
  }
</style>
