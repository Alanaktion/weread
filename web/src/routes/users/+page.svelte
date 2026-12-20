<script lang="ts">
	import { tick } from 'svelte';
	import { api, type Library, type User, type UserInput } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import { isAdmin, session } from '#lib/session.svelte.ts';
	import { useShortcuts } from '#lib/shortcuts.svelte.ts';

	let users = $state<User[]>([]);
	let libraries = $state<Library[]>([]);
	let error = $state('');

	async function load() {
		try {
			[users, libraries] = await Promise.all([api.users(), api.libraries()]);
		} catch (e) {
			error = (e as Error).message;
		}
	}
	$effect(() => {
		if (isAdmin()) load();
	});

	const libName = (id: number) => libraries.find((l) => l.id === id)?.name ?? `Library ${id}`;
	function access(u: User) {
		if (u.admin || u.allLibraries) return 'All libraries';
		if (!u.libraries.length) return 'No libraries';
		return u.libraries.map(libName).join(', ');
	}
	function seen(u: User) {
		if (!u.lastSeenAt) return 'Never signed in';
		const d = new Date(u.lastSeenAt);
		return 'Last active ' + d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: d.getFullYear() === new Date().getFullYear() ? undefined : 'numeric' });
	}

	// --- editor ---------------------------------------------------------------
	let dialog = $state<HTMLDialogElement>();
	let editing = $state<User | null>(null); // null = new user
	let form = $state({ username: '', password: '', admin: false, allLibraries: true, libraries: [] as number[] });
	let busy = $state(false);
	let formError = $state('');
	let confirmDelete = $state(false);

	async function openEditor(u: User | null) {
		editing = u;
		form = u
			? { username: u.username, password: '', admin: u.admin, allLibraries: u.allLibraries, libraries: [...u.libraries] }
			: { username: '', password: '', admin: false, allLibraries: true, libraries: [] };
		formError = '';
		confirmDelete = false;
		await tick();
		dialog?.showModal();
	}

	function toggleLib(id: number, on: boolean) {
		form.libraries = on ? [...new Set([...form.libraries, id])] : form.libraries.filter((l) => l !== id);
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		formError = '';
		const input: UserInput = { username: form.username, admin: form.admin, allLibraries: form.allLibraries, libraries: form.libraries };
		if (form.password) input.password = form.password;
		try {
			if (editing) await api.updateUser(editing.id, input);
			else await api.createUser(input);
			dialog?.close();
			await load();
		} catch (err) {
			formError = (err as Error).message;
		} finally {
			busy = false;
		}
	}

	async function remove() {
		if (!editing) return;
		busy = true;
		try {
			await api.deleteUser(editing.id);
			dialog?.close();
			await load();
		} catch (err) {
			formError = (err as Error).message;
		} finally {
			busy = false;
		}
	}

	const isMe = $derived(!!editing && editing.id === session.user?.id);

	useShortcuts('Users', [{ keys: ['n'], label: 'Add a user', run: () => void openEditor(null), when: () => isAdmin() && !dialog?.open }]);
</script>

<svelte:head><title>Users · WeRead</title></svelte:head>

<AppHeader />

<main>
	{#if !isAdmin()}
		<p class="muted">Only admins can manage users.</p>
	{:else}
		<div class="head">
			<h1>Users</h1>
			<button class="btn primary" onclick={() => openEditor(null)} aria-keyshortcuts="n">Add user</button>
		</div>
		<p class="muted intro">
			Admins manage the library: Organize, editing book details, libraries and users. Readers can read, keep their own progress,
			favorites, lists and tags, and only see the libraries you choose.
		</p>
		{#if error}<p class="error">{error}</p>{/if}
		<ul class="users">
			{#each users as u (u.id)}
				<li>
					<button class="user" onclick={() => openEditor(u)}>
						<span class="avatar" aria-hidden="true">{u.username.slice(0, 1).toUpperCase()}</span>
						<span class="who">
							<span class="name">{u.username}{#if u.id === session.user?.id}<span class="muted"> (you)</span>{/if}</span>
							<span class="muted small">{access(u)} · {seen(u)}{#if !u.hasPassword} · no password{/if}</span>
						</span>
						<span class="role" class:admin={u.admin}>{u.admin ? 'Admin' : 'Reader'}</span>
					</button>
				</li>
			{/each}
		</ul>
	{/if}
</main>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dialog} aria-labelledby="user-title" onclick={(e) => e.target === dialog && dialog?.close()}>
	<form onsubmit={save}>
		<h2 id="user-title">{editing ? `Edit ${editing.username}` : 'Add user'}</h2>
		<label>Username <input bind:value={form.username} autocomplete="off" autocapitalize="none" spellcheck="false" required /></label>
		<label>
			{editing ? 'New password' : 'Password'}
			<input type="password" bind:value={form.password} autocomplete="new-password" minlength="8" placeholder={editing ? 'Leave empty to keep it' : ''} />
		</label>
		{#if !editing}<p class="hint muted">At least 8 characters. Leave it empty for someone who signs in through your reverse proxy.</p>{/if}

		<fieldset>
			<legend>Role</legend>
			<label class="choice">
				<input type="radio" name="role" checked={!form.admin} onchange={() => (form.admin = false)} disabled={isMe} />
				<span><strong>Reader</strong> <span class="muted">reads, bookmarks and keeps lists, but can't change the library</span></span>
			</label>
			<label class="choice">
				<input type="radio" name="role" checked={form.admin} onchange={() => (form.admin = true)} disabled={isMe} />
				<span><strong>Admin</strong> <span class="muted">also organizes books, edits details and manages libraries and users</span></span>
			</label>
			{#if isMe}<p class="hint muted">You can't change your own role.</p>{/if}
		</fieldset>

		<fieldset disabled={form.admin}>
			<legend>Libraries</legend>
			{#if form.admin}
				<p class="hint muted">Admins see every library.</p>
			{:else}
				<label class="choice">
					<input type="checkbox" bind:checked={form.allLibraries} />
					<span>All libraries, including ones added later</span>
				</label>
				{#if !form.allLibraries}
					<div class="libs">
						{#each libraries as l (l.id)}
							<label class="choice">
								<input type="checkbox" checked={form.libraries.includes(l.id)} onchange={(e) => toggleLib(l.id, e.currentTarget.checked)} />
								<span>{l.name} <span class="muted">{l.books.toLocaleString()} books</span></span>
							</label>
						{/each}
					</div>
					{#if !form.libraries.length}<p class="hint muted">With no libraries ticked, they won't see any books.</p>{/if}
				{/if}
			{/if}
		</fieldset>

		{#if formError}<p class="error" role="alert">{formError}</p>{/if}
		<div class="actions">
			{#if editing && !isMe}
				{#if confirmDelete}
					<button type="button" class="btn danger" disabled={busy} onclick={remove}>Delete {editing.username} and their data</button>
				{:else}
					<button type="button" class="btn" onclick={() => (confirmDelete = true)}>Delete…</button>
				{/if}
			{/if}
			<span class="spacer"></span>
			<button type="button" class="btn" onclick={() => dialog?.close()}>Cancel</button>
			<button class="btn primary" disabled={busy}>{editing ? 'Save' : 'Add user'}</button>
		</div>
	</form>
</dialog>

<style>
	main {
		max-width: 760px;
		margin: 0 auto;
		padding: 1.5rem 1rem 4rem;
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
	}
	h1 {
		font-size: 1.6rem;
	}
	.intro {
		margin: 0.6rem 0 1.2rem;
	}
	.users {
		list-style: none;
		margin: 0;
		padding: 0;
		border: 1px solid var(--border);
		border-radius: 14px;
		background: var(--surface);
		overflow: hidden;
	}
	.users li + li {
		border-top: 1px solid var(--border);
	}
	.user {
		display: flex;
		align-items: center;
		gap: 0.8rem;
		width: 100%;
		padding: 0.8rem 1rem;
		border: 0;
		background: none;
		text-align: left;
		cursor: pointer;
	}
	.user:hover {
		background: var(--surface-2);
	}
	.avatar {
		flex: none;
		width: 2.2rem;
		height: 2.2rem;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--surface-2);
		font-weight: 700;
	}
	.who {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.name {
		font-weight: 600;
	}
	.small {
		font-size: 0.84rem;
	}
	.role {
		font-size: 0.8rem;
		padding: 0.15rem 0.6rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		color: var(--muted);
	}
	.role.admin {
		color: var(--accent);
		border-color: var(--accent);
	}
	dialog {
		width: min(92vw, 30rem);
		border: 1px solid var(--border);
		border-radius: 16px;
		background: var(--surface);
		color: var(--text);
		padding: 0;
		box-shadow: 0 20px 60px rgb(0 0 0 / 0.3);
	}
	dialog::backdrop {
		background: rgb(0 0 0 / 0.35);
	}
	dialog form {
		display: flex;
		flex-direction: column;
		gap: 0.8rem;
		padding: 1.4rem;
	}
	dialog h2 {
		font-size: 1.25rem;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		font-size: 0.92rem;
		font-weight: 500;
	}
	input:not([type='checkbox'], [type='radio']) {
		padding: 0.5rem 0.7rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
	}
	fieldset {
		border: 1px solid var(--border);
		border-radius: 10px;
		padding: 0.6rem 0.9rem 0.8rem;
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 0.45rem;
	}
	legend {
		font-weight: 600;
		font-size: 0.9rem;
		padding: 0 0.3rem;
	}
	label.choice {
		flex-direction: row;
		align-items: flex-start;
		gap: 0.55rem;
		font-weight: 400;
	}
	label.choice input {
		margin-top: 0.25rem;
	}
	.libs {
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		padding-left: 1.6rem;
	}
	.hint {
		margin: 0;
		font-size: 0.82rem;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		align-items: center;
		margin-top: 0.3rem;
	}
	.spacer {
		flex: 1;
	}
	.btn.danger {
		color: #b42318;
		border-color: #b42318;
	}
	.error {
		margin: 0;
		color: #b3261e;
	}
	@media (prefers-color-scheme: dark) {
		.error,
		.btn.danger {
			color: #f2b8b5;
			border-color: #f2b8b5;
		}
	}
</style>
