<script lang="ts">
  import { tr } from '$lib/i18n.svelte';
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
      if (path === 'language') {
        await post('auth/language', data);
        location.reload();
      } else if (path === 'setup') setup = await post('auth/setup', data);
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
      if (path === 'language') me.retry();
    } finally {
      busy = false;
      password = '';
      code = '';
    }
  }
</script>

<div class="manage">
  <h1>{tr('Profil & Sicherheit')}</h1>
  <Status source={me} />
  {#if me.data && !required && !codes.length && !setup}<label class="language">
      {tr('Sprache')}<select
        disabled={busy}
        value={me.data.language ?? ''}
        onchange={(e) =>
          action('language', { language: e.currentTarget.value })}
      >
        <option value="">{tr('Browsersprache')}</option><option value="de">
          Deutsch
        </option><option value="en">English</option>
      </select>
    </label>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  <section class="panel">
    <h2>{tr('Zwei-Faktor-Authentifizierung')}</h2>
    {#if codes.length}
      <p>
        {tr(
          'Speichere diese einmaligen Wiederherstellungscodes jetzt an einem sicheren Ort. Jeder Code ersetzt genau einmal den zweiten Faktor.',
        )}
      </p>
      <pre class="select-all overflow-x-auto">{codes.join('\n')}</pre>
      <button class="primary" onclick={() => location.reload()}>
        {tr('Codes gesichert')}
      </button>
    {:else if me.data?.mfa}<p class="text-emerald-300">
        {tr('Aktiv für')}
        {me.data.username}
      </p>
    {:else if setup}
      <p>
        {tr(
          'Scanne den QR-Code in deiner Authenticator-App und bestätige ihn innerhalb von zehn Minuten.',
        )}
      </p>
      <img
        alt={tr('QR-Code für Authenticator')}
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
          {tr('Bestätigungscode')}<input
            required
            pattern={'[0-9]{6}'}
            inputmode="numeric"
            autocomplete="one-time-code"
            bind:value={code}
          />
        </label>
        <button disabled={busy} class="primary">{tr('2FA aktivieren')}</button>
      </form>
    {:else if me.data}
      <p>
        {required
          ? tr('Für dieses Konto ist 2FA vorgeschrieben.')
          : tr('Schütze dein Konto mit einer Authenticator-App.')}
      </p>
      <form
        onsubmit={(e) => {
          e.preventDefault();
          action('setup', { password });
        }}
      >
        <label>
          {tr('Aktuelles Passwort')}<input
            type="password"
            autocomplete="current-password"
            required
            bind:value={password}
          />
        </label>
        <button disabled={busy} class="primary">
          {tr('QR-Code erstellen')}
        </button>
      </form>
    {/if}
  </section>
  {#if !required}
    <section class="panel">
      <div class="row flex-wrap">
        <h2>{tr('Aktive Sitzungen')}</h2>
        <button class="soft" onclick={sessions.retry}>
          {tr('Aktualisieren')}
        </button>
      </div>
      <Status source={sessions} />
      {#each sessions.data ?? [] as item}
        <div class="border-t border-white/10 py-3">
          <strong>
            {item.current ? tr('Dieses Gerät') : tr('Andere Sitzung')} · {new Date(
              item.last_seen,
            ).toLocaleString(tr('de-DE'))}
          </strong>
          <p class="muted text-sm my-2 break-all">
            {item.agent || tr('Unbekanntes Gerät')}
          </p>
          {#if !item.current}<button
              disabled={busy}
              class="soft"
              onclick={() => action('revoke', { id: item.id })}
            >
              {tr('Widerrufen')}
            </button>{/if}
        </div>
      {/each}
      <button
        class="soft"
        disabled={busy || !sessions.data?.some((s) => !s.current)}
        onclick={() => action('revoke', { others: true })}
      >
        {tr('Alle anderen Sitzungen widerrufen')}
      </button>
    </section>
  {/if}
</div>
