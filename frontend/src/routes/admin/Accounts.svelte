<script lang="ts">
  import { matchesTag } from '$lib/tagSearch';
  import { tr } from '$lib/i18n.svelte';
  import { post } from '$lib/catalog';
  import { resource } from '$lib/resource.svelte';
  import Status from '$lib/Status.svelte';
  type Account = {
    id: number;
    username: string;
    role: string;
    enabled: boolean;
    whitelist: boolean;
    allowed: number[];
    blocked: number[];
    mfa: boolean;
    max_mbps: number;
    mobile_mbps: number;
    max_height: number;
    max_transcodes: number;
    output_codec: string;
  };
  const directory = resource<{
    users: Account[];
    tags: { id: number; name: string; source: string }[];
  }>(() => 'admin/users');
  const groups = ['allowed', 'blocked'] as const;
  let account = $state<Account>(),
    password = $state(''),
    message = $state(''),
    busy = $state(false),
    query = $state({ allowed: '', blocked: '' });
  function edit(item?: Account) {
    account = item
      ? structuredClone($state.snapshot(item))
      : {
          id: 0,
          username: '',
          role: 'user',
          enabled: true,
          whitelist: false,
          allowed: [],
          blocked: [],
          mfa: false,
          max_mbps: 0,
          mobile_mbps: 0,
          max_height: 0,
          max_transcodes: 0,
          output_codec: 'h264',
        };
    password = '';
    message = '';
    query = { allowed: '', blocked: '' };
  }
  async function save() {
    if (!account) return;
    busy = true;
    message = '';
    try {
      const { mfa, ...fields } = account;
      await post('admin/users', { ...fields, password });
      account = undefined;
      directory.retry();
      message = tr('Konto gespeichert.');
    } catch (e) {
      message = (e as Error).message;
    } finally {
      password = '';
      busy = false;
    }
  }
</script>

<section class="panel">
  <div class="row flex-wrap">
    <h2>{tr('Konten & Rechte')}</h2>
    <button class="primary" onclick={() => edit()}>
      {tr('Konto anlegen')}
    </button>
  </div>
  <Status source={directory} />
  {#each directory.data?.users ?? [] as user}
    <button
      class="row text-left w-full border-t border-white/10 py-3"
      onclick={() => edit(user)}
    >
      <strong>{user.username}</strong><span class="muted">
        {user.role === 'admin' ? 'Admin' : 'User'}
        {user.mfa ? '· 2FA' : ''}
        {user.enabled ? '' : tr('· Gesperrt')}
      </span>
    </button>
  {/each}
</section>
{#if account}
  <form
    class="panel"
    onsubmit={(e) => {
      e.preventDefault();
      save();
    }}
  >
    <h2>{account.id ? account.username : tr('Neues Konto')}</h2>
    <div class="pair">
      <label>
        {tr('Benutzername')}<input
          required
          disabled={!!account.id}
          maxlength="64"
          bind:value={account.username}
        />
      </label>
      <label>
        {tr('Rolle')}<select bind:value={account.role}>
          <option value="user">User</option><option value="admin">Admin</option>
        </select>
      </label>
    </div>
    <p class="muted text-sm">
      {tr('User können private Tags für Szenen und Foto-Sets verwalten.')}
      {tr(
        'Admins können zusätzlich gemeinsame Tags, Konten, Zugriffsregeln und die Bibliothek verwalten.',
      )}
    </p>
    <label>
      {account.id
        ? tr('Passwort zurücksetzen (optional)')
        : tr('Passwort')}<input
        type="password"
        placeholder={tr('Mindestens 16 Zeichen')}
        autocomplete="new-password"
        minlength="16"
        maxlength="256"
        required={!account.id}
        bind:value={password}
      />
    </label>
    <label>
      <input type="checkbox" bind:checked={account.enabled} />{tr(
        'Konto aktiv',
      )}
    </label>
    <label>
      <input
        type="checkbox"
        bind:checked={account.whitelist}
        onchange={(event) => {
          if (account && !event.currentTarget.checked) account.allowed = [];
        }}
      />{tr('Whitelist erzwingen')}
    </label>
    <p class="muted text-sm">
      {tr(
        'Eine aktive, leere Whitelist sperrt alle Szenen. Ein gesperrtes Tag hat immer Vorrang.',
      )}
    </p>
    <fieldset class="limits">
      <legend>{tr('Wiedergabe')}</legend>
      <div class="pair">
        <label>
          {tr('Maximale Bitrate (Mbit/s)')}<input
            type="number"
            min="0"
            max="100"
            required
            bind:value={account.max_mbps}
          />
        </label>
        <label>
          {tr('Mobiles Limit (Mbit/s)')}<input
            type="number"
            min="0"
            max="100"
            required
            bind:value={account.mobile_mbps}
          />
        </label>
        <label>
          {tr('Maximale Auflösung')}<select bind:value={account.max_height}>
            <option value={0}>
              {tr('Unbegrenzt')}
            </option>{#each [480, 720, 1080, 2160] as h}<option value={h}>
                {h}p
              </option>{/each}
          </select>
        </label>
        <label>
          {tr('Parallele Transcodes')}<input
            type="number"
            required
            min="0"
            max="8"
            bind:value={account.max_transcodes}
          />
        </label>
        <label>
          {tr('Ausgabecodec')}<select bind:value={account.output_codec}>
            <option value="h264">H.264</option><option value="hevc">
              HEVC / H.264
            </option>
          </select>
        </label>
      </div>
      <p class="muted text-sm mt-3">
        {tr(
          '0 bedeutet kein Kontolimit. Mobil gilt der niedrigere positive Wert.',
        )}
      </p>
    </fieldset>
    {#each groups as group}
      {#if group === 'blocked' || account.whitelist}
        <div>
          <label>
            {group === 'allowed' ? 'Whitelist' : 'Blacklist'}<input
              type="search"
              placeholder={tr('Inhalts-Tag suchen')}
              bind:value={query[group]}
            />
          </label>
          <div class="actions mt-2">
            {#each account[group] as id}<button
                type="button"
                class="soft"
                onclick={() => {
                  if (account)
                    account[group] = account[group].filter((x) => x !== id);
                }}
              >
                {directory.data?.tags.find((t) => t.id === id)?.name ?? id} · {directory.data?.tags.find(
                  (t) => t.id === id,
                )?.source === 'local'
                  ? tr('Gemeinsam')
                  : 'StashDB'} ×
              </button>{/each}
          </div>
          {#if query[group]}
            <div class="actions mt-2">
              {#each (directory.data?.tags ?? [])
                .filter((t) => matchesTag(t.name, query[group]) && !account?.allowed.includes(t.id) && !account?.blocked.includes(t.id))
                .slice(0, 12) as tag}
                <button
                  type="button"
                  class="soft"
                  onclick={() => {
                    account?.[group].push(tag.id);
                    query[group] = '';
                  }}
                >
                  + {tag.name} · {tag.source === 'local'
                    ? tr('Gemeinsam')
                    : 'StashDB'}
                </button>
              {:else}<span class="muted">
                  {tr('Keine weiteren Treffer')}
                </span>{/each}
            </div>
          {/if}
        </div>
      {/if}
    {/each}
    <div class="actions">
      <button class="primary" disabled={busy}>
        {tr('Konto speichern')}
      </button><button
        type="button"
        class="soft"
        onclick={() => {
          account = undefined;
          password = '';
        }}
      >
        {tr('Abbrechen')}
      </button>
    </div>
  </form>
{/if}
<p role="status">{message}</p>
