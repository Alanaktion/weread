<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import type { Snippet } from 'svelte';

	let { actions }: { actions?: Snippet } = $props();

	const path = $derived(page.url.pathname);
	const links = [
		{ href: '/', label: 'Library', match: (p: string) => p === '/' || p.startsWith('/books') },
		{ href: '/favorites', label: 'Favorites', match: (p: string) => p.startsWith('/favorites') },
		{ href: '/browse/authors', label: 'Browse', match: (p: string) => /^\/(browse|authors|series)/.test(p) },
		{ href: '/lists', label: 'Lists', match: (p: string) => p.startsWith('/lists') }
	];

	// Search lives in the header everywhere. Results show in the library view
	// (or in Favorites when searching from there).
	let search = $state('');
	$effect(() => {
		search = page.url.searchParams.get('q') ?? '';
	});
	let timer: ReturnType<typeof setTimeout>;
	function onSearch() {
		clearTimeout(timer);
		timer = setTimeout(() => {
			const inView = path === '/' || path === '/favorites';
			const u = new URL(inView ? page.url.href : new URL('/', page.url.href).href);
			const q = search.trim();
			if (q) u.searchParams.set('q', q);
			else u.searchParams.delete('q');
			if (!q && u.searchParams.get('sort') === 'relevance') u.searchParams.delete('sort');
			goto(u.pathname + u.search, { reset: false, replace: inView });
		}, 250);
	}
</script>

<header class="top">
	<a class="brand" href="/" aria-label="WeRead home">
		<img src="/favicon.svg" alt="" width="28" height="28" />
		<span>WeRead</span>
	</a>
	<nav aria-label="Main">
		{#each links as l}
			<a href={l.href} aria-current={l.match(path) ? 'page' : undefined}>{l.label}</a>
		{/each}
	</nav>
	<label class="search">
		<span class="visually-hidden">Search books</span>
		<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M10 2a8 8 0 0 1 6.32 12.9l5.39 5.4-1.41 1.41-5.4-5.39A8 8 0 1 1 10 2Zm0 2a6 6 0 1 0 0 12 6 6 0 0 0 0-12Z"/></svg>
		<input type="search" placeholder="Search title, author, series, tags…" bind:value={search} oninput={onSearch} />
	</label>
	{@render actions?.()}
</header>

<style>
	.top {
		position: sticky;
		top: 0;
		z-index: 10;
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.7rem max(1rem, env(safe-area-inset-left));
		background: color-mix(in srgb, var(--bg) 88%, transparent);
		backdrop-filter: blur(10px);
		border-bottom: 1px solid var(--border);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		text-decoration: none;
		font-family: var(--font-serif);
		font-weight: 700;
		font-size: 1.25rem;
	}
	nav {
		display: flex;
		gap: 0.15rem;
	}
	nav a {
		padding: 0.4rem 0.75rem;
		border-radius: 999px;
		text-decoration: none;
		color: var(--muted);
		font-weight: 500;
		font-size: 0.95rem;
	}
	nav a:hover {
		color: var(--text);
		background: var(--surface-2);
	}
	nav a[aria-current='page'] {
		color: var(--text);
		background: var(--surface-2);
	}
	.search {
		flex: 1;
		max-width: 520px;
		margin-left: auto;
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0 0.9rem;
		height: 42px;
		border-radius: 999px;
		background: var(--surface);
		border: 1px solid var(--border);
	}
	.search:focus-within {
		border-color: var(--focus);
	}
	.search svg {
		width: 18px;
		color: var(--muted);
		flex: none;
	}
	.search input {
		flex: 1;
		min-width: 0;
		border: 0;
		background: transparent;
		outline: none;
	}
	@media (max-width: 760px) {
		.top {
			flex-wrap: wrap;
			gap: 0.5rem 0.75rem;
		}
		.brand span {
			display: none;
		}
		.search {
			order: 10;
			flex-basis: 100%;
			max-width: none;
			height: 40px;
		}
		nav {
			flex: 1;
		}
	}
</style>
