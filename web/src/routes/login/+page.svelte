<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';

	// Sign in, or on a new server create the admin account.
	const setup = $derived(session.setup);
	let username = $state('');
	let password = $state('');
	let confirm = $state('');
	let busy = $state(false);
	let error = $state('');

	function next() {
		const n = page.url.searchParams.get('next') ?? '/';
		return n.startsWith('/') && !n.startsWith('//') && !n.startsWith('/login') ? n : '/';
	}

	$effect(() => {
		if (session.user) goto(next(), { replaceState: true });
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		if (setup && password !== confirm) {
			error = "The passwords don't match.";
			return;
		}
		busy = true;
		try {
			const r = setup ? await api.setup(username, password) : await api.login(username, password);
			session.user = r.user;
			session.setup = false;
		} catch (err) {
			error = (err as Error).message;
			password = setup ? password : '';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{setup ? 'Set up' : 'Sign in'} · WeRead</title></svelte:head>

<main>
	<form class="card" onsubmit={submit}>
		<div class="brand">
			<img src="/favicon.svg" alt="" width="40" height="40" />
			<h1>WeRead</h1>
		</div>
		{#if setup}
			<p class="intro">Welcome! Create the admin account. Your reading progress, favorites and lists so far will be kept on it.</p>
		{/if}
		<label>
			Username
			<!-- svelte-ignore a11y_autofocus -->
			<input bind:value={username} autocomplete="username" autocapitalize="none" spellcheck="false" required autofocus />
		</label>
		<label>
			Password
			<input type="password" bind:value={password} autocomplete={setup ? 'new-password' : 'current-password'} required minlength={setup ? 8 : undefined} />
		</label>
		{#if setup}
			<label>
				Confirm password
				<input type="password" bind:value={confirm} autocomplete="new-password" required />
			</label>
			<p class="hint muted">At least 8 characters.</p>
		{/if}
		{#if error}<p class="error" role="alert">{error}</p>{/if}
		<button class="btn primary" type="submit" disabled={busy}>{setup ? 'Create admin account' : 'Sign in'}</button>
	</form>
</main>

<style>
	main {
		min-height: 100vh;
		display: grid;
		place-items: center;
		padding: 1rem;
	}
	.card {
		width: min(100%, 24rem);
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		padding: 2rem 1.75rem;
		border-radius: 16px;
		background: var(--surface);
		border: 1px solid var(--border);
		box-shadow: var(--shadow);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		justify-content: center;
		margin-bottom: 0.25rem;
	}
	h1 {
		font-size: 1.7rem;
	}
	.intro {
		margin: 0;
		color: var(--muted);
		font-size: 0.95rem;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		font-weight: 500;
		font-size: 0.92rem;
	}
	input {
		padding: 0.6rem 0.75rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
	}
	input:focus {
		outline: none;
		border-color: var(--focus);
	}
	.hint {
		margin: -0.4rem 0 0;
		font-size: 0.82rem;
	}
	.error {
		margin: 0;
		color: #b3261e;
		font-size: 0.9rem;
	}
	@media (prefers-color-scheme: dark) {
		.error {
			color: #f2b8b5;
		}
	}
	button {
		margin-top: 0.4rem;
	}
</style>
