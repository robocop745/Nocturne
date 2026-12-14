<script lang="ts">
  import { post, type User } from './catalog';
  import { resource } from './resource.svelte';
  import Status from './Status.svelte';
  let { required = false }: { required?: boolean } = $props();
  const me = resource<User>(() => 'auth/me');
  type Session = {
    id: number;
    last_seen: string;
    agent: string;
    current: boolean;
  };
  const sessions = resource<Session[]>(() => (required ? '' : 'auth/sessions'));
  let setup = $state<{ secret: string; qr: string }>(),
    password = $state(''),
    code = $state(''),
    codes = $state<string[]>([]),
    error = $state(''),
    busy = $state(false);
  async function action(path: string, data: object) {
    busy = true;
    error = '';
    try {
      if (path === 'setup') setup = await post('auth/setup', data);
      else if (path === 'activate') {
        codes = (await post<{ codes: string[] }>('auth/activate', data)).codes;
        setup = undefined;
        sessions.retry();
      } else {
        await post('auth/revoke', data);
        sessions.retry();
      }
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
      password = '';
      code = '';
    }
  }
</script>

<div class="manage">
  <h1>Profil & Sicherheit</h1>
  <Status source={me} />
  {#if error}<p role="alert">{error}</p>{/if}
  <section class="panel">
    <h2>Zwei-Faktor-Authentifizierung</h2>
    {#if codes.length}
      <p>
        Speichere diese einmaligen Wiederherstellungscodes jetzt an einem
        sicheren Ort. Jeder Code ersetzt genau einmal den zweiten Faktor.
      </p>
      <pre class="select-all overflow-x-auto">{codes.join('\n')}</pre>
      <button class="primary" onclick={() => location.reload()}>
        Codes gesichert
      </button>
    {:else if me.data?.mfa}<p class="text-emerald-300">
        Aktiv für {me.data.username}
      </p>
    {:else if setup}
      <p>
        Scanne den QR-Code in deiner Authenticator-App und bestätige ihn
        innerhalb von zehn Minuten.
      </p>
      <img
        alt="QR-Code für Authenticator"
        width="260"
        height="260"
        src={setup.qr}
      />
      <code class="break-all">{setup.secret}</code>
      <form
        onsubmit={(e) => {
          e.preventDefault();
          action('activate', { code });
        }}
      >
        <label>
          Bestätigungscode<input
            required
            pattern={'[0-9]{6}'}
            inputmode="numeric"
            autocomplete="one-time-code"
            bind:value={code}
          />
        </label>
        <button disabled={busy} class="primary">2FA aktivieren</button>
      </form>
    {:else if me.data}
      <p>
        {required
          ? 'Für dieses Konto ist 2FA vorgeschrieben.'
          : 'Schütze dein Konto mit einer Authenticator-App.'}
      </p>
      <form
        onsubmit={(e) => {
          e.preventDefault();
          action('setup', { password });
        }}
      >
        <label>
          Aktuelles Passwort<input
            type="password"
            autocomplete="current-password"
            required
            bind:value={password}
          />
        </label>
        <button disabled={busy} class="primary">QR-Code erstellen</button>
      </form>
    {/if}
  </section>
  {#if !required}
    <section class="panel">
      <div class="row flex-wrap">
        <h2>Aktive Sitzungen</h2>
        <button class="soft" onclick={sessions.retry}>Aktualisieren</button>
      </div>
      <Status source={sessions} />
      {#each sessions.data ?? [] as item}
        <div class="border-t border-white/10 py-3">
          <strong>
            {item.current ? 'Dieses Gerät' : 'Andere Sitzung'} · {new Date(
              item.last_seen,
            ).toLocaleString('de-DE')}
          </strong>
          <p class="muted text-sm my-2 break-all">
            {item.agent || 'Unbekanntes Gerät'}
          </p>
          {#if !item.current}<button
              disabled={busy}
              class="soft"
              onclick={() => action('revoke', { id: item.id })}
            >
              Widerrufen
            </button>{/if}
        </div>
      {/each}
      <button
        class="soft"
        disabled={busy || !sessions.data?.some((s) => !s.current)}
        onclick={() => action('revoke', { others: true })}
      >
        Alle anderen Sitzungen widerrufen
      </button>
    </section>
  {/if}
</div>
