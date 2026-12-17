<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { goto, afterNavigate } from '$app/navigation';
  import { page } from '$app/state';
  import { MediaQuery } from 'svelte/reactivity';
  import Search from '@lucide/svelte/icons/search';
  import X from '@lucide/svelte/icons/x';
  import Film from '@lucide/svelte/icons/film';
  import User from '@lucide/svelte/icons/user';
  import Hash from '@lucide/svelte/icons/hash';
  import { resource } from './resource.svelte';
  import type { Suggestions } from './catalog';
  import { onDestroy, onMount } from 'svelte';
  const narrow = new MediaQuery('(max-width: 400px)');
  let term = $state(''),
    open = $state(false),
    input: HTMLInputElement;
  let timer: ReturnType<typeof setTimeout>;
  const suggestions = resource<Suggestions>(
    () =>
      open && term.trim() ? 'suggest?q=' + encodeURIComponent(term.trim()) : '',
    140,
  );
  onMount(() => {
    term = page.url.searchParams.get('q') ?? '';
  });
  afterNavigate(() => {
    clearTimeout(timer);
    term = page.url.searchParams.get('q') ?? '';
    open = false;
  });
  onDestroy(() => clearTimeout(timer));
  function search(instant = false) {
    clearTimeout(timer);
    if (!instant) {
      open = false;
      input.blur();
    }
    const query = new URLSearchParams(
      page.url.pathname === '/library' ? page.url.search : '',
    );
    if (term.trim()) query.set('q', term.trim());
    else query.delete('q');
    query.delete('page');
    goto('/library?' + query, {
      keepFocus: instant,
      noScroll: instant,
      replaceState: instant,
    });
  }
  function typing() {
    open = true;
    clearTimeout(timer);
    if (page.url.pathname === '/library')
      timer = setTimeout(() => search(true), 280);
  }
</script>

<svelte:window
  onkeydown={(e) => {
    if (
      e.key !== '/' ||
      e.ctrlKey ||
      e.metaKey ||
      e.altKey ||
      e.defaultPrevented ||
      document.querySelector('dialog[open], :fullscreen') ||
      (e.target instanceof Element &&
        e.target.closest('input, textarea, select, [contenteditable]'))
    )
      return;
    e.preventDefault();
    input.focus();
    input.select();
  }}
/>
<form
  class="search"
  role="search"
  onsubmit={(e) => {
    e.preventDefault();
    search();
  }}
  onfocusout={(e) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node)) open = false;
  }}
>
  <Search size={19} />
  <input
    onkeydown={(e) => {
      if (e.key === 'Escape') open = false;
    }}
    aria-keyshortcuts="/"
    aria-label={tr('Suche')}
    bind:this={input}
    autocomplete="off"
    placeholder={narrow.current ? tr('Suche') : tr('Szenen, Performer, Tags …')}
    bind:value={term}
    onfocus={() => (open = true)}
    oninput={typing}
  />
  {#if !term}<kbd aria-hidden="true">/</kbd>{:else}<button
      type="button"
      aria-label={tr('Leeren')}
      onclick={() => {
        term = '';
        input.focus();
        typing();
      }}
    >
      <X size={16} />
    </button>{/if}
  {#if open && term.trim()}
    <div class="suggest panel">
      {#if suggestions.data && !suggestions.loading}
        {#each suggestions.data.scenes.slice(0, 4) as item}<a
            href="/scenes/{item.id}"
          >
            <Film />{item.title}
          </a>{/each}
        {#each suggestions.data.performers.slice(0, 3) as item}<a
            href="/performers/{item.id}"
          >
            <User />{item.name}
          </a>{/each}
        {#each suggestions.data.tags.slice(0, 3) as item}<a
            href="/library?tag={item.id}"
          >
            <Hash />{item.name}
          </a>{/each}
      {/if}
      <button><Search />{tr('In der Bibliothek suchen')}</button>
    </div>
  {/if}
</form>
