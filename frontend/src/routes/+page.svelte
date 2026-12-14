<script lang="ts">
  import Rail from '$lib/Rail.svelte';
  import Status from '$lib/Status.svelte';
  import type { Home } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  const home = resource<Home>(() => 'home');
</script>

<h1>Home</h1>
<Status source={home} />
{#if home.data}
  <Rail title="Weiterschauen" items={home.data.resume} resume />
  <Rail title="Zuletzt hinzugefügt" items={home.data.recent} href="/library" />
  <Rail title="Neue Foto-Sets" items={home.data.sets} href="/photos" />
  <Rail
    title="Favoriten"
    items={home.data.favorites}
    href="/library?favorite=1"
  />
{/if}
