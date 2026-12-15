<script lang="ts">
  import { page } from '$app/state';
  import { tr } from './i18n.svelte';
  import { post, ApiError } from './catalog';
  import { resource } from './resource.svelte';
  import Bookmark from '@lucide/svelte/icons/bookmark';
  import Images from '@lucide/svelte/icons/images';
  import Sparkles from '@lucide/svelte/icons/sparkles';
  import Heart from '@lucide/svelte/icons/heart';
  import Trash from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';

  let { library = false }: { library?: boolean } = $props();
  type Mix = { id: number; name: string; query: string };
  const saved = resource<Mix[]>(() => 'mixes');
  const presets = [
    {
      name: tr('Ungesehen in 4K'),
      query: 'height=2160&unseen=1',
      icon: Sparkles,
    },
    { name: tr('Szenen mit Foto-Set'), query: 'pictures=1', icon: Images },
    {
      name: tr('Ungesehene Favoriten'),
      query: 'favorite=1&unseen=1',
      icon: Heart,
    },
  ];
  let query = $derived.by(() => {
    const params = new URLSearchParams(page.url.searchParams);
    params.delete('page');
    params.sort();
    return params.toString();
  });
  let strip: HTMLDivElement;
  $effect(() => {
    if (saved.data && strip) {
      const active = strip.querySelector<HTMLElement>('.current');
      strip.scrollLeft = active?.offsetLeft ?? 0;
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
  <div class="strip" bind:this={strip}>
    {#each saved.data ?? [] as mix (mix.id)}
      <div class="mix" class:current={library && query === mix.query}>
        <a href={'/library?' + mix.query}>
          <Bookmark size={18} /><span title={mix.name}>{mix.name}</span>
        </a>
        {#if library}<button
            disabled={busy}
            aria-label={tr('Mix löschen') + ' ' + mix.name}
            onclick={() => update(mix)}
          >
            <Trash size={16} />
          </button>{/if}
      </div>
    {/each}
    {#each presets as preset}
      <div class="mix preset" class:current={library && query === preset.query}>
        <a href={'/library?' + preset.query}>
          <preset.icon size={18} />{preset.name}
        </a>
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
    gap: 10px;
    overflow-x: auto;
    scrollbar-width: thin;
    padding-block: 4px 8px;
    overflow-anchor: none;
  }
  .mix {
    flex: none;
    display: flex;
    align-items: center;
    border: 1px solid var(--line);
    border-radius: 15px;
    background: #1a1927;
  }
  .mix a {
    display: flex;
    align-items: center;
    gap: 10px;
    font-weight: 600;
    min-height: 52px;
    padding: 0 16px;
    font-size: 0.9rem;
  }
  .mix span {
    max-width: min(53vw, 250px);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mix :global(svg) {
    color: var(--violet);
  }
  .mix button {
    width: 44px;
    justify-content: center;
    border-left: 1px solid var(--line);
  }
  .mix button:hover :global(svg) {
    color: #ffa3b6;
  }
  .preset {
    background: linear-gradient(115deg, #352950, #1a1b29);
  }
  .preset + .preset {
    background: linear-gradient(115deg, #193c41, #181e2a);
  }
  .preset + .preset :global(svg) {
    color: #80e6d3;
  }
  .preset + .preset + .preset {
    background: linear-gradient(115deg, #47273d, #211c2b);
  }
  .preset + .preset + .preset :global(svg) {
    color: #ffa3c2;
  }
  .mix:is(:hover, .current) {
    border-color: var(--violet);
  }
</style>
