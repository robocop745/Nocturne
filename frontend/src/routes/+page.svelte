<script lang="ts">
  import Mixes from '$lib/Mixes.svelte';
  import { tr } from '$lib/i18n.svelte';
  import Carousel from '$lib/Carousel.svelte';
  import Continue from '$lib/Continue.svelte';
  import Rail from '$lib/Rail.svelte';
  import ScanLink from '$lib/ScanLink.svelte';
  import Status from '$lib/Status.svelte';
  import type { Home } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  import History from '@lucide/svelte/icons/history';
  import Film from '@lucide/svelte/icons/film';
  import Images from '@lucide/svelte/icons/images';
  import Heart from '@lucide/svelte/icons/heart';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';

  const home = resource<Home>(() => 'home');
  const rows = $derived([
    {
      key: 'resume',
      title: tr('Weiterschauen'),
      icon: History,
      hint: tr('Pausiere eine Szene, um hier weiterzuschauen.'),
    },
    {
      key: 'recent',
      title: tr('Zuletzt hinzugefügt'),
      icon: Film,
      href: '/library',
      hint: tr('Nach dem Scan erscheinen hier neue Szenen.'),
    },
    {
      key: 'sets',
      title: tr('Neue Foto-Sets'),
      icon: Images,
      href: '/photos',
      hint: tr('Der Scan findet Bilder im Ordner „Pictures“ neben dem Video.'),
    },
    {
      key: 'favorites',
      title: tr('Favoriten'),
      icon: Heart,
      href: '/library?favorite=1',
      hint: tr('Tippe auf das Herz einer Szene, um sie hier zu speichern.'),
    },
  ] as const);
  const empty = $derived(
    rows.filter((row) => home.data?.[row.key].length === 0),
  );
</script>

<h1 class="sr-only">Home</h1>
<Status source={home} />
{#if home.data}
  {#if home.data.resume.length}
    <Carousel kind="resume" count={home.data.resume.length}>
      {#snippet heading()}<h2>
          <History size={17} />{tr('Weiterschauen')}
        </h2>{/snippet}
      {#each home.data.resume as scene (scene.id)}<Continue {scene} />{/each}
    </Carousel>
  {/if}
  <Mixes />
  {#each rows.slice(1) as row}
    {@const items = home.data[row.key]}
    {#if items.length}
      <Rail
        title={row.title}
        {items}
        icon={row.icon}
        href={'href' in row ? row.href : undefined}
      />
    {/if}
  {/each}
  {#if empty.length}
    {#if !home.data.recent.length}
      <div class="setup">
        <p>{tr('Noch keine Szenen in deiner Bibliothek.')}</p>
        <ScanLink />
      </div>
    {/if}
    <div class="vacancies">
      {#each empty as row}
        <a href={row.key === 'resume' ? '/library' : row.href}>
          <span><row.icon size={23} /></span>
          <div>
            <h2>{row.title}</h2>
            <p>{row.hint}</p>
          </div>
          <ChevronRight size={18} />
        </a>
      {/each}
    </div>
    {#if home.data.recent.length}
      <div class="mt-4"><ScanLink /></div>
    {/if}
  {/if}
{/if}

<style>
  .vacancies {
    display: flex;
    flex-wrap: wrap;
    gap: 14px;
  }
  .vacancies a {
    flex: 1 1 max(22rem, 45%);
    display: flex;
    align-items: center;
    gap: clamp(12px, 1.3vw, 20px);
    padding: clamp(16px, 1.7vw, 28px);
    border-radius: 18px;
    background: linear-gradient(112deg, #1d1e2b, var(--panel));
    border: 1px solid var(--line);
    transition:
      background-color 0.2s,
      border-color 0.2s,
      color 0.2s;
  }
  .vacancies a:hover {
    border-color: #bca3ff66;
  }
  span {
    display: grid;
    place-items: center;
    flex: none;
    width: 46px;
    height: 46px;
    border-radius: 15px;
    color: var(--violet);
    background: var(--wash);
  }
  .vacancies a div {
    flex: 1;
  }
  h2 {
    font-size: clamp(1rem, 1.35vw, 1.24rem);
    letter-spacing: -0.02em;
  }
  p {
    color: #b3b5ca;
    font-size: 0.9rem;
    line-height: 1.55;
  }
  h2 + p {
    margin-top: 5px;
    max-width: 48ch;
  }
  .setup {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    margin-bottom: 16px;
    justify-content: space-between;
  }
  @media (max-width: 420px) {
    .vacancies a {
      padding: 14px;
    }
    span {
      width: 36px;
      height: 36px;
      border-radius: 12px;
    }
    p {
      font-size: 0.84rem;
    }
  }
</style>
