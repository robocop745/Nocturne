<script lang="ts">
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
  let user = $state<User | null>(null),
    busy = $state(true),
    message = $state(''),
    username = $state(''),
    password = $state('');
  let code = $state('');
  let starting = $state(true);
  let slim = $state(false),
    menu = $state<HTMLDialogElement>(),
    reveal = $state(false);
  const links = [
    { name: 'Home', href: '/', icon: House },
    { name: 'Bibliothek', href: '/library', icon: Library },
    { name: 'Performer', href: '/performers', icon: Users },
    { name: 'Studios', href: '/studios', icon: Clapperboard },
    { name: 'Foto-Sets', href: '/photos', icon: Images },
    { name: 'Favoriten', href: '/library?favorite=1', icon: Heart },
    { name: 'Profil', href: '/profile', icon: Shield },
    { name: 'Admin', href: '/admin', icon: Settings },
  ];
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
      starting = false;
    }
  }
  onMount(() => {
    slim = localStorage.getItem('compact') === '1';
    void session('me');
    const expired = () => {
      user = null;
      message = 'Deine Sitzung ist abgelaufen.';
    };
    window.addEventListener('sessionexpired', expired);
    return () => window.removeEventListener('sessionexpired', expired);
  });
</script>

<svelte:head>
  <title
    >{links.find((l) => l.href === active)?.name ?? 'Szene'} · Nocturne</title
  >
</svelte:head>
{#snippet brand()}
  <a href="/" class="brand">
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
    title="Abmelden"
    aria-label="Abmelden"
    onclick={() => session('logout')}
  >
    <LogOut size={18} /><span>Abmelden</span>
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
      <h1>Willkommen zurück</h1>
      <p class="muted mb-7">Melde dich bei deiner Mediathek an.</p>
      <label>
        Benutzername<input
          autocomplete="username"
          required
          bind:value={username}
        />
      </label>
      <label>
        Passwort<input
          type={reveal ? 'text' : 'password'}
          autocomplete="current-password"
          required
          bind:value={password}
        />
      </label>
      <button
        type="button"
        class="eye"
        aria-label="Passwort anzeigen"
        aria-pressed={reveal}
        onclick={() => (reveal = !reveal)}
      >
        {#if reveal}<EyeOff />{:else}<Eye />{/if}
      </button>
      <label>
        2FA- oder Wiederherstellungscode<input
          placeholder="Falls eingerichtet"
          autocomplete="one-time-code"
          bind:value={code}
        />
      </label>
      {#if message}<p role="alert">{message}</p>{/if}
      <Button type="submit" class="primary w-full mt-2" disabled={busy}>
        Anmelden <ArrowRight size={18} />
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
        aria-label="Seitenleiste umschalten"
        onclick={() => {
          slim = !slim;
          localStorage.setItem('compact', slim ? '1' : '0');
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
        aria-label="Kontomenü"
        onclick={() => menu?.showModal()}
      >
        {user.username[0].toUpperCase()}
      </button>
    </header>
    <main class="content">
      {#if message}<p role="alert">{message}</p>{/if}
      {#if page.url.pathname === '/admin' && user.role !== 'admin'}<p>
          Zugriff verweigert.
        </p>
      {:else}{@render children()}{/if}
    </main>
    <nav class="bottom">
      {#each [links[0], links[1], links[4], links[5]] as item}{@render link(
          item,
        )}{/each}
      <button onclick={() => menu?.showModal()}><Menu size={20} />Mehr</button>
    </nav>
    <dialog class="drawer" bind:this={menu}>
      <div class="row">
        <strong class="truncate">{user.username}</strong><button
          class="icon"
          aria-label="Schließen"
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
