<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, bookCoverUrl, type Facet, type FacetKind } from './api.ts';
	import AppHeader from './AppHeader.svelte';
	import { useShortcuts } from './shortcuts.svelte.ts';

	// A browsable, searchable index of authors or series with an A-Z bar.
	let { kind }: { kind: FacetKind } = $props();

	const PAGE = 200;
	const letters = ['#', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'];
	const params = $derived(page.url.searchParams);
	const letter = $derived(params.get('letter') ?? '');
	const sort = $derived((params.get('sort') ?? 'name') as 'name' | 'count');
	const q = $derived(params.get('q') ?? '');

	useShortcuts('Browse', [
		{ keys: ['1', '2', '3'], show: ['1–3'], label: 'Authors, series, tags', run: (e) => void goto(`/browse/${['authors', 'series', 'tags'][Number(e.key) - 1]}`) },
		{ keys: ['f'], label: 'Filter', run: () => document.querySelector<HTMLElement>('input.filter')?.focus() },
		{ keys: ['o'], label: 'Sort A–Z / most books', run: () => set({ sort: sort === 'name' ? 'count' : null }) }
	]);

	let items = $state<Facet[]>([]);
	let total = $state(-1);
	let loading = $state(false);
	let filter = $state('');
	let gen = 0;

	async function load(offset: number) {
		const g = gen;
		loading = true;
		try {
			const res = await api.facets(kind, { q, letter, sort, limit: PAGE, offset });
			if (g !== gen) return;
			items = offset ? [...items, ...res.items] : res.items;
			total = res.total;
		} finally {
			if (g === gen) loading = false;
		}
	}
	$effect(() => {
		void [kind, letter, sort, q];
		gen++;
		items = [];
		total = -1;
		filter = q;
		load(0);
	});

	function set(changes: Record<string, string | null>) {
		const u = new URL(page.url.href);
		for (const [k, v] of Object.entries(changes)) {
			if (!v) u.searchParams.delete(k);
			else u.searchParams.set(k, v);
		}
		goto(u.pathname + u.search, { reset: false, replace: true });
	}
	let timer: ReturnType<typeof setTimeout>;
	function onFilter() {
		clearTimeout(timer);
		timer = setTimeout(() => set({ q: filter.trim() || null, letter: null }), 250);
	}

	let sentinel = $state<HTMLElement>();
	$effect(() => {
		if (!sentinel) return;
		const io = new IntersectionObserver(
			(e) => {
				if (e[0].isIntersecting && !loading && items.length < total) load(items.length);
			},
			{ rootMargin: '600px' }
		);
		io.observe(sentinel);
		return () => io.disconnect();
	});

	const noun = $derived(kind);
	const titles: Record<FacetKind, string> = { authors: 'Authors', series: 'Series', tags: 'Tags' };
	const hrefFor = (f: Facet) =>
		kind === 'authors'
			? `/authors/${f.id}`
			: kind === 'series'
				? `/series/${f.id}`
				: `/?tag=${f.id}&label=${encodeURIComponent(f.name)}`;
	const initials = (name: string) =>
		name
			.split(/\s+/)
			.filter(Boolean)
			.slice(0, 2)
			.map((w) => w[0])
			.join('')
			.toUpperCase();
</script>

<svelte:head><title>{titles[kind]} · WeRead</title></svelte:head>

<AppHeader />

<main>
	<div class="tabs" role="tablist">
		<a href="/browse/authors" role="tab" aria-selected={kind === 'authors'}>Authors</a>
		<a href="/browse/series" role="tab" aria-selected={kind === 'series'}>Series</a>
		<a href="/browse/tags" role="tab" aria-selected={kind === 'tags'}>Tags</a>
	</div>

	<div class="toolbar">
		<input class="filter" type="search" placeholder="Filter {noun}…" bind:value={filter} oninput={onFilter} aria-label="Filter {noun}" />
		{#if total >= 0}<span class="muted count">{total.toLocaleString()} {noun}</span>{/if}
		<div class="spacer"></div>
		<div class="seg" role="group" aria-label="Sort">
			<button aria-pressed={sort === 'name'} onclick={() => set({ sort: null })}>A–Z</button>
			<button aria-pressed={sort === 'count'} onclick={() => set({ sort: 'count' })}>Most books</button>
		</div>
	</div>

	<nav class="az" aria-label="Jump to letter">
		<button aria-pressed={!letter} onclick={() => set({ letter: null })}>All</button>
		{#each letters as l}
			<button aria-pressed={letter === l} onclick={() => set({ letter: l, q: null })}>{l}</button>
		{/each}
	</nav>

	{#if total === 0}
		<p class="empty muted">No {noun} found.</p>
	{/if}

	<ul class="grid">
		{#each items as f (f.id)}
			<li>
				<a href={hrefFor(f)}>
					<span class="thumb" class:round={kind === 'authors'}>
						{#if f.coverBookId}
							<img src={bookCoverUrl(f.coverBookId)} alt="" loading="lazy" />
						{:else}
							<span class="initials">{initials(f.name)}</span>
						{/if}
					</span>
					<span class="text">
						<span class="name">{f.name}</span>
						<span class="muted sub">
							{f.count} book{f.count === 1 ? '' : 's'}{#if f.detail}{` · ${f.detail}`}{/if}
						</span>
					</span>
				</a>
			</li>
		{/each}
	</ul>
	<div bind:this={sentinel} class="sentinel">{#if loading}<span class="muted">Loading…</span>{/if}</div>
</main>

<style>
	main {
		max-width: 1200px;
		margin: 0 auto;
		padding: 1.25rem 1rem 4rem;
	}
	.tabs {
		display: flex;
		gap: 1.5rem;
		border-bottom: 1px solid var(--border);
		margin-bottom: 1.25rem;
	}
	.tabs a {
		padding: 0.5rem 0;
		text-decoration: none;
		font-family: var(--font-serif);
		font-size: 1.35rem;
		font-weight: 600;
		color: var(--muted);
		border-bottom: 2px solid transparent;
		margin-bottom: -1px;
	}
	.tabs a[aria-selected='true'] {
		color: var(--text);
		border-color: var(--accent);
	}
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem;
		margin-bottom: 0.75rem;
	}
	.filter {
		padding: 0.5rem 0.9rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		width: 16rem;
		max-width: 100%;
	}
	.count {
		font-size: 0.9rem;
	}
	.spacer {
		flex: 1;
	}
	.seg {
		display: flex;
		border: 1px solid var(--border);
		border-radius: 999px;
		overflow: hidden;
	}
	.seg button {
		border: 0;
		background: var(--surface);
		padding: 0.35rem 0.9rem;
		cursor: pointer;
		font-size: 0.88rem;
	}
	.seg button[aria-pressed='true'] {
		background: var(--surface-2);
		font-weight: 600;
	}
	.az {
		display: flex;
		flex-wrap: wrap;
		gap: 2px;
		margin-bottom: 1.25rem;
	}
	.az button {
		min-width: 30px;
		height: 30px;
		border: 0;
		border-radius: 6px;
		background: transparent;
		cursor: pointer;
		font-size: 0.85rem;
		font-weight: 600;
		color: var(--muted);
	}
	.az button:hover {
		background: var(--surface-2);
		color: var(--text);
	}
	.az button[aria-pressed='true'] {
		background: var(--accent);
		color: var(--accent-text);
	}
	.grid {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
		gap: 0.5rem 1rem;
	}
	.grid a {
		display: flex;
		align-items: center;
		gap: 0.8rem;
		padding: 0.5rem;
		border-radius: 10px;
		text-decoration: none;
	}
	.grid a:hover {
		background: var(--surface-2);
	}
	.thumb {
		flex: none;
		width: 44px;
		height: 60px;
		border-radius: 4px;
		overflow: hidden;
		background: var(--surface-2);
		display: grid;
		place-items: center;
		box-shadow: var(--shadow);
	}
	.thumb.round {
		width: 52px;
		height: 52px;
		border-radius: 50%;
	}
	.thumb img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.initials {
		font-family: var(--font-serif);
		font-weight: 700;
		color: var(--muted);
	}
	.text {
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.name {
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.sub {
		font-size: 0.82rem;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.empty {
		text-align: center;
		padding: 2rem;
	}
	.sentinel {
		height: 3rem;
		display: grid;
		place-items: center;
	}
</style>
