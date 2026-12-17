<script lang="ts">
  import { tr } from './i18n.svelte';
  import { time, resolution, type Scene } from './catalog';
  import Play from '@lucide/svelte/icons/play';
  import Info from '@lucide/svelte/icons/info';
  let { scene }: { scene: Scene } = $props();
  let failed = $state('');
  const details = $derived('/scenes/' + scene.id);
  const resume = $derived(details + '?t=' + scene.progress_seconds);
</script>

<article class="card spotlight">
  {#if scene.poster && failed !== scene.poster}
    <img
      alt=""
      src={scene.poster}
      loading="lazy"
      onerror={() => (failed = scene.poster ?? '')}
    />
  {/if}
  <div class="copy">
    <div class="meta">
      {#if scene.studio}<a href="/studios/{scene.studio.id}">
          {scene.studio.name}
        </a>{/if}
      {#if scene.height}<span>{resolution(scene.height)}</span>{/if}
    </div>
    <a class="title" title={scene.title} href={resume}>{scene.title}</a>
    <div class="position">
      <progress
        value={scene.progress_seconds}
        max={scene.duration_seconds}
        aria-label={tr('Fortschritt')}
      ></progress>
      <span>
        {time(scene.progress_seconds)} / {time(scene.duration_seconds)}
      </span>
    </div>
    <div class="flex gap-2">
      <a class="primary" href={resume}>
        <Play size={17} fill="currentColor" />{tr('Fortsetzen')}
      </a>
      <a class="soft" href={details}><Info size={17} />Details</a>
    </div>
  </div>
</article>

<style>
  .spotlight {
    position: relative;
    isolation: isolate;
    display: flex;
    align-items: center;
    min-height: clamp(300px, 30cqi, 400px);
    padding: 84px clamp(20px, 3cqi, 48px) clamp(26px, 3cqi, 48px);
    background: radial-gradient(ellipse at 85% 40%, #534289, #181629 68%);
  }
  img,
  .spotlight::before {
    position: absolute;
    inset: 0 0 0 auto;
    height: 100%;
    width: 68%;
    object-fit: cover;
    z-index: -2;
  }
  .spotlight::before {
    content: '';
    width: 100%;
    background:
      linear-gradient(
        90deg,
        #181629 2%,
        #181629 32%,
        #181629df 42%,
        transparent 80%
      ),
      linear-gradient(0deg, #0d0b1c88, transparent 65%);
    z-index: -1;
  }
  .copy {
    width: 52%;
    min-width: 0;
  }
  .meta,
  .position {
    display: flex;
    align-items: center;
    gap: 12px;
    color: #d4cfe4;
    font-size: 14px;
  }
  .meta a {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .meta span {
    font-size: 11px;
    letter-spacing: 0.04em;
    border: 1px solid #ffffff47;
    padding: 1px 6px;
    border-radius: 5px;
    font-weight: 650;
  }
  .title {
    display: -webkit-box;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    font-size: clamp(26px, 3.55cqi, 54px);
    font-weight: 740;
    line-height: 1.12;
    text-shadow: 0 2px 14px #0e0a1c80;
    letter-spacing: -0.04em;
    margin-top: 8px;
    overflow-wrap: anywhere;
  }
  .position {
    max-width: 390px;
    margin: 18px 0 24px;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  progress {
    margin: 0;
    height: 5px;
  }
  .soft,
  .primary {
    min-height: 46px;
    padding-inline: 20px;
  }
  .soft {
    background: #292737cc;
  }
  @container (max-width:680px) {
    .spotlight {
      padding: clamp(130px, 41cqi, 215px) 18px 18px;
      align-items: flex-end;
    }
    img {
      width: 100%;
      height: 85%;
      object-position: center 35%;
    }
    .spotlight::before {
      background: linear-gradient(
        0deg,
        #181629 18%,
        #151323f5 30%,
        #100e20b8 52%,
        transparent 85%
      );
    }
    .copy {
      width: 100%;
    }
    .title {
      font-size: clamp(22px, 6cqi, 30px);
    }
    .position {
      margin: 10px 0 14px;
    }
    .primary,
    .soft {
      padding-inline: 10px;
      gap: 6px;
    }
    .primary {
      flex: 1;
    }
    .meta {
      font-size: 13px;
    }
  }
  @media (max-height: 500px) and (orientation: landscape) {
    .spotlight {
      padding: 70px 20px 20px;
      min-height: 240px;
    }
    .spotlight::before {
      background: linear-gradient(90deg, #151328 5%, #151328df 45%, #15132828);
    }
    .title {
      font-size: 22px;
    }
    .position {
      margin: 10px 0;
    }
    .primary {
      flex: none;
    }
  }
</style>
