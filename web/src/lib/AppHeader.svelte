<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import type { Snippet } from 'svelte';
	import { api, authorNames } from './api.ts';
	import { useShortcuts } from './shortcuts.svelte.ts';
	import { isAdmin, session } from './session.svelte.ts';

	let { actions }: { actions?: Snippet } = $props();

	const path = $derived(page.url.pathname);
	const allLinks = [
		{ href: '/', label: 'Library', match: (p: string) => p === '/' || p.startsWith('/books') },
		{ href: '/favorites', label: 'Favorites', match: (p: string) => p.startsWith('/favorites') },
		{ href: '/browse/authors', label: 'Browse', match: (p: string) => /^\/(browse|authors|series|tags)/.test(p) },
		{ href: '/lists', label: 'Lists', match: (p: string) => p.startsWith('/lists') },
		{ href: '/stats', label: 'Stats', match: (p: string) => p.startsWith('/stats') },
		{ href: '/organize', label: 'Organize', match: (p: string) => p.startsWith('/organize'), admin: true }
	];
	const links = $derived(allLinks.filter((l) => !l.admin || isAdmin()));

	// Account menu: who you are, your account page, users (admins), sign out.
	let menuOpen = $state(false);
	let menuRoot = $state<HTMLElement>();
	async function signOut() {
		await api.logout().catch(() => {});
		location.assign('/login');
	}

	// Search lives in the header everywhere. Typing updates the results in
	// place on the library and favorites views, and a dropdown suggests
	// matching authors, series and books from anywhere.
	let search = $state('');
	$effect(() => {
		search = page.url.searchParams.get('q') ?? '';
	});
	const inView = $derived(path === '/' || path === '/favorites');

	type Item = { kind: 'author' | 'series' | 'tag' | 'book' | 'all'; label: string; sub?: string; href: string };
	let items = $state<Item[]>([]);
	let open = $state(false);
	let active = $state(-1);
	let root = $state<HTMLElement>();
	let ctrl: AbortController | null = null;

	function resultsHref(q: string) {
		const u = new URL(inView ? page.url.href : new URL('/', page.url.href).href);
		if (q) u.searchParams.set('q', q);
		else u.searchParams.delete('q');
		if (!q && u.searchParams.get('sort') === 'relevance') u.searchParams.delete('sort');
		return u.pathname + u.search;
	}

	async function suggest(q: string) {
		ctrl?.abort();
		if (!q) {
			items = [];
			return;
		}
		ctrl = new AbortController();
		try {
			const r = await api.suggest(q, ctrl.signal);
			const next: Item[] = [];
			for (const a of r.authors) next.push({ kind: 'author', label: a.name, sub: `${a.count} books`, href: `/authors/${a.id}` });
			for (const s of r.series) next.push({ kind: 'series', label: s.name, sub: s.detail || `${s.count} books`, href: `/series/${s.id}` });
			for (const t of r.tags ?? [])
				next.push({ kind: 'tag', label: t.name, sub: `${t.count} books`, href: `/?tag=${t.id}&label=${encodeURIComponent(t.name)}` });
			for (const b of r.books) next.push({ kind: 'book', label: b.title, sub: authorNames(b), href: `/books/${b.id}` });
			next.push({ kind: 'all', label: `Search for “${q}”`, href: resultsHref(q) });
			items = next;
			active = -1;
		} catch {
			/* aborted or failed: keep previous suggestions */
		}
	}

	let timer: ReturnType<typeof setTimeout>;
	let sTimer: ReturnType<typeof setTimeout>;
	function onSearch() {
		open = true;
		const q = search.trim();
		clearTimeout(sTimer);
		sTimer = setTimeout(() => suggest(q), 120);
		if (!inView) return;
		clearTimeout(timer);
		timer = setTimeout(() => goto(resultsHref(q), { reset: false, replace: true }), 300);
	}

	function choose(i: number) {
		const q = search.trim();
		const it = items[i];
		open = false;
		goto(it ? it.href : resultsHref(q));
	}

	function onKey(e: KeyboardEvent) {
		if (e.key === 'ArrowDown') {
			e.preventDefault();
			open = true;
			active = Math.min(items.length - 1, active + 1);
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			active = Math.max(-1, active - 1);
		} else if (e.key === 'Enter') {
			e.preventDefault();
			clearTimeout(timer);
			choose(active);
		} else if (e.key === 'Escape') {
			open = false;
		}
	}

	// "/" focuses search from anywhere, like most sites with a search box.
	let input = $state<HTMLInputElement>();
	useShortcuts('General', [
		{
			keys: ['/'],
			label: 'Search',
			run: () => {
				input?.focus();
				input?.select();
			}
		}
	]);

	// On narrow screens the nav scrolls sideways: keep the current section
	// in view and fade the edges that have more links past them.
	let nav = $state<HTMLElement>();
	let fadeStart = $state(false);
	let fadeEnd = $state(false);
	function updateFades() {
		if (!nav) return;
		fadeStart = nav.scrollLeft > 2;
		fadeEnd = nav.scrollLeft + nav.clientWidth < nav.scrollWidth - 2;
	}
	$effect(() => {
		void path;
		const cur = nav?.querySelector<HTMLElement>('[aria-current="page"]');
		if (nav && cur && nav.scrollWidth > nav.clientWidth) {
			const l = cur.offsetLeft - nav.offsetLeft;
			if (l < nav.scrollLeft || l + cur.offsetWidth > nav.scrollLeft + nav.clientWidth) {
				nav.scrollLeft = l - (nav.clientWidth - cur.offsetWidth) / 2;
			}
		}
		updateFades();
	});

	const groups: Record<Item['kind'], string> = { author: 'Authors', series: 'Series', tag: 'Tags', book: 'Books', all: '' };
	const tips = ['author:', 'series:', 'tag:', 'is:unread', 'is:favorite', 'format:epub', 'lang:en', 'words:>100k', 'size:<5mb'];
</script>

<svelte:window onresize={updateFades} />

<header class="top">
	<a class="brand" href="/" aria-label="WeRead home">
		<img src="/favicon.svg" alt="" width="28" height="28" />
		<span>WeRead</span>
	</a>
	<nav aria-label="Main" bind:this={nav} onscroll={updateFades} class:fade-start={fadeStart} class:fade-end={fadeEnd}>
		{#each links as l}
			<a href={l.href} aria-current={l.match(path) ? 'page' : undefined}>{l.label}</a>
		{/each}
	</nav>
	<div class="search-wrap" bind:this={root} onfocusout={(e) => !root?.contains(e.relatedTarget as Node) && (open = false)}>
		<label class="search">
			<span class="visually-hidden">Search books</span>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M10 2a8 8 0 0 1 6.32 12.9l5.39 5.4-1.41 1.41-5.4-5.39A8 8 0 1 1 10 2Zm0 2a6 6 0 1 0 0 12 6 6 0 0 0 0-12Z"/></svg>
			<input
				type="search"
				bind:this={input}
				aria-keyshortcuts="/"
				placeholder="Search title, author, series, tags…"
				bind:value={search}
				oninput={onSearch}
				onkeydown={onKey}
				onfocus={() => (open = true)}
				role="combobox"
				aria-expanded={open}
				aria-controls="search-suggestions"
				aria-autocomplete="list"
				aria-activedescendant={active >= 0 ? `sugg-${active}` : undefined}
			/>
		</label>
		{#if open}
			<div class="dropdown" id="search-suggestions" role="listbox">
				{#if search.trim() && items.length}
					{#each items as it, i}
						{#if it.kind !== 'all' && (i === 0 || items[i - 1].kind !== it.kind)}
							<div class="group">{groups[it.kind]}</div>
						{/if}
						<a
							id="sugg-{i}"
							role="option"
							aria-selected={i === active}
							class:all={it.kind === 'all'}
							href={it.href}
							onmousedown={(e) => e.preventDefault()}
							onclick={(e) => {
								e.preventDefault();
								choose(i);
							}}
						>
							<span class="label">{it.label}</span>
							{#if it.sub}<span class="sub">{it.sub}</span>{/if}
						</a>
					{/each}
				{/if}
				<div class="tips">
					<span>Filters:</span>
					{#each tips as t}
						<button
							type="button"
							onmousedown={(e) => e.preventDefault()}
							onclick={() => {
								search = (search.trim() + ' ' + t).trim();
								if (!t.endsWith(':')) onSearch();
							}}>{t}</button
						>
					{/each}
				</div>
			</div>
		{/if}
	</div>
	{@render actions?.()}
	{#if session.user}
		<div class="account" bind:this={menuRoot} onfocusout={(e) => !menuRoot?.contains(e.relatedTarget as Node) && (menuOpen = false)}>
			<button
				class="avatar"
				aria-haspopup="menu"
				aria-expanded={menuOpen}
				title={session.user.username}
				onclick={() => (menuOpen = !menuOpen)}
				onkeydown={(e) => e.key === 'Escape' && (menuOpen = false)}
			>
				<span aria-hidden="true">{session.user.username.slice(0, 1).toUpperCase()}</span>
				<span class="visually-hidden">Account menu for {session.user.username}</span>
			</button>
			{#if menuOpen}
				<div class="menu" role="menu" tabindex="-1" onkeydown={(e) => e.key === 'Escape' && (menuOpen = false)}>
					<div class="who">
						<strong>{session.user.username}</strong>
						<span class="muted">{session.user.admin ? 'Admin' : 'Reader'}</span>
					</div>
					<a role="menuitem" href="/account" onclick={() => (menuOpen = false)}>Account &amp; reading apps</a>
					{#if isAdmin() && session.user.via !== 'off'}
						<a role="menuitem" href="/users" onclick={() => (menuOpen = false)}>Users</a>
					{/if}
					{#if session.user.via === 'session'}
						<button role="menuitem" onclick={signOut}>Sign out</button>
					{/if}
				</div>
			{/if}
		</div>
	{/if}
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
	.search-wrap {
		position: relative;
		flex: 1;
		max-width: 520px;
		margin-left: auto;
	}
	.search {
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
	.dropdown {
		position: absolute;
		top: calc(100% + 6px);
		left: 0;
		right: 0;
		z-index: 30;
		padding: 0.4rem;
		border-radius: 14px;
		background: var(--surface);
		border: 1px solid var(--border);
		box-shadow: 0 12px 40px rgb(0 0 0 / 0.18);
		max-height: min(70vh, 560px);
		overflow: auto;
	}
	.group {
		font-size: 0.72rem;
		font-weight: 700;
		text-transform: uppercase;
		letter-spacing: 0.05em;
		color: var(--muted);
		padding: 0.5rem 0.6rem 0.2rem;
	}
	.dropdown a {
		display: flex;
		align-items: baseline;
		gap: 0.6rem;
		padding: 0.45rem 0.6rem;
		border-radius: 8px;
		text-decoration: none;
	}
	.dropdown a[aria-selected='true'],
	.dropdown a:hover {
		background: var(--surface-2);
	}
	.dropdown a.all {
		margin-top: 0.25rem;
		border-top: 1px solid var(--border);
		border-radius: 0 0 8px 8px;
		color: var(--accent);
		font-weight: 600;
	}
	.label {
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.sub {
		font-size: 0.8rem;
		color: var(--muted);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		flex: 1;
		min-width: 0;
	}
	.tips {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.3rem;
		padding: 0.5rem 0.5rem 0.3rem;
		font-size: 0.78rem;
		color: var(--muted);
	}
	.tips button {
		border: 1px solid var(--border);
		background: var(--bg);
		border-radius: 999px;
		padding: 0.1rem 0.55rem;
		font-family: ui-monospace, monospace;
		font-size: 0.75rem;
		cursor: pointer;
	}
	.account {
		position: relative;
		flex: none;
	}
	.avatar {
		width: 36px;
		height: 36px;
		border-radius: 50%;
		border: 1px solid var(--border);
		background: var(--surface-2);
		font-weight: 700;
		cursor: pointer;
		display: grid;
		place-items: center;
	}
	.avatar:hover,
	.avatar[aria-expanded='true'] {
		border-color: var(--focus);
	}
	.menu {
		position: absolute;
		right: 0;
		top: calc(100% + 6px);
		z-index: 30;
		min-width: 13rem;
		padding: 0.35rem;
		border-radius: 12px;
		background: var(--surface);
		border: 1px solid var(--border);
		box-shadow: 0 12px 40px rgb(0 0 0 / 0.18);
		display: flex;
		flex-direction: column;
	}
	.menu .who {
		display: flex;
		flex-direction: column;
		padding: 0.45rem 0.65rem 0.55rem;
		border-bottom: 1px solid var(--border);
		margin-bottom: 0.25rem;
		font-size: 0.9rem;
	}
	.menu a,
	.menu button {
		display: block;
		text-align: left;
		padding: 0.45rem 0.65rem;
		border-radius: 8px;
		border: 0;
		background: none;
		text-decoration: none;
		font-size: 0.92rem;
		cursor: pointer;
	}
	.menu a:hover,
	.menu button:hover {
		background: var(--surface-2);
	}
	@media (max-width: 760px) {
		.top {
			flex-wrap: wrap;
			gap: 0.5rem 0.75rem;
		}
		.brand span {
			display: none;
		}
		.search-wrap {
			order: 10;
			flex-basis: 100%;
			max-width: none;
		}
		.search {
			height: 40px;
		}
		nav {
			flex: 1;
			min-width: 0;
			overflow-x: auto;
			scrollbar-width: none;
		}
		nav a {
			padding: 0.4rem 0.6rem;
			white-space: nowrap;
		}
		nav.fade-end {
			mask-image: linear-gradient(to right, #000 calc(100% - 28px), transparent);
		}
		nav.fade-start {
			mask-image: linear-gradient(to left, #000 calc(100% - 28px), transparent);
		}
		nav.fade-start.fade-end {
			mask-image: linear-gradient(to right, transparent, #000 28px, #000 calc(100% - 28px), transparent);
		}
	}
</style>
