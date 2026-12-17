<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import Play from '@lucide/svelte/icons/play';
  import Pause from '@lucide/svelte/icons/pause';
  import Heart from '@lucide/svelte/icons/heart';
  import Star from '@lucide/svelte/icons/star';
  import Plus from '@lucide/svelte/icons/plus';
  import Camera from '@lucide/svelte/icons/camera';
  import { onMount, tick } from 'svelte';
  import LabelPicker from './LabelPicker.svelte';
  import { getSession } from './session';
  import Player from './Player.svelte';
  import Gallery from './Gallery.svelte';
  import { post, type Detail, type Tag, time } from './catalog';
  let { scene, start, setId }: { scene: Detail; start: number; setId: number } =
    $props();
  const session = getSession();
  let title = $state(''),
    description = $state('');
  async function saveMetadata() {
    saving = true;
    message = '';
    try {
      await post('admin/curate', { id: scene.id, title, description });
      location.reload();
    } catch (e) {
      message = (e as Error).message;
    } finally {
      saving = false;
    }
  }
  let player = $state<Player>();
  let resumed = $state(false),
    playing = $state(false);
  let canResume = $derived(
    !resumed &&
      !start &&
      scene.progress_seconds > 0 &&
      scene.progress_seconds < scene.duration_seconds,
  );
  function gallery() {
    document.getElementById('gallery')?.scrollIntoView();
  }
  let saving = $state(false),
    message = $state(''),
    tag = $state(''),
    favorite = $state(false),
    hovered = $state(0),
    rating = $state(0),
    tags = $state<Tag[]>([]);
  const groups = {
    stashdb: tr('Inhalt'),
    whisparr: 'Whisparr',
    local: tr('Gemeinsame Tags'),
    custom: tr('Meine Tags'),
  };
  onMount(async () => {
    title = scene.title;
    description = scene.description ?? '';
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

{#if !scene.photo_only}
  <Player
    bind:this={player}
    {scene}
    {start}
    bind:playing
    onStarted={() => (resumed = true)}
  />
  <div class="scene-actions" class:resume-strip={canResume}>
    <button
      class="primary"
      onclick={() => (canResume ? player?.resume() : player?.toggle())}
    >
      {#if playing}<Pause size={18} />Pause{:else}<Play
          size={18}
          fill="currentColor"
        />{canResume
          ? tr('Fortsetzen ·') + ' ' + time(scene.progress_seconds)
          : tr('Abspielen')}{/if}
    </button>
    {#if canResume}<progress
        aria-label={tr('Fortschritt')}
        value={scene.progress_seconds}
        max={scene.duration_seconds}
      ></progress>{/if}
    {#if scene.has_pictures}<button
        class="soft jump"
        aria-label={tr('Zur Galerie')}
        onclick={gallery}
      >
        <Camera size={19} />{scene.picture_count}
      </button>{/if}
  </div>
{/if}
<div class="row flex-wrap gap-3 mt-6">
  <h1 class="!mb-0">{scene.title}</h1>
  <div class="flex items-center rounded-2xl bg-white/4 px-2">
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
        class:preview={n <= hovered}
        onpointerenter={(e) => {
          if (e.pointerType === 'mouse') hovered = n;
        }}
        onpointerleave={() => (hovered = 0)}
        aria-label="{n} {tr('Sterne')}"
        aria-pressed={rating === n}
        disabled={saving}
        onclick={() => update({ rating: n === rating ? null : n })}
      >
        <Star
          size={20}
          color={n <= (hovered || rating) ? '#f5cb77' : '#888899'}
          fill={n <= (hovered || rating) ? '#f5cb77' : 'none'}
        />
      </button>{/each}
  </div>
</div>
{#if scene.manual}
  <p class="accent">{tr('Manuell identifiziert')}</p>
  {#if session()?.role === 'admin'}
    <details class="panel my-4">
      <summary class="cursor-pointer">{tr('Metadaten bearbeiten')}</summary>
      <form
        class="grid gap-3 mt-4"
        onsubmit={(e) => {
          e.preventDefault();
          saveMetadata();
        }}
      >
        <label>
          {tr('Anzeigename')}<input
            bind:value={title}
            maxlength="240"
            required
          />
        </label>
        <label>
          {tr('Beschreibung')}<textarea
            class="block border rounded-lg w-full p-3"
            bind:value={description}
            maxlength="2000"></textarea>
        </label>
        <button class="primary" disabled={saving || !title.trim()}>
          {tr('Speichern')}
        </button>
      </form>
    </details>
  {/if}
{/if}
{#if scene.description}<p
    class="mt-3 whitespace-pre-wrap break-words max-w-prose leading-relaxed text-zinc-300"
  >
    {scene.description}
  </p>{/if}
{#if !scene.photo_only}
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
{/if}
{#if scene.has_pictures}<button
    onclick={gallery}
    class="soft mt-5 desktop-gallery"
  >
    <Camera size={17} />{tr('Foto-Galerie (')}{scene.picture_count}
    {tr('Bilder)')}
  </button>{/if}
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
      class="flex items-center gap-2 min-w-0 max-w-sm"
      onsubmit={(e) => {
        e.preventDefault();
        if (tag.trim()) update({ name: tag.trim() });
      }}
    >
      <input
        class="min-w-0 h-11"
        aria-label={tr('Eigener Tag')}
        placeholder={tr('Eigener Tag')}
        bind:value={tag}
        maxlength="64"
        required
      />
      <button
        class="soft h-11"
        aria-label={tr('Tag hinzufügen')}
        disabled={saving || !tag.trim()}
      >
        <Plus size={18} />
      </button>
    </form>
    <LabelPicker scene={scene.id} {tags} change={(next) => (tags = next)} />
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
      {#each set.tags ?? [] as t}<a
          class="accent mr-3"
          href="/library?tag={t.id}"
        >
          {t.name}
        </a>{/each}
      {#if scene.can_tag}<LabelPicker
          scene={scene.id}
          set={set.id}
          tags={set.tags ?? []}
          change={(next) => (set.tags = next)}
        />{/if}
      <Gallery photos={set.pictures} />
    </section>
  {/each}
{/if}

<style>
  .preview :global(svg) {
    filter: drop-shadow(0 0 4px #f5cb7799);
  }
  .scene-actions:not(.resume-strip),
  .jump {
    display: none;
  }
  .scene-actions progress::-webkit-progress-value {
    background: var(--violet);
  }
  .scene-actions progress::-webkit-progress-bar {
    background: var(--line);
  }
  @media (max-width: 840px) {
    .scene-actions,
    .scene-actions:not(.resume-strip) {
      display: flex;
      align-items: center;
      gap: 10px;
      margin: 14px 0;
      max-width: none;
      flex-wrap: wrap;
    }
    .scene-actions button {
      min-height: 50px;
      min-width: 50px;
    }
    .scene-actions .primary {
      flex: 1;
      gap: 6px;
      min-width: 0;
      padding-inline: 8px;
    }
    .jump {
      display: inline-flex;
      gap: 8px;
    }
    .scene-actions progress {
      order: 3;
      flex-basis: 100%;
      margin: 0;
    }
    .desktop-gallery {
      display: none;
    }
    .row button {
      min-width: 44px;
      min-height: 44px;
    }
  }
</style>
