<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
  import { onMount } from 'svelte';
  import Play from '@lucide/svelte/icons/play';
  import Pause from '@lucide/svelte/icons/pause';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import Maximize from '@lucide/svelte/icons/maximize';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import type Hls from 'hls.js';
  import {
    ApiError,
    api,
    post,
    time,
    type Stream,
    type Detail,
  } from './catalog';
  import { cues, type Cue } from './trickplay';
  let {
    scene,
    start,
    playing = $bindable(false),
    onStarted,
  }: {
    scene: Detail;
    start: number;
    playing?: boolean;
    onStarted: () => void;
  } = $props();
  let video: HTMLVideoElement, frame: HTMLDivElement;
  let engine: Hls | undefined, request: AbortController | undefined;
  let client = '';
  let encoder = $state<Stream['encoder']>();
  let quality = $state('original'),
    mode = $state<Stream['mode']>(),
    offset = 0;
  let current = $state(0),
    duration = $state(0),
    muted = $state(false),
    volume = $state(1),
    adjustable = $state(false),
    loading = $state(false),
    failure = $state(''),
    saveError = $state('');
  let preview = $state<number | null>(null),
    dragging = $state(false),
    sprites = $state<Cue[]>([]);
  let cue = $derived(
    preview === null
      ? undefined
      : sprites.find((c) => c.start <= preview! && c.end > preview!),
  );
  let feedback = $state(0),
    lastTap = 0,
    lastSide = 0,
    pinch = 0;
  let tapTimer: ReturnType<typeof setTimeout>,
    feedbackTimer: ReturnType<typeof setTimeout>;
  let hidden = $state(false),
    hideTimer: ReturnType<typeof setTimeout>;
  let finished = false,
    hasPlayed = false;
  let pending = Promise.resolve();
  // Playback can end before the server acknowledges it. Reuse the same
  // random completion ID even when only the response was lost (also on HTTP LANs).
  let unconfirmed = '';
  let savingEnd = false;
  function save(ended = false) {
    if (!hasPlayed || !Number.isFinite(current)) return;
    if (finished && (!unconfirmed || savingEnd)) return;
    if (ended && !finished) {
      finished = true;
      unconfirmed = Array.from(
        crypto.getRandomValues(new Uint8Array(16)),
        (value) => value.toString(16).padStart(2, '0'),
      ).join('');
    }
    const key = finished ? unconfirmed : '';
    if (key) savingEnd = true;
    const body = {
      progress_seconds: key ? duration : current,
      ended: !!key,
      playback_id: key || undefined,
    };
    const path = 'scenes/' + scene.id + '/interaction';
    pending = pending.then(async () => {
      try {
        for (let attempt = 0; ; attempt++) {
          try {
            await post(path, body, true);
            saveError = '';
            if (key && unconfirmed === key) unconfirmed = '';
            return;
          } catch (error) {
            if (
              !key ||
              attempt >= 3 ||
              (error instanceof ApiError &&
                error.status < 500 &&
                error.status !== 429)
            )
              throw error;
            await new Promise((resolve) =>
              setTimeout(resolve, 300 * 2 ** attempt),
            );
          }
        }
      } catch {
        saveError = tr('Fortschritt konnte nicht gespeichert werden.');
      } finally {
        if (key && (!unconfirmed || unconfirmed === key)) savingEnd = false;
      }
    });
  }
  let lastVolume = 1;
  let silent = $derived(muted || volume === 0);
  let percent = $derived(silent ? 0 : Math.round(volume * 100));

  function restoreSound() {
    // Some mobile browsers reserve volume control for the device buttons.
    try {
      const probe = document.createElement('video');
      probe.volume = 0.5;
      adjustable = probe.volume === 0.5;
    } catch {
      adjustable = false;
    }
    try {
      const saved = JSON.parse(
        sessionStorage.getItem('nocturne.sound') ?? 'null',
      );
      if (
        adjustable &&
        typeof saved?.volume === 'number' &&
        saved.volume > 0 &&
        saved.volume <= 1
      )
        volume = lastVolume = saved.volume;
      muted = saved?.muted === true;
    } catch {
      // Playback is independent of browser storage permissions.
    }
  }

  function setSound(level: number, mute: boolean) {
    if (level > 0) lastVolume = level;
    volume = level;
    muted = mute;
    wake();
    try {
      sessionStorage.setItem(
        'nocturne.sound',
        JSON.stringify({ volume: lastVolume, muted }),
      );
    } catch {
      // Keep the current setting in memory when storage is disabled.
    }
  }

  function toggleMute() {
    setSound(volume || lastVolume, !silent);
  }

  function wake() {
    hidden = false;
    clearTimeout(hideTimer);
    hideTimer = setTimeout(() => {
      if (playing && !dragging && !frame.querySelector('.volume:active'))
        hidden = true;
    }, 3200);
  }
  export function toggle() {
    if (loading) return;
    if (!request) {
      void load(current, true);
      return;
    }
    if (!video.paused) {
      video.pause();
      return;
    }
    if (finished) {
      void load(0, true);
      return;
    }
    video.play().catch(() => {
      playing = false;
    });
  }
  function position(value: number) {
    return Math.max(0, Math.min(value, duration));
  }
  let disableHEVC = false,
    resumePlayback = false;
  let codec = $state<Stream['codec']>(),
    output = $state('');
  async function load(at: number, autoplay: boolean) {
    request?.abort();
    codec = undefined;
    resumePlayback = autoplay;
    const controller = (request = new AbortController());
    const { signal } = controller;
    loading = true;
    failure = '';
    finished = false;
    current = at;
    engine?.destroy();
    engine = undefined;
    video.pause();
    video.removeAttribute('src');
    video.load();
    try {
      const native = !!video.canPlayType('application/vnd.apple.mpegurl');
      const apple =
        /iPhone|iPad|iPod/.test(navigator.userAgent) ||
        (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1) ||
        (/Safari/.test(navigator.userAgent) &&
          !/Chrome|Chromium|Android/.test(navigator.userAgent));
      const stream = await api<Stream>(
        'scenes/' +
          scene.id +
          '/playback?quality=' +
          quality +
          '&offset_seconds=' +
          at.toFixed(3) +
          '&client=' +
          client +
          (matchMedia('(pointer:coarse)').matches ? '&mobile=1' : '') +
          (!disableHEVC &&
          apple &&
          video.canPlayType('application/vnd.apple.mpegurl') &&
          video.canPlayType('video/mp4; codecs="hvc1.1.6.L93.B0"')
            ? '&hevc=1'
            : ''),
        { signal },
      );
      if (signal.aborted) return;
      offset = stream.offset_seconds;
      mode = stream.mode;
      encoder = stream.encoder;
      codec = stream.codec;
      output =
        stream.quality && stream.quality !== 'original'
          ? stream.quality + 'p'
          : '';
      const url = new URL(stream.url, location.origin);
      if (
        url.origin !== location.origin ||
        !url.pathname.startsWith('/api/media/')
      )
        throw new Error(tr('Ungültige Medienadresse.'));
      video.addEventListener(
        'loadedmetadata',
        () => {
          if (!duration && Number.isFinite(video.duration))
            duration = video.duration + offset;
          video.currentTime = Math.max(0, at - offset);
          loading = false;
          if (autoplay)
            void video.play().catch(() => {
              playing = false;
            });
        },
        { once: true, signal },
      );
      // Chromium may advertise native HLS but reject a growing fMP4 event playlist.
      if (mode === 'direct' || (apple && native)) {
        video.src = url.href;
      } else {
        const { default: Hls } = await import('hls.js');
        if (signal.aborted) return;
        if (!Hls.isSupported()) {
          if (native) {
            video.src = url.href;
            return;
          }
          throw new Error(tr('HLS wird von diesem Browser nicht unterstützt.'));
        }
        engine = new Hls({ startPosition: Math.max(0, at - offset) });
        engine.on(Hls.Events.ERROR, (_, data) => {
          if (data.fatal && !signal.aborted) {
            console.warn('HLS', data.type, data.details, data.response?.code);
            if (codec === 'hevc' && !disableHEVC) {
              disableHEVC = true;
              void load(current, autoplay);
              return;
            }
            failure = tr('Stream unterbrochen.') + ' (' + data.details + ')';
            loading = false;
          }
        });
        engine.loadSource(url.href);
        engine.attachMedia(video);
      }
    } catch (e) {
      if (!signal.aborted) {
        loading = false;
        failure =
          e instanceof ApiError && e.status === 429
            ? tr('Transcode-Limit erreicht. Beende eine andere Wiedergabe.')
            : (e as Error).message;
      }
    }
  }
  function seek(value: number) {
    const next = position(value);
    if (!request) {
      video.currentTime = next;
      current = next;
      return;
    }
    const local = next - offset;
    if (local >= 0 && !finished && !failure && !loading) {
      // HLS ranges use the current stream's clock, not the scene's clock.
      const buffered = video.buffered;
      let available = mode === 'direct';
      for (let i = 0; i < buffered.length && !available; i++) {
        available = local >= buffered.start(i) && local < buffered.end(i);
      }
      if (available) {
        video.currentTime = local;
        current = next;
        return;
      }
    }
    void load(next, loading ? resumePlayback : playing);
  }
  function skip(by: number) {
    if (loading) return;
    seek(current + by);
    feedback = by;
    clearTimeout(feedbackTimer);
    feedbackTimer = setTimeout(() => (feedback = 0), 500);
  }
  async function fullscreen() {
    const native = video as HTMLVideoElement & {
      webkitEnterFullscreen?: () => void;
    };
    if (document.fullscreenElement) await document.exitFullscreen();
    else if (frame.requestFullscreen) await frame.requestFullscreen();
    else native.webkitEnterFullscreen?.();
  }
  function shortcut(e: KeyboardEvent) {
    const target = e.target;
    if (
      !(target instanceof Element) ||
      e.metaKey ||
      e.ctrlKey ||
      e.altKey ||
      document.querySelector('dialog[open]')
    )
      return;
    if (target.matches('.volume')) {
      if (e.key.startsWith('Arrow')) return;
    } else if (target.closest('input,textarea,select,[contenteditable]')) {
      return;
    }
    if (e.key === ' ' && target.closest('button')) return;
    switch (e.key.toLowerCase()) {
      case ' ':
      case 'k':
        toggle();
        break;
      case 'j':
      case 'arrowleft':
        skip(-10);
        break;
      case 'l':
      case 'arrowright':
        skip(10);
        break;
      case 'm':
        toggleMute();
        break;
      case 'f':
        void fullscreen();
        break;
      default:
        return;
    }
    e.preventDefault();
    wake();
  }
  let startTouch: Touch | undefined;
  let lastTouch = 0;
  let controls: HTMLDivElement;
  function cancelTap() {
    clearTimeout(tapTimer);
    startTouch = undefined;
    lastTap = 0;
    pinch = 0;
  }
  function touchStart(e: TouchEvent) {
    startTouch = e.touches[0];
    if (e.touches.length === 2) {
      cancelTap();
      const [a, b] = e.touches;
      pinch = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
    }
  }
  function touchEnd(e: TouchEvent) {
    lastTouch = Date.now();
    if (pinch) {
      if (e.touches.length === 1) {
        const a = e.changedTouches[0],
          b = e.touches[0],
          ratio =
            Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY) / pinch;
        if (
          (ratio > 1.2 && !document.fullscreenElement) ||
          (ratio < 0.8 && document.fullscreenElement)
        )
          void fullscreen();
      }
      if (!e.touches.length) pinch = 0;
      return;
    }
    const start = startTouch;
    startTouch = undefined;
    const touch = e.changedTouches[0];
    const visible = !hidden;
    wake();
    if (
      !start ||
      Math.hypot(touch.clientX - start.clientX, touch.clientY - start.clientY) >
        12 ||
      (playing && touch.clientY >= controls.getBoundingClientRect().top - 6)
    ) {
      cancelTap();
      return;
    }
    const rect = video.getBoundingClientRect();
    const x = (touch.clientX - rect.left) / rect.width;
    const side = x < 0.5 ? -1 : 1;
    clearTimeout(tapTimer);
    if (lastTouch - lastTap < 310 && side === lastSide) {
      skip(10 * side);
      lastTap = 0;
    } else {
      lastTap = lastTouch;
      lastSide = side;
      if (!playing || (visible && x > 0.3 && x < 0.7))
        tapTimer = setTimeout(toggle, 320);
    }
  }
  function surfaceClick(e: MouseEvent) {
    if (!e.detail) return toggle();
    if (Date.now() - lastTouch < 500) return;
    clearTimeout(tapTimer);
    if (e.detail === 1) tapTimer = setTimeout(toggle, 300);
  }
  function scrub(e: PointerEvent) {
    const rect = (e.currentTarget as HTMLInputElement).getBoundingClientRect();
    preview = position(((e.clientX - rect.left) / rect.width) * duration);
  }
  function release() {
    if (mode === 'transcode' || mode === 'remux')
      void post('scenes/' + scene.id + '/stop', { client }, true).catch(
        () => {},
      );
  }
  export function resume() {
    void load(position(scene.progress_seconds), true);
  }
  onMount(() => {
    restoreSound();
    client = crypto.getRandomValues(new Uint32Array(4)).join('-');
    duration = scene.duration_seconds || 0;
    if (start > 0) void load(position(start), true);
    const controller = new AbortController();
    let retry: ReturnType<typeof setTimeout>;
    async function fetchPreview(url: string, attempts = 0) {
      const res = await fetch(url, { signal: controller.signal });
      if (res.status === 202 && attempts < 90 && !controller.signal.aborted) {
        retry = setTimeout(
          () => void fetchPreview(url, attempts + 1).catch(() => {}),
          Math.min(60000, 3000 * 2 ** attempts),
        );
      } else if (res.status === 200) sprites = cues(await res.text(), res.url);
    }
    if (scene.trickplay) void fetchPreview(scene.trickplay).catch(() => {});
    const timer = setInterval(() => {
      if (playing && !loading) save();
    }, 10000);
    return () => {
      save();
      release();
      request?.abort();
      controller.abort();
      clearTimeout(retry);
      clearInterval(timer);
      clearTimeout(hideTimer);
      clearTimeout(feedbackTimer);
      clearTimeout(tapTimer);
      engine?.destroy();
    };
  });
</script>

<svelte:window
  onkeydown={shortcut}
  onpagehide={(event) => {
    save();
    if (!event.persisted) release();
  }}
/>
<div
  class="player"
  bind:this={frame}
  onpointermove={(e) => {
    if (e.pointerType === 'mouse') wake();
  }}
  onpointerdowncapture={(e) => {
    if (e.target instanceof Node && controls.contains(e.target)) {
      cancelTap();
      wake();
    }
  }}
  role="group"
  aria-label={tr('Videoplayer')}
>
  <!-- svelte-ignore a11y_media_has_caption (Only source media is available) -->
  <video
    bind:this={video}
    poster={scene.poster}
    playsinline
    bind:muted
    bind:volume
    onplay={() => {
      playing = true;
      onStarted();
      hasPlayed = true;
      finished = false;
      wake();
    }}
    onpause={() => {
      playing = false;
      hidden = false;
      if (!loading && !video.ended) {
        current = position(offset + video.currentTime);
        save();
      }
    }}
    onended={() => {
      current = duration;
      save(true);
    }}
    onerror={() => {
      if (video.hasAttribute('src')) {
        if (codec === 'hevc' && !disableHEVC) {
          disableHEVC = true;
          void load(current, loading ? resumePlayback : playing);
          return;
        }
        console.warn('MediaError', video.error?.code, mode, quality);
        failure =
          tr('Video kann nicht geladen werden.') +
          ' (' +
          (video.error?.code ?? '?') +
          ')';
        loading = false;
      }
    }}
    ontimeupdate={() => {
      if (!loading && !dragging && !finished)
        current = position(offset + video.currentTime);
    }}
  ></video>
  <button
    class="surface"
    aria-label={tr('Wiedergabe umschalten')}
    onclick={surfaceClick}
    ondblclick={() => {
      cancelTap();
      if (Date.now() - lastTouch >= 500) void fullscreen();
    }}
    ontouchcancel={cancelTap}
    ontouchstart={touchStart}
    ontouchend={(e) => {
      e.preventDefault();
      touchEnd(e);
    }}
  >
    {#if feedback}<span class="ripple" class:right={feedback > 0}>
        {feedback > 0 ? '+' : ''}{feedback} s
      </span>
    {:else if loading}<LoaderCircle class="animate-spin" size={40} />
    {:else if !playing && !failure}<span class="bigplay">
        <Play fill="currentColor" />
      </span>{/if}
  </button>
  {#if failure}<div class="failure">
      <p>{failure}</p>
      <button class="soft" onclick={() => load(current, true)}>
        {tr('Erneut versuchen')}
      </button>
    </div>{/if}
  <div
    bind:this={controls}
    class="controls"
    class:quiet={hidden}
    onfocusin={wake}
  >
    <div class="timeline">
      {#if preview !== null}
        <div
          class="tip"
          style:left={'clamp(76px,' +
            (100 * preview) / (duration || 1) +
            '%,100% - 76px)'}
        >
          {#if cue}<svg
              width="144"
              viewBox={[cue.x, cue.y, cue.width, cue.height].join(' ')}
            >
              <image
                href={cue.image}
                width={cue.sheetWidth}
                height={cue.sheetHeight}
                preserveAspectRatio="none"
              />
            </svg>{/if}
          {time(preview)}
        </div>
      {/if}
      <input
        type="range"
        min="0"
        max={duration}
        step="0.1"
        disabled={loading}
        aria-label={tr('Zeitposition')}
        value={dragging ? (preview ?? current) : current}
        onpointerdown={(e) => {
          e.preventDefault();
          dragging = true;
          e.currentTarget.setPointerCapture(e.pointerId);
          scrub(e);
        }}
        onpointermove={scrub}
        onpointerleave={() => {
          if (!dragging) preview = null;
        }}
        onpointerup={(e) => {
          if (dragging) {
            scrub(e);
            seek(preview ?? current);
          }
          dragging = false;
          preview = null;
        }}
        onpointercancel={() => {
          dragging = false;
          preview = null;
        }}
        oninput={(e) => {
          if (!dragging) seek(Number(e.currentTarget.value));
        }}
      />
    </div>
    <span class="clock tabular-nums">{time(current)} / {time(duration)}</span>
    <div class="toolbar flex items-center gap-1">
      <button aria-label={playing ? 'Pause' : tr('Abspielen')} onclick={toggle}>
        {#if playing}<Pause />{:else}<Play />{/if}
      </button>
      <button
        class="wide"
        aria-label={tr('10 Sekunden zurück')}
        onclick={() => skip(-10)}
      >
        <RotateCcw />
      </button>
      <button
        class="wide"
        aria-label={tr('10 Sekunden vor')}
        onclick={() => skip(10)}
      >
        <RotateCw />
      </button>
      <button
        aria-label={tr('Ton umschalten')}
        aria-pressed={silent}
        onclick={toggleMute}
      >
        {#if silent}<VolumeX />{:else}<Volume2 />{/if}
      </button>
      {#if adjustable}
        <div class="sound">
          <input
            class="volume"
            type="range"
            min="0"
            max="100"
            step="1"
            aria-label={tr('Lautstärke')}
            aria-valuetext={percent + ' %'}
            value={percent}
            oninput={(e) => {
              const level = e.currentTarget.valueAsNumber;
              setSound(level / 100, level === 0);
            }}
            onpointerup={wake}
            onpointercancel={wake}
          />
          <span aria-hidden="true">{percent} %</span>
        </div>
      {/if}
      <span class="ml-auto wide">
        {mode === 'direct'
          ? 'Direct Play'
          : mode === 'transcode'
            ? encoder === 'cpu'
              ? 'CPU'
              : encoder === 'nvenc'
                ? 'NVENC'
                : 'Transcoding'
            : mode === 'remux'
              ? 'Remux'
              : ''}
      </span>{#if codec}<span class="wide">
          {codec === 'hevc' ? 'HEVC' : 'H.264'}
          {output}
        </span>{/if}
      <select
        aria-label={tr('Qualität')}
        value={quality}
        onchange={(e) => {
          quality = e.currentTarget.value;
          if (request) void load(current, playing);
        }}
      >
        <option value="original">
          Original
        </option>{#each ['1080', '720', '480'] as q}<option value={q}>
            {q}p
          </option>{/each}
      </select>
      <button aria-label={tr('Vollbild')} onclick={fullscreen}>
        <Maximize />
      </button>
    </div>
  </div>
</div>
{#if saveError}<p role="alert">{saveError}</p>{/if}

<style>
  .player {
    container-type: inline-size;
    position: relative;
    background: black;
    border-radius: 16px;
    overflow: hidden;
    aspect-ratio: 16/9;
    max-height: 76svh;
    margin: auto;
    color: white;
  }
  .player:fullscreen {
    max-height: none;
    border-radius: 0;
  }
  video,
  .surface,
  .failure {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
  .surface,
  .failure,
  .bigplay,
  .ripple {
    display: grid;
    place-items: center;
    touch-action: none;
  }
  .failure {
    align-content: center;
    gap: 12px;
    background: #000b;
    z-index: 2;
  }
  .bigplay,
  .ripple {
    padding: 18px;
    border-radius: 100%;
    background: #0009;
    backdrop-filter: blur(8px);
  }
  .ripple {
    position: absolute;
    left: 16%;
    animation: pulse 0.5s ease-out;
  }
  .ripple.right {
    left: auto;
    right: 16%;
  }
  @keyframes pulse {
    to {
      transform: scale(1.35);
      opacity: 0;
    }
  }
  .controls {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    column-gap: 12px;
    position: absolute;
    bottom: 0;
    left: 0;
    right: 0;
    background: linear-gradient(transparent, #000d);
    padding: 30px 16px 8px;
    font-size: 13px;
    transition: opacity 0.2s;
  }
  .toolbar {
    grid-column: 1 / -1;
  }
  .clock {
    white-space: nowrap;
    text-shadow: 0 1px 3px black;
  }
  .sound {
    position: relative;
    width: clamp(72px, 18cqi, 120px);
    min-width: 0;
    margin-right: 6px;
  }
  .volume {
    height: 44px;
    cursor: pointer;
  }
  .sound span {
    display: none;
    position: absolute;
    left: 50%;
    bottom: 100%;
    transform: translateX(-50%);
    background: #161622;
    border-radius: 6px;
    padding: 3px 7px;
    white-space: nowrap;
    pointer-events: none;
  }
  .sound:hover span,
  .sound:has(:focus-visible, :active) span {
    display: block;
  }
  .quiet {
    opacity: 0;
    pointer-events: none;
  }
  .controls button {
    padding: 9px;
  }
  .controls select {
    margin-left: 10px;
    font-size: 13px;
    padding: 7px;
    background: #24242e;
  }
  .timeline {
    position: relative;
  }
  input {
    width: 100%;
    accent-color: var(--violet);
    display: block;
    height: 24px;
    touch-action: none;
  }
  .tip {
    position: absolute;
    bottom: 28px;
    transform: translateX(-50%);
    background: #121219;
    padding: 4px 7px;
    border-radius: 8px;
    pointer-events: none;
    text-align: center;
  }
  svg {
    overflow: hidden;
  }
  @media (pointer: coarse) {
    .timeline input {
      height: clamp(24px, 28cqi - 56px, 44px);
    }
    .tip {
      bottom: 100%;
    }
  }
  @container (max-width: 680px) {
    .wide {
      display: none;
    }
    .controls {
      padding: 6px;
      font-size: 11px;
    }
    .controls select {
      margin-left: auto;
      min-height: 44px;
      max-width: 86px;
      font-size: 11px;
      padding: 6px;
    }
    .controls button {
      min-width: 44px;
      min-height: 44px;
      padding: 6px;
    }
    .toolbar {
      gap: 0;
    }
    .sound {
      flex: 1;
      max-width: 140px;
      margin-right: 10px;
    }
    .bigplay {
      translate: 0 min(0px, 12cqi - 62px);
      padding: 12px;
    }
  }
</style>
