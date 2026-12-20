<script lang="ts">
	import { api, type Library } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import { session, signInOff } from '#lib/session.svelte.ts';

	const me = $derived(session.user!);
	let libraries = $state<Library[]>([]);
	$effect(() => {
		api.libraries().then((l) => (libraries = l)).catch(() => {});
	});

	let current = $state('');
	let password = $state('');
	let confirm = $state('');
	let pwBusy = $state(false);
	let pwMsg = $state('');
	let pwError = $state('');

	async function changePassword(e: SubmitEvent) {
		e.preventDefault();
		pwMsg = pwError = '';
		if (password !== confirm) {
			pwError = "The new passwords don't match.";
			return;
		}
		pwBusy = true;
		try {
			session.user = await api.changePassword(current, password);
			current = password = confirm = '';
			pwMsg = 'Password changed. Other devices have been signed out.';
		} catch (err) {
			pwError = (err as Error).message;
		} finally {
			pwBusy = false;
		}
	}

	let othersMsg = $state('');
	async function signOutOthers() {
		const { signedOut } = await api.signOutOthers();
		othersMsg = signedOut ? `Signed out ${signedOut} other ${signedOut === 1 ? 'session' : 'sessions'}.` : 'No other sessions were signed in.';
	}

	async function signOut() {
		await api.logout().catch(() => {});
		location.assign('/login');
	}

	const origin = typeof location !== 'undefined' ? location.origin : '';
	let copied = $state('');
	async function copy(text: string) {
		await navigator.clipboard?.writeText(text);
		copied = text;
		setTimeout(() => copied === text && (copied = ''), 1500);
	}
</script>

<svelte:head><title>Account · WeRead</title></svelte:head>

<AppHeader />

<main>
	<h1>Account</h1>

	<section class="card">
		<h2>{me.username}</h2>
		<p class="muted">
			{me.admin ? 'Admin: can read everything and manage the library and users.' : 'Reader: can read, keep progress, favorites, lists and your own tags.'}
		</p>
		{#if !me.admin}
			<p>
				Libraries:
				{#if me.allLibraries}all of them{:else if libraries.length}{libraries.map((l) => l.name).join(', ')}{:else}none yet; ask an admin for access{/if}
			</p>
		{/if}
		{#if signInOff()}
			<p class="muted">Sign-in is turned off on this server, so everyone who can reach it uses this account.</p>
		{:else if me.via === 'proxy'}
			<p class="muted">You're signed in through your server's login page.</p>
		{:else}
			<div class="row">
				<button class="btn" onclick={signOut}>Sign out</button>
				<button class="btn" onclick={signOutOthers}>Sign out other devices</button>
			</div>
			{#if othersMsg}<p class="muted small" role="status">{othersMsg}</p>{/if}
		{/if}
	</section>

	{#if !signInOff()}
		<section class="card">
			<h2>{me.hasPassword ? 'Change password' : 'Set a password'}</h2>
			{#if !me.hasPassword}
				<p class="muted">A password lets you use reading apps (below) with this account.</p>
			{/if}
			<form onsubmit={changePassword}>
				{#if me.hasPassword}
					<label>Current password <input type="password" bind:value={current} autocomplete="current-password" required /></label>
				{/if}
				<label>New password <input type="password" bind:value={password} autocomplete="new-password" minlength="8" required /></label>
				<label>Confirm new password <input type="password" bind:value={confirm} autocomplete="new-password" required /></label>
				{#if pwError}<p class="error" role="alert">{pwError}</p>{/if}
				{#if pwMsg}<p class="ok" role="status">{pwMsg}</p>{/if}
				<div><button class="btn primary" disabled={pwBusy}>{me.hasPassword ? 'Change password' : 'Set password'}</button></div>
			</form>
		</section>
	{/if}

	<section class="card">
		<h2>Reading apps</h2>
		<p class="muted">Use your library from e-reader apps. They sign in with your WeRead username and password.</p>
		<h3>OPDS catalog</h3>
		<p>Browse and download books in KOReader, Moon+ Reader, Thorium, Panels and other OPDS apps.</p>
		<p class="url"><code>{origin}/opds</code> <button class="btn small" onclick={() => copy(origin + '/opds')}>{copied === origin + '/opds' ? 'Copied' : 'Copy'}</button></p>
		<h3>KOReader progress sync</h3>
		<p>
			In KOReader, open a book, then <em>Tools → Progress sync → Custom sync server</em> and enter the address below. Then choose
			<em>Login</em> (not Register) with your WeRead username and password. Your place in a book then follows you between KOReader and
			WeRead: exactly between KOReader devices, by page for comics, and by chapter or percentage between KOReader and the web reader.
		</p>
		<p class="url"><code>{origin}/kosync</code> <button class="btn small" onclick={() => copy(origin + '/kosync')}>{copied === origin + '/kosync' ? 'Copied' : 'Copy'}</button></p>
	</section>
</main>

<style>
	main {
		max-width: 760px;
		margin: 0 auto;
		padding: 1.5rem 1rem 4rem;
	}
	h1 {
		font-size: 1.6rem;
		margin-bottom: 1.25rem;
	}
	.card {
		padding: 1.25rem 1.4rem;
		margin-bottom: 1rem;
		border-radius: 14px;
		background: var(--surface);
		border: 1px solid var(--border);
	}
	.card h2 {
		font-size: 1.2rem;
		margin-bottom: 0.4rem;
	}
	.card h3 {
		font-size: 1rem;
		margin: 1rem 0 0.2rem;
		font-family: var(--font-ui);
	}
	.card p {
		margin: 0.4rem 0;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		margin-top: 0.75rem;
	}
	form {
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
		max-width: 22rem;
		margin-top: 0.5rem;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		font-size: 0.92rem;
		font-weight: 500;
	}
	input {
		padding: 0.5rem 0.7rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
	}
	.url {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	code {
		padding: 0.3rem 0.55rem;
		border-radius: 6px;
		background: var(--surface-2);
		font-size: 0.9rem;
		word-break: break-all;
	}
	.small {
		font-size: 0.85rem;
	}
	.error {
		color: #b3261e;
	}
	.ok {
		color: #2e7d32;
	}
	@media (prefers-color-scheme: dark) {
		.error {
			color: #f2b8b5;
		}
		.ok {
			color: #a5d6a7;
		}
	}
</style>
