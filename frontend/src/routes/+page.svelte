<script lang="ts">
 import { onMount } from 'svelte';
 import { Moon, Library, Images, Heart, LogOut, ArrowRight, Film } from '@lucide/svelte';
 import Button from '$lib/components/ui/button/button.svelte';
 let user = $state<{username:string;role:string}|null>(null);
 let username = $state('');
 let password = $state('');
 let message = $state('');
 let busy = $state(true);
 const sections = [
  {name:'Bibliothek',icon:Library,empty:'Noch keine Szenen'},
  {name:'Fotos',icon:Images,empty:'Noch keine Bilder'},
  {name:'Favoriten',icon:Heart,empty:'Noch keine Favoriten'}
 ];
 let current = $state(0);
 async function session(action:'login'|'logout'|'me'){
  busy=true;
  message='';
  try {
   const res=await fetch('/api/auth/'+action, action==='me'?{}:{
    method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify(action==='login'?{username,password}:{})
   });
   if(res.status===401 && action==='me') return;
   if(!res.ok){
    message=res.status===429?'Zu viele Versuche. Bitte kurz warten.':res.status===401?'Name oder Passwort falsch.':'Dienst nicht verfügbar.';
    return;
   }
   user=action==='logout'?null:await res.json();
   current=0;
  } catch { message='Verbindung fehlgeschlagen.'; }
  finally { password='';busy=false; }
 }
 onMount(()=>{void session('me')});
</script>
<svelte:head><title>Nocturne</title></svelte:head>
<header class="flex items-center justify-between border-b border-white/10 px-6 py-5 md:px-12">
 <div class="flex items-center gap-3 text-xl font-semibold tracking-tight"><Moon class="fill-violet-300 text-violet-300"/>Nocturne</div>
 {#if user}
 <nav class="fixed inset-x-0 bottom-0 flex justify-around bg-[#13131e] pb-[env(safe-area-inset-bottom)] md:static md:gap-6 md:bg-transparent">
 {#each sections as item,i}
 <button class="flex flex-col items-center gap-2 p-3 text-xs md:flex-row md:text-sm" aria-pressed={i===current} onclick={()=>current=i}><item.icon size={18}/>{item.name}</button>
 {/each}
 </nav>
 <Button class="gap-2 text-sm" disabled={busy} onclick={()=>session('logout')} aria-label="Abmelden"><span class="max-w-32 truncate">{user.username}</span><LogOut size={17}/></Button>
 {/if}
</header>
<main class="mx-auto grid min-h-[76svh] max-w-6xl place-items-center px-5">
 {#if user}
 <section class="text-center">
 <Film class="mx-auto mb-6 text-violet-300" size={40}/>
 <h1 class="text-3xl font-semibold">{sections[current].name}</h1>
 <p class="mt-3 text-zinc-400">{sections[current].empty}</p>
 </section>
 {:else}
 <form class="w-full max-w-sm rounded-3xl border border-white/10 bg-[#15151fea] p-8 shadow-2xl" onsubmit={(e)=>{e.preventDefault();void session('login')}}>
 <h1 class="mb-7 text-2xl font-semibold">Anmelden</h1>
 <label>Benutzername<input autocomplete="username" required bind:value={username}/></label>
 <label>Passwort<input type="password" autocomplete="current-password" required bind:value={password}/></label>
 <Button type="submit" disabled={busy} class="w-full gap-3 rounded-xl bg-violet-300 p-3 font-semibold text-slate-950 hover:bg-violet-200">Anmelden <ArrowRight size={17}/></Button>
 </form>
 {/if}
 {#if message}<p role="alert" class="text-rose-300">{message}</p>{/if}
</main>
