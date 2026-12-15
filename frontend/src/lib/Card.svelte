<script lang="ts">
  import { tr } from './i18n.svelte';
  import Camera from '@lucide/svelte/icons/camera';
  import Play from '@lucide/svelte/icons/play';
  import Film from '@lucide/svelte/icons/film';
  import Heart from '@lucide/svelte/icons/heart';
  import { time, resolution, type Scene, type PhotoSet } from './catalog';
  let { item, resume = false }: { item: Scene | PhotoSet; resume?: boolean } =
    $props();
  let scene = $derived('scene_id' in item ? null : item);
  let image = $derived('cover' in item ? item.cover : scene?.poster);
  let failed = $state<string>();
  let href = $derived(
    'scene_id' in item
      ? '/scenes/' + item.scene_id + '?set=' + item.id
      : '/scenes/' + item.id + (resume ? '?t=' + item.progress_seconds : ''),
  );
</script>

<article class="card">
  <a {href} class="block">
    <div class="poster">
      {#if image && failed !== image}
        <img
          loading="lazy"
          src={image}
          onerror={() => (failed = image)}
          alt=""
        />
      {:else}<Film size={34} />{/if}
      <div class="shade"></div>
      <div class="marks">
        {#if scene?.manual}<span>{tr('Manuell')}</span>{/if}
        {#if scene?.height}<span>{resolution(scene.height)}</span>{/if}
        {#if scene?.has_pictures || 'count' in item}<span>
            <Camera size={13} />{'count' in item
              ? item.count
              : scene?.picture_count}
          </span>{/if}
        {#if scene?.favorite}<Heart
            size={16}
            fill="#fc88af"
            color="#fc88af"
          />{/if}
      </div>
      {#if scene && !scene.photo_only}
        <span class="duration">{time(scene.duration_seconds)}</span>
        <div class="play"><Play size={22} fill="currentColor" /></div>
        {#if resume}<span class="resume-time">
            {time(scene.progress_seconds)}
          </span>{/if}
        {#if scene.progress_seconds > 0 && scene.duration_seconds > 0}<div
            class="progress"
          >
            <div
              style:width={Math.min(
                100,
                (100 * scene.progress_seconds) / scene.duration_seconds,
              ) + '%'}
            ></div>
          </div>{/if}
      {/if}
    </div>
    <h3 title={item.title}>{item.title}</h3>
  </a>
  {#if scene?.studio}<a class="muted text-sm" href="/studios/{scene.studio.id}">
      {scene.studio.name}
    </a>{/if}
  {#if scene?.performers.length}
    <div class="pills">
      {#each scene.performers as p}<a href="/performers/{p.id}">
          {p.name}
        </a>{/each}
    </div>
  {/if}
</article>
