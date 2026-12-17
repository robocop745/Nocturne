<script lang="ts">
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import { getSession } from '$lib/session';
  import { matchesTag } from '$lib/tagSearch';
  import { MediaQuery } from 'svelte/reactivity';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Mixes from '$lib/Mixes.svelte';
  import { tr } from '$lib/i18n.svelte';
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import X from '@lucide/svelte/icons/x';
  import Plus from '@lucide/svelte/icons/plus';
  import Minus from '@lucide/svelte/icons/minus';
  import Check from '@lucide/svelte/icons/check';
  import Camera from '@lucide/svelte/icons/camera';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import Heart from '@lucide/svelte/icons/heart';
  import Density from '$lib/Density.svelte';
  import Card from '$lib/Card.svelte';
  import Status from '$lib/Status.svelte';
  import { resource } from '$lib/resource.svelte';
  import type { Results } from '$lib/catalog';
  let compact = $state(false);
  const mobile = new MediaQuery('(max-width: 840px)');
  const groups = [
    { field: 'tags', key: 'tag', title: 'Tags' },
    { field: 'performers', key: 'performer', title: tr('Performer') },
    { field: 'studios', key: 'studio', title: 'Studios' },
    { field: 'resolutions', key: 'height', title: tr('Auflösung') },
  ] as const;
  const storageKey = 'library.facets.' + getSession()()?.username;
  const initialLimit = 6;
  let panelHeight = $state(0);
  let viewportHeight = $state(0);
  let expanded = $state<Record<string, boolean>>({ tag: true });
  try {
    const saved = JSON.parse(sessionStorage.getItem(storageKey) ?? '{}');
    for (const { key } of groups)
      if (typeof saved?.[key] === 'boolean') expanded[key] = saved[key];
  } catch {
    // Storage may be unavailable.
  }
  function toggleGroup(key: string) {
    expanded[key] = !expanded[key];
    try {
      sessionStorage.setItem(storageKey, JSON.stringify(expanded));
    } catch {
      // Keep the selection in memory.
    }
  }
  const quick = [
    { key: 'manual', name: tr('Manuell identifiziert'), icon: Pencil },
    { key: 'pictures', name: tr('Nur mit Foto-Set'), icon: Camera },
    { key: 'unseen', name: tr('Ungesehen'), icon: EyeOff },
    { key: 'favorite', name: tr('Favoriten'), icon: Heart },
  ];
  let terms = $state<Record<string, string>>({}),
    limits = $state<Record<string, number>>({});
  let options = $derived.by(() =>
    Object.fromEntries(
      groups.map((g) => [
        g.field,
        (result.data?.facets[g.field] ?? []).filter((o) =>
          g.key === 'tag'
            ? matchesTag(o.name, terms[g.key] ?? '')
            : o.name.toLowerCase().includes((terms[g.key] ?? '').toLowerCase()),
        ),
      ]),
    ),
  );
  let drawer: HTMLDialogElement;
  let params = $derived(page.url.searchParams);
  let number = $derived(Math.max(1, Number(params.get('page')) || 1));
  const result = resource<Results>(() => 'search?' + params.toString());
  let active = $derived(
    Array.from(params.keys()).filter(
      (k) => !['page', 'q', 'tag_mode', 'performer_mode'].includes(k),
    ).length,
  );
  function change(update: (p: URLSearchParams) => void) {
    const next = new URL(page.url);
    next.searchParams.delete('page');
    update(next.searchParams);
    goto(next, { noScroll: true, keepFocus: true });
  }
  function selected(key: string, id: string) {
    return params.getAll(key).includes(id)
      ? 1
      : key === 'tag' && params.getAll('exclude').includes(id)
        ? -1
        : 0;
  }
  function toggle(key: string, id: string) {
    const state = selected(key, id);
    change((p) => {
      if (state === 1) {
        p.delete(key, id);
        if (key === 'tag') p.append('exclude', id);
      } else if (state === -1) p.delete('exclude', id);
      else p.append(key, id);
    });
  }
  const selections = $derived(
    Array.from(params.entries()).flatMap(([key, id]) => {
      const group = groups.find(
        (g) => g.key === (key === 'exclude' ? 'tag' : key),
      );
      if (!group) return [];
      const option = result.data?.facets[group.field]?.find(
        (entry) => String(entry.id) === id,
      );
      return [{ key, id, label: option?.name ?? group.title + ' ' + id }];
    }),
  );
  function reset() {
    change((p) => {
      for (const key of [...p.keys()]) if (key !== 'q') p.delete(key);
    });
  }
  function jump(n: number) {
    const url = new URL(page.url);
    url.searchParams.set('page', String(n));
    goto(url);
  }
</script>

<svelte:window bind:innerHeight={viewportHeight} />

{#snippet filters()}
  <div class="row">
    <strong>{tr('Filter')} {active || ''}</strong><button
      class="accent text-sm"
      onclick={reset}
    >
      {tr('Zurücksetzen')}
    </button>
  </div>
  {#each groups as group}
    {@const mode = group.key + '_mode'}
    {@const count =
      params.getAll(group.key).length +
      (group.key === 'tag' ? params.getAll('exclude').length : 0)}
    <section class="facet">
      <div class="row">
        <button
          class="facet-toggle flex items-center gap-2 font-bold grow"
          aria-expanded={!!expanded[group.key]}
          aria-label={group.title}
          onclick={() => toggleGroup(group.key)}
        >
          <ChevronDown size={16} />
          {group.title}
          {#if count}<span class="accent">{count}</span>{/if}
        </button>
        {#if expanded[group.key] && (group.key === 'tag' || group.key === 'performer')}
          <div
            class="segmented"
            role="group"
            aria-label={group.title + ' ' + tr('verknüpfen')}
          >
            {#each ['AND', 'OR'] as value}<button
                aria-pressed={(params.get(mode) ?? 'AND') === value}
                onclick={() => change((p) => p.set(mode, value))}
              >
                {value}
              </button>{/each}
          </div>
        {/if}
      </div>
      {#if expanded[group.key]}
        {#if group.key === 'tag'}<p class="muted text-xs my-2">
            {tr('+ Einschließen · − Ausschließen · Neutral')}
          </p>{/if}
        {#if group.key === 'tag' || (result.data?.facets[group.field]?.length ?? 0) > initialLimit}
          <input
            type="search"
            aria-label={group.title + ' · ' + tr('Namen filtern')}
            placeholder={tr('Namen filtern …')}
            bind:value={terms[group.key]}
          />
        {/if}
        <div class="options">
          {#each options[group.field].slice(0, limits[group.key] ?? initialLimit) as option}
            {@const id = String(option.id)}
            {@const state = selected(group.key, id)}
            <button
              class:yes={state === 1}
              class:no={state === -1}
              aria-label={option.name +
                ' ' +
                (state === 1
                  ? tr('eingeschlossen')
                  : state === -1
                    ? tr('ausgeschlossen')
                    : 'neutral')}
              onclick={() => toggle(group.key, id)}
            >
              <span class="box">
                {#if state === 1}{#if group.key === 'tag'}<Plus
                      size={14}
                    />{:else}<Check
                      size={14}
                    />{/if}{:else if state === -1}<Minus size={14} />{/if}
              </span>
              {option.name}{#if option.source === 'local'}
                · {tr('Gemeinsam')}{:else if option.source === 'custom'}
                · {tr('Privat')}{/if}<small>{option.count ?? 0}</small>
            </button>
          {/each}
          {#if options[group.field].length > (limits[group.key] ?? initialLimit)}
            <button
              onclick={() =>
                (limits[group.key] = (limits[group.key] ?? initialLimit) + 30)}
            >
              {tr('Mehr anzeigen')}
            </button>
          {/if}
        </div>
      {/if}
    </section>
  {/each}
{/snippet}
<div class="row mb-5 library-title">
  <h1 class="!mb-0">
    {params.has('favorite') ? tr('Favoriten') : tr('Bibliothek')}
  </h1>
  <div class="flex items-center gap-3">
    {#if !mobile.current}{@render manageTags()}{/if}
    <button class="soft filter-launch" onclick={() => drawer.showModal()}>
      <SlidersHorizontal size={17} />{tr('Filter')}
      {active || ''}
    </button>
  </div>
</div>
{#snippet manageTags()}
  <a class="accent inline-flex items-center min-h-11 text-sm" href="/tags">
    {tr('Tags verwalten')} →
  </a>
{/snippet}
{#snippet metadata()}
  <select
    class:accent={params.has('missing')}
    aria-label={tr('Metadaten prüfen')}
    value={params.get('missing') ?? ''}
    onchange={(e) => {
      const value = e.currentTarget.value;
      change((p) => (value ? p.set('missing', value) : p.delete('missing')));
    }}
  >
    <option value="">{tr('Metadaten prüfen')}</option>
    <option value="performers">{tr('Ohne Performer')}</option>
    <option value="tags">{tr('Ohne Inhalts- und System-Tags')}</option>
    <option value="thumbnail">{tr('Ohne Vorschaubild')}</option>
    <option value="trickplay">{tr('Ohne Trickplay')}</option>
  </select>
{/snippet}
<div class="quick-strip" role="group" aria-label={tr('Schnellfilter')}>
  {#each quick as q}
    <button
      class="soft"
      aria-pressed={params.has(q.key)}
      onclick={() =>
        change((p) => (p.has(q.key) ? p.delete(q.key) : p.set(q.key, '1')))}
    >
      <q.icon size={16} />
      {#if q.key === 'manual' || q.key === 'pictures'}
        <span class="long">{q.name}</span>
        <span class="short">
          {q.key === 'manual' ? tr('Manuell') : tr('Mit Fotos')}
        </span>
      {:else}{q.name}{/if}
    </button>
  {/each}
  {#if !mobile.current}{@render metadata()}{/if}
</div>
<Mixes library />
{#if selections.length}
  <div class="selections">
    {#each selections as choice}
      <button
        class="soft"
        class:excluded={choice.key === 'exclude'}
        aria-label={tr('Filter entfernen') +
          ' · ' +
          (choice.key === 'exclude' ? tr('ausgeschlossen') + ' ' : '') +
          choice.label}
        onclick={() => change((p) => p.delete(choice.key, choice.id))}
      >
        {#if choice.key === 'exclude'}<Minus size={15} />{/if}
        {choice.label}<X size={15} />
      </button>
    {/each}
  </div>
{/if}
<div class="results">
  <div
    class="panel filter-panel"
    bind:offsetHeight={panelHeight}
    class:fits={panelHeight + 112 <= viewportHeight}
  >
    {@render filters()}
  </div>
  <div class="min-w-0" aria-busy={result.loading}>
    {#if result.data}
      <div class="row mb-3">
        <p class="muted break-words min-w-0" aria-live="polite">
          <strong class="text-white">
            {result.data.total.toLocaleString(tr('de-DE'))}
          </strong>
          {tr('Treffer')}
          {params.get('q') ? tr('für „') + params.get('q') + '“' : ''}
        </p>
        <Density bind:compact />
      </div>
      <div class="cards" class:compact class:opacity-60={result.loading}>
        {#each result.data.scenes as item}<Card {item} />{/each}
      </div>
      {#if !result.data.scenes.length}<div class="empty">
          {tr('Keine passenden Szenen')}<button class="soft" onclick={reset}>
            {tr('Filter löschen')}
          </button>
        </div>{/if}
      {#if number > 1 || result.data.total > 36}
        <div class="flex justify-center items-center flex-wrap gap-3 mt-6">
          {#if number > 1}<button class="soft" onclick={() => jump(number - 1)}>
              {tr('Zurück')}
            </button>{/if}
          <span class="muted text-sm">
            {number} / {Math.max(number, Math.ceil(result.data.total / 36))}
          </span>
          {#if number * 36 < result.data.total}<button
              class="soft"
              onclick={() => jump(number + 1)}
            >
              {tr('Weiter')}
            </button>{/if}
        </div>{/if}
    {:else}<Status source={result} />{/if}
  </div>
</div>
<dialog class="drawer" bind:this={drawer}>
  <div class="flex justify-end">
    <button
      class="icon"
      aria-label={tr('Schließen')}
      onclick={() => drawer.close()}
    >
      <X />
    </button>
  </div>
  {@render filters()}
  {#if mobile.current}<div class="compact-tools">
      {@render metadata()}{@render manageTags()}
    </div>{/if}
  <button class="primary sticky bottom-0 w-full" onclick={() => drawer.close()}>
    {result.data?.total ?? 0}
    {tr('Treffer anzeigen')}
  </button>
</dialog>

<style>
  .short,
  .compact-tools {
    display: none;
  }
  .quick-strip {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    margin-bottom: 10px;
  }
  .quick-strip :is(button, select) {
    min-height: 42px;
    flex: none;
    border-radius: 28px;
    white-space: nowrap;
    font-size: 14px;
  }
  .quick-strip select {
    margin-left: auto;
    width: auto;
    max-width: min(240px, 72vw);
    text-overflow: ellipsis;
    field-sizing: content;
    padding-inline: 14px;
  }
  .quick-strip select.accent {
    background: var(--wash);
    border-color: var(--violet);
  }
  .drawer .segmented button,
  .drawer .row button,
  .filter-launch {
    min-height: 44px;
    min-width: 44px;
  }
  .selections {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-bottom: 16px;
  }
  .selections button {
    max-width: 100%;
    overflow-wrap: anywhere;
    min-height: 38px;
    border-radius: 24px;
    padding: 7px 12px;
    background: var(--wash);
    color: #e1d5ff;
  }
  .selections .excluded {
    background: #ff89ad1c;
    color: #ffabc4;
  }
  .selections button:hover {
    border-color: currentColor;
  }
  @media (max-width: 1200px) {
    .long {
      display: none;
    }
    .short {
      display: inline;
    }
  }
  @media (max-width: 840px) {
    .library-title {
      margin-bottom: 14px;
    }
    .library-title h1 {
      font-size: clamp(1.5rem, 6.6vw, 1.9rem);
    }
    .quick-strip {
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
      padding: 0;
      overflow: visible;
      margin-bottom: 12px;
    }

    .quick-strip button.soft {
      min-height: 44px;
      padding: 8px;
      font-size: 0.83rem;
      gap: 7px;
    }

    @media (max-width: 619px) {
      .quick-strip {
        gap: 4px;
      }
      .quick-strip button.soft {
        flex-direction: column;
        border-radius: 12px;
        padding: 9px 0;
        gap: 5px;
        font-size: clamp(0.65rem, 3vw, 0.8rem);
      }
    }
    .compact-tools {
      display: grid;
      margin-top: 16px;
    }
    .compact-tools select {
      max-width: 100%;
    }
  }
</style>
