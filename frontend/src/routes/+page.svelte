<script lang="ts">
  import Mixes from '$lib/Mixes.svelte';
  import { tr } from '$lib/i18n.svelte';
  import Rail from '$lib/Rail.svelte';
  import Status from '$lib/Status.svelte';
  import type { Home } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  const home = resource<Home>(() => 'home');
</script>

<h1>Home</h1>
<Mixes />
<Status source={home} />
{#if home.data}
  <Rail title={tr('Weiterschauen')} items={home.data.resume} resume />
  <Rail
    title={tr('Zuletzt hinzugefügt')}
    items={home.data.recent}
    href="/library"
  />
  <Rail title={tr('Neue Foto-Sets')} items={home.data.sets} href="/photos" />
  <Rail
    title={tr('Favoriten')}
    items={home.data.favorites}
    href="/library?favorite=1"
  />
{/if}
