<script lang="ts">
  import { setSession } from '$lib/session';
  import { tr, initLanguage } from '$lib/i18n.svelte';
  import '../app.css';
  import { onMount } from 'svelte';
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import Profile from '$lib/Profile.svelte';
  import Shield from '@lucide/svelte/icons/shield';
  import House from '@lucide/svelte/icons/house';
  import Library from '@lucide/svelte/icons/library';
  import Users from '@lucide/svelte/icons/users';
  import Clapperboard from '@lucide/svelte/icons/clapperboard';
  import Images from '@lucide/svelte/icons/images';
  import Heart from '@lucide/svelte/icons/heart';
  import Settings from '@lucide/svelte/icons/settings';
  import PanelLeft from '@lucide/svelte/icons/panel-left';
  import LogOut from '@lucide/svelte/icons/log-out';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import Menu from '@lucide/svelte/icons/menu';
  import X from '@lucide/svelte/icons/x';
  import Eye from '@lucide/svelte/icons/eye';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import { api, post, ApiError, type User } from '$lib/catalog';
  import Button from '$lib/components/ui/button/button.svelte';
  import Search from '$lib/Search.svelte';
  let { children } = $props();
  setSession(() => user);
  let user = $state<User | null>(null),
    busy = $state(true),
    message = $state(''),
    username = $state(''),
    password = $state('');
  let code = $state('');
  let starting = $state(true);
  let preference = $state<boolean>();
  let windowWidth = $state(0);
  const slim = $derived(preference ?? windowWidth <= 1100);
  let menu = $state<HTMLDialogElement>(),
    reveal = $state(false);
  const links = $derived([
    { name: 'Home', href: '/', icon: House },
    { name: tr('Bibliothek'), href: '/library', icon: Library },
    { name: tr('Performer'), href: '/performers', icon: Users },
    { name: 'Studios', href: '/studios', icon: Clapperboard },
    { name: tr('Foto-Sets'), href: '/photos', icon: Images },
    { name: tr('Favoriten'), href: '/library?favorite=1', icon: Heart },
    { name: tr('Profil'), href: '/profile', icon: Shield },
    { name: 'Admin', href: '/admin', icon: Settings },
  ]);
  let visible = $derived(
    links.filter((l) => l.href != '/admin' || user?.role === 'admin'),
  );
  let active = $derived(
    page.url.searchParams.has('favorite')
      ? links[5].href
      : '/' + page.url.pathname.split('/')[1],
  );
  async function session(action: 'login' | 'logout' | 'me') {
    busy = true;
    message = '';
    try {
      if (action === 'logout') {
        await post('auth/logout', {});
        user = null;
        menu?.close();
        await goto('/', { replaceState: true });
      } else
        user =
          action === 'login'
            ? await post<User>('auth/login', { username, password, code })
            : await api<User>('auth/me');
    } catch (e) {
      if (action !== 'me' || !(e instanceof ApiError && e.status === 401))
        message = (e as Error).message;
    } finally {
      password = '';
      code = '';
      reveal = false;
      busy = false;
      initLanguage(user?.language);
      starting = false;
    }
  }
  onMount(() => {
    initLanguage();
    try {
      const compact = localStorage.getItem('compact');
      if (compact !== null) preference = compact === '1';
    } catch {
      // Use the responsive default if preferences cannot be stored.
    }
    void session('me');
    const expired = () => {
      user = null;
      message = tr('Deine Sitzung ist abgelaufen.');
    };
    window.addEventListener('sessionexpired', expired);
    return () => window.removeEventListener('sessionexpired', expired);
  });
</script>

<svelte:window bind:innerWidth={windowWidth} />
<svelte:head>
  <title
    >{links.find((l) => l.href === active)?.name ?? tr('Szene')} · Nocturne</title
  >
</svelte:head>
{#snippet brand()}
  <a href="/" class="brand" aria-label="Nocturne">
    <img src="/moon.svg" alt="" width="34" height="34" /><span>Nocturne</span>
  </a>
{/snippet}
{#snippet link(item: (typeof links)[number])}
  <a
    href={item.href}
    title={item.name}
    aria-label={item.name}
    aria-current={active === item.href ? 'page' : undefined}
    onclick={() => menu?.close()}
  >
    <item.icon size={20} /><span>{item.name}</span>
  </a>
{/snippet}
{#snippet logout()}
  <button
    class="signout"
    title={tr('Abmelden')}
    aria-label={tr('Abmelden')}
    onclick={() => session('logout')}
  >
    <LogOut size={18} /><span>{tr('Abmelden')}</span>
  </button>
{/snippet}
{#if starting}
  <main class="login" aria-busy="true">{@render brand()}</main>
{:else if !user}
  <main class="login">
    <form
      class="panel"
      onsubmit={(e) => {
        e.preventDefault();
        session('login');
      }}
    >
      {@render brand()}
      <h1>{tr('Willkommen zurück')}</h1>
      <p class="muted mb-7">{tr('Melde dich bei deiner Mediathek an.')}</p>
      <label>
        {tr('Benutzername')}<input
          autocomplete="username"
          required
          bind:value={username}
        />
      </label>
      <label>
        {tr('Passwort')}<input
          type={reveal ? 'text' : 'password'}
          autocomplete="current-password"
          required
          bind:value={password}
        />
      </label>
      <button
        type="button"
        class="eye"
        aria-label={tr('Passwort anzeigen')}
        aria-pressed={reveal}
        onclick={() => (reveal = !reveal)}
      >
        {#if reveal}<EyeOff />{:else}<Eye />{/if}
      </button>
      <label>
        {tr('2FA- oder Wiederherstellungscode')}<input
          placeholder={tr('Falls eingerichtet')}
          autocomplete="one-time-code"
          bind:value={code}
        />
      </label>
      {#if message}<p role="alert">{message}</p>{/if}
      <Button type="submit" class="primary w-full mt-2" disabled={busy}>
        {tr('Anmelden')}
        <ArrowRight size={18} />
      </Button>
    </form>
  </main>
{:else if user.enroll}
  <main class="max-w-2xl mx-auto p-6">
    <Profile required={true} />{@render logout()}
  </main>
{:else}
  <div class="shell" class:slim>
    <aside>
      {@render brand()}
      <nav>
        {#each visible as item}{@render link(item)}{/each}
      </nav>
      {@render logout()}
    </aside>
    <header class="top">
      <button
        class="icon collapse-btn"
        aria-expanded={!slim}
        aria-label={tr('Seitenleiste umschalten')}
        onclick={() => {
          preference = !slim;
          try {
            localStorage.setItem('compact', preference ? '1' : '0');
          } catch {
            // Keep the current layout in memory.
          }
        }}
      >
        <PanelLeft size={20} />
      </button>
      <a href="/" class="mobile-logo">
        <img src="/moon.svg" alt="Nocturne" width="32" height="32" />
      </a>
      <Search />
      <button
        class="avatar"
        title={user.username}
        aria-label={tr('Kontomenü')}
        onclick={() => menu?.showModal()}
      >
        {user.username[0].toUpperCase()}
      </button>
    </header>
    <main class="content">
      {#if message}<p role="alert">{message}</p>{/if}
      {#if page.url.pathname === '/admin' && user.role !== 'admin'}<p>
          {tr('Zugriff verweigert.')}
        </p>
      {:else}{@render children()}{/if}
    </main>
    <nav class="bottom">
      {#each [links[0], links[1], links[4], links[5]] as item}{@render link(
          item,
        )}{/each}
      <button
        class:current={links.some(
          (item, i) => ![0, 1, 4, 5].includes(i) && item.href === active,
        )}
        onclick={() => menu?.showModal()}
      >
        <Menu size={20} />{tr('Mehr')}
      </button>
    </nav>
    <dialog class="drawer" bind:this={menu}>
      <div class="row">
        <strong class="truncate">{user.username}</strong><button
          class="icon"
          aria-label={tr('Schließen')}
          onclick={() => menu?.close()}
        >
          <X />
        </button>
      </div>
      <nav>
        {#each visible as item}{@render link(item)}{/each}
      </nav>
      {@render logout()}
    </dialog>
  </div>
{/if}
