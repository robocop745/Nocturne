<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import Heart from '@lucide/svelte/icons/heart';
  import Star from '@lucide/svelte/icons/star';
  import Plus from '@lucide/svelte/icons/plus';
  import Camera from '@lucide/svelte/icons/camera';
  import { onMount, tick } from 'svelte';
  import Player from './Player.svelte';
  import Gallery from './Gallery.svelte';
  import { post, type Detail, type Tag, time } from './catalog';
  let { scene, start, setId }: { scene: Detail; start: number; setId: number } =
    $props();
  let player: Player;
  let resumed = $state(false);
  let saving = $state(false),
    message = $state(''),
    tag = $state(''),
    favorite = $state(false),
    rating = $state(0),
    tags = $state<Tag[]>([]);
  const groups = {
    stashdb: tr('Inhalt'),
    whisparr: 'Whisparr',
    custom: tr('Meine Tags'),
  };
  onMount(async () => {
    favorite = scene.favorite;
    rating = scene.rating ?? 0;
    tags = scene.tags;
    await tick();
    if (setId) document.getElementById('set-' + setId)?.scrollIntoView();
  });
  async function update(
    data: { favorite: boolean } | { rating: number | null } | { name: string },
  ) {
    saving = true;
    message = '';
    try {
      if ('name' in data) {
        const added = await post<Tag>('scenes/' + scene.id + '/tags', data);
        if (!tags.some((x) => x.id === added.id)) tags.push(added);
        tag = '';
      } else {
        await post('scenes/' + scene.id + '/interaction', data);
        if ('favorite' in data) favorite = data.favorite;
        else rating = data.rating ?? 0;
      }
    } catch (e) {
      message = (e as Error).message;
    } finally {
      saving = false;
    }
  }
</script>

<Player bind:this={player} {scene} {start} />
{#if !resumed && !start && scene.progress_seconds > 0 && scene.progress_seconds < scene.duration_seconds}
  <div class="resume-strip">
    <button
      class="primary"
      onclick={() => {
        resumed = true;
        player.resume();
      }}
    >
      {tr('Fortsetzen ·')}
      {time(scene.progress_seconds)}
    </button>
    <progress
      aria-label={tr('Fortschritt')}
      value={scene.progress_seconds}
      max={scene.duration_seconds}
    ></progress>
  </div>
{/if}
<div class="row flex-wrap gap-3 mt-6">
  <h1 class="!mb-0">{scene.title}</h1>
  <div class="flex items-center">
    <button
      class="icon mr-3"
      aria-label={tr('Favorit')}
      aria-pressed={favorite}
      disabled={saving}
      onclick={() => update({ favorite: !favorite })}
    >
      <Heart
        color={favorite ? '#fa8caf' : 'currentColor'}
        fill={favorite ? '#fa8caf' : 'none'}
      />
    </button>
    {#each [1, 2, 3, 4, 5] as n}<button
        class="py-2 px-1"
        aria-label="{n} {tr('Sterne')}"
        aria-pressed={rating === n}
        disabled={saving}
        onclick={() => update({ rating: n === rating ? null : n })}
      >
        <Star
          size={20}
          color={n <= rating ? '#f5cb77' : '#888899'}
          fill={n <= rating ? '#f5cb77' : 'none'}
        />
      </button>{/each}
  </div>
</div>
<p class="muted mt-2 technical">
  {#if scene.studio}<a class="accent" href="/studios/{scene.studio.id}">
      {scene.studio.name}
    </a> ·
  {/if}{[
    scene.release_date,
    time(scene.duration_seconds),
    scene.width && scene.height ? scene.width + ' × ' + scene.height : null,
    scene.video_codec,
    scene.audio_codec,
  ]
    .filter(Boolean)
    .join(' · ')}
</p>
{#if scene.has_pictures}<a href="#gallery" class="soft mt-5">
    <Camera size={17} />{tr('Foto-Galerie (')}{scene.picture_count}
    {tr('Bilder)')}
  </a>{/if}
<div class="flex flex-wrap gap-5 my-7">
  {#each scene.performers as p}
    <a class="flex items-center gap-2" href="/performers/{p.id}">
      <span class="avatar">
        {#if p.image}<img
            class="object-cover size-full"
            src={p.image}
            alt=""
          />{:else}{p.name[0]}{/if}
      </span>{p.name}
    </a>
  {/each}
</div>
<section class="tag-groups">
  {#each Object.entries(groups) as [key, title]}
    {@const entries = tags.filter((t) => t.source === key)}
    {#if entries.length}
      <div class="mb-4">
        <strong>{title}</strong>
        <div class="pills">
          {#each entries as t}<a href="/library?tag={t.id}">{t.name}</a>{/each}
        </div>
      </div>
    {/if}
  {/each}
  {#if scene.can_tag}
    <form
      class="flex gap-2 max-w-sm"
      onsubmit={(e) => {
        e.preventDefault();
        if (tag.trim()) update({ name: tag.trim() });
      }}
    >
      <input
        aria-label={tr('Eigener Tag')}
        placeholder={tr('Eigener Tag')}
        bind:value={tag}
        maxlength="64"
        required
      />
      <button
        class="soft"
        aria-label={tr('Tag hinzufügen')}
        disabled={saving || !tag.trim()}
      >
        <Plus size={18} />
      </button>
    </form>
  {/if}
</section>
{#if message}<p role="alert">{message}</p>{/if}
{#if scene.has_pictures}
  <h2 class="mt-10" id="gallery">
    {tr('Foto-Galerie (')}{scene.picture_count}
    {tr('Bilder)')}
  </h2>
  {#each scene.sets as set}
    <section id="set-{set.id}" class="mt-6">
      <h3 class="mb-3">{set.title}</h3>
      <Gallery photos={set.pictures} />
    </section>
  {/each}
{/if}
