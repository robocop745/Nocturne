<script lang="ts">
  import { page } from '$app/state';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  import SceneDetail from '$lib/SceneDetail.svelte';
  import type { Detail } from '$lib/catalog';
  const scene = resource<Detail>(() => 'scenes/' + page.params.id);
</script>

<Status source={scene} />
{#if scene.data && !scene.loading}
  {#key page.url.href}<SceneDetail
      scene={scene.data}
      start={Number(page.url.searchParams.get('t')) || 0}
      setId={Number(page.url.searchParams.get('set'))}
    />{/key}
{/if}
