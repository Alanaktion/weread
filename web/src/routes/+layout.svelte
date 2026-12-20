<script lang="ts">
	import '../app.css';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import ShortcutHelp from '#lib/ShortcutHelp.svelte';
	import { isAdmin, loadSession, session } from '#lib/session.svelte.ts';
	let { children } = $props();

	// Nothing renders until we know who's signed in; signed-out visitors go
	// to the sign-in page (which also does first-run setup).
	let error = $state('');
	loadSession().catch((e) => (error = (e as Error).message || 'The server could not be reached.'));

	const onLogin = $derived(page.url.pathname === '/login');
	const adminPage = $derived(/^\/(organize|users)(\/|$)/.test(page.url.pathname));
	$effect(() => {
		if (session.loaded && !session.user && !onLogin) {
			const next = page.url.pathname + page.url.search;
			goto('/login' + (next !== '/' ? '?next=' + encodeURIComponent(next) : ''), { replaceState: true });
		}
	});
</script>

{#if error}
	<p class="boot-error">{error} <button class="btn small" onclick={() => location.reload()}>Try again</button></p>
{:else if session.loaded && (session.user || onLogin)}
	{#if session.user}<ShortcutHelp />{/if}
	{#if adminPage && !isAdmin()}
		<p class="boot-error">Only admins can open this page. <a href="/">Back to the library</a></p>
	{:else}
		{@render children()}
	{/if}
{/if}

<style>
	.boot-error {
		margin: 20vh auto;
		max-width: 30rem;
		text-align: center;
		color: var(--muted);
	}
</style>
