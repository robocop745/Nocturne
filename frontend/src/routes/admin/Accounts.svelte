<script lang="ts">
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
  };
  const directory = resource<{
    users: Account[];
    tags: { id: number; name: string }[];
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
      message = 'Konto gespeichert.';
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
    <h2>Konten & Rechte</h2>
    <button class="primary" onclick={() => edit()}>Konto anlegen</button>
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
        {user.enabled ? '' : '· Gesperrt'}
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
    <h2>{account.id ? account.username : 'Neues Konto'}</h2>
    <div class="pair">
      <label>
        Benutzername<input
          required
          disabled={!!account.id}
          maxlength="64"
          bind:value={account.username}
        />
      </label>
      <label>
        Rolle<select bind:value={account.role}>
          <option value="user">User</option><option value="admin">Admin</option>
        </select>
      </label>
    </div>
    <label>
      {account.id ? 'Passwort zurücksetzen (optional)' : 'Passwort'}<input
        type="password"
        placeholder="Mindestens 16 Zeichen"
        autocomplete="new-password"
        minlength="16"
        maxlength="256"
        required={!account.id}
        bind:value={password}
      />
    </label>
    <label>
      <input type="checkbox" bind:checked={account.enabled} />Konto aktiv
    </label>
    <label>
      <input
        type="checkbox"
        bind:checked={account.whitelist}
        onchange={(event) => {
          if (account && !event.currentTarget.checked) account.allowed = [];
        }}
      />Whitelist erzwingen
    </label>
    <p class="muted text-sm">
      Eine aktive, leere Whitelist sperrt alle Szenen. Ein gesperrtes Tag hat
      immer Vorrang.
    </p>
    {#each groups as group}
      {#if group === 'blocked' || account.whitelist}
        <div>
          <label>
            {group === 'allowed' ? 'Whitelist' : 'Blacklist'}<input
              type="search"
              placeholder="Inhalts-Tag suchen"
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
                {directory.data?.tags.find((t) => t.id === id)?.name ?? id} ×
              </button>{/each}
          </div>
          {#if query[group]}
            <div class="actions mt-2">
              {#each (directory.data?.tags ?? [])
                .filter((t) => t.name
                      .toLowerCase()
                      .includes(query[group].toLowerCase()) && !account?.allowed.includes(t.id) && !account?.blocked.includes(t.id))
                .slice(0, 12) as tag}
                <button
                  type="button"
                  class="soft"
                  onclick={() => {
                    account?.[group].push(tag.id);
                    query[group] = '';
                  }}
                >
                  + {tag.name}
                </button>
              {:else}<span class="muted">Keine weiteren Treffer</span>{/each}
            </div>
          {/if}
        </div>
      {/if}
    {/each}
    <div class="actions">
      <button class="primary" disabled={busy}>Konto speichern</button><button
        type="button"
        class="soft"
        onclick={() => {
          account = undefined;
          password = '';
        }}
      >
        Abbrechen
      </button>
    </div>
  </form>
{/if}
<p role="status">{message}</p>
