<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, type Book, type Stats, type ScanStatus } from '#lib/api.ts';
	import BookCard from '#lib/BookCard.svelte';

	const PAGE = 60;
	const params = $derived(page.url.searchParams);
	const q = $derived(params.get('q') ?? '');
	const sort = $derived(params.get('sort') ?? (q ? 'relevance' : 'title'));
	const status = $derived(params.get('status') ?? '');
	const author = $derived(params.get('author') ?? '');
	const series = $derived(params.get('series') ?? '');
	const tag = $derived(params.get('tag') ?? '');
	const label = $derived(params.get('label') ?? '');
	const filtered = $derived(Boolean(q || status || author || series || tag));

	let books = $state<Book[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let error = $state('');
	let reading = $state<Book[]>([]);
	let stats = $state<Stats | null>(null);
	let scan = $state<ScanStatus | null>(null);
	let search = $state('');

	let reqId = 0;
	async function load(offset = 0) {
		const id = ++reqId;
		loading = true;
		error = '';
		try {
			const res = await api.books({ q, sort, status, author, series, tag, limit: PAGE, offset });
			if (id !== reqId) return;
			books = offset ? [...books, ...res.books] : res.books;
			total = res.total;
		} catch (e) {
			if (id === reqId) error = (e as Error).message;
		} finally {
			if (id === reqId) loading = false;
		}
	}

	$effect(() => {
		// Re-run whenever the URL filters change.
		void [q, sort, status, author, series, tag];
		search = q;
		load();
	});

	$effect(() => {
		api.books({ status: 'reading', sort: 'recent', limit: 12 }).then((r) => (reading = r.books)).catch(() => {});
		api.stats().then((s) => (stats = s)).catch(() => {});
		api.scanStatus().then((s) => (scan = s)).catch(() => {});
	});

	function setParam(changes: Record<string, string | null>) {
		const u = new URL(page.url.href);
		for (const [k, v] of Object.entries(changes)) {
			if (v === null || v === '') u.searchParams.delete(k);
			else u.searchParams.set(k, v);
		}
		goto(u.pathname + u.search, { reset: false, replace: 'q' in changes });
	}

	let timer: ReturnType<typeof setTimeout>;
	function onSearch() {
		clearTimeout(timer);
		timer = setTimeout(() => setParam({ q: search.trim() || null }), 250);
	}

	async function rescan() {
		scan = await api.startScan();
		const poll = setInterval(async () => {
			scan = await api.scanStatus();
			if (!scan.running) {
				clearInterval(poll);
				load();
				api.stats().then((s) => (stats = s));
			}
		}, 1000);
	}

	// Infinite scroll.
	let sentinel = $state<HTMLElement>();
	$effect(() => {
		if (!sentinel) return;
		const io = new IntersectionObserver((entries) => {
			if (entries[0].isIntersecting && !loading && books.length < total) load(books.length);
		}, { rootMargin: '600px' });
		io.observe(sentinel);
		return () => io.disconnect();
	});

	const statuses = [
		['', 'All'],
		['reading', 'Reading'],
		['unread', 'Unread'],
		['finished', 'Finished']
	];
</script>

<svelte:head><title>{q ? `“${q}” · WeRead` : 'WeRead'}</title></svelte:head>

<header class="top">
	<a class="brand" href="/" onclick={() => (search = '')}>
		<img src="/favicon.svg" alt="" width="28" height="28" />
		<span>WeRead</span>
	</a>
	<label class="search">
		<span class="visually-hidden">Search books</span>
		<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M10 2a8 8 0 0 1 6.32 12.9l5.39 5.4-1.41 1.41-5.4-5.39A8 8 0 1 1 10 2Zm0 2a6 6 0 1 0 0 12 6 6 0 0 0 0-12Z"/></svg>
		<input type="search" placeholder="Search title, author, series, tags…" bind:value={search} oninput={onSearch} />
	</label>
	<button class="icon-btn" title={scan?.running ? 'Scanning…' : 'Rescan library'} onclick={rescan} disabled={scan?.running}>
		<svg viewBox="0 0 24 24" class:spin={scan?.running} aria-hidden="true"><path fill="currentColor" d="M12 4a8 8 0 0 1 7.75 6h-2.08A6 6 0 0 0 6.34 7.76L9 10.4H2v-7l2.93 2.93A8 8 0 0 1 12 4Zm-7.75 10h2.08a6 6 0 0 0 11.33 2.24L15 13.6h7v7l-2.93-2.93A8 8 0 0 1 4.25 14Z"/></svg>
		<span class="visually-hidden">Rescan library</span>
	</button>
</header>

<main>
	{#if !filtered && reading.length}
		<section class="shelf">
			<h2>Continue reading</h2>
			<div class="row">
				{#each reading as book (book.id)}
					<div class="row-item"><BookCard {book} eager /></div>
				{/each}
			</div>
		</section>
	{/if}

	<section>
		<div class="toolbar">
			<h2>
				{#if q}Results for “{q}”{:else if label}{label}{:else}Library{/if}
				<span class="count muted">{total.toLocaleString()}</span>
			</h2>
			{#if author || series || tag}
				<button class="btn" onclick={() => setParam({ author: null, series: null, tag: null, label: null })}>Clear filter ✕</button>
			{/if}
			<div class="spacer"></div>
			<div class="chips" role="group" aria-label="Reading status">
				{#each statuses as [value, name]}
					<button class="chip" aria-pressed={status === value} onclick={() => setParam({ status: value || null })}>{name}</button>
				{/each}
			</div>
			<label class="sort">
				<span class="visually-hidden">Sort by</span>
				<select value={sort} onchange={(e) => setParam({ sort: e.currentTarget.value })}>
					{#if q}<option value="relevance">Best match</option>{/if}
					<option value="title">Title</option>
					<option value="author">Author</option>
					<option value="series">Series</option>
					<option value="added">Recently added</option>
					<option value="recent">Recently read</option>
				</select>
			</label>
		</div>

		{#if error}
			<p class="empty">Couldn't load books: {error}</p>
		{:else if !loading && books.length === 0}
			<div class="empty">
				{#if filtered}
					<p>No books match.</p>
				{:else if stats && stats.sources === 0}
					<p>No library configured yet.</p>
					<p class="muted">Start the server with <code>WEREAD_LIBRARY=/path/to/books</code>.</p>
				{:else if scan?.running}
					<p>Scanning your library…</p>
				{:else}
					<p>No books found in your library folder yet.</p>
					<p class="muted">Supported now: EPUB, MOBI/AZW3, FB2 and TXT.</p>
				{/if}
			</div>
		{/if}

		<div class="grid">
			{#each books as book, i (book.id)}
				<BookCard {book} eager={i < 12} />
			{/each}
		</div>
		<div bind:this={sentinel} class="sentinel">
			{#if loading && books.length}<span class="muted">Loading…</span>{/if}
		</div>
	</section>
</main>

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
	.search {
		flex: 1;
		max-width: 560px;
		margin-inline: auto;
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
	.spin {
		animation: spin 1s linear infinite;
	}
	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}
	main {
		max-width: 1400px;
		margin: 0 auto;
		padding: 1.5rem 1rem 4rem;
	}
	section + section {
		margin-top: 2.5rem;
	}
	h2 {
		font-size: 1.4rem;
	}
	.count {
		font-family: var(--font-ui);
		font-size: 0.9rem;
		font-weight: 400;
		margin-left: 0.3rem;
	}
	.shelf h2 {
		margin-bottom: 1rem;
	}
	.row {
		display: grid;
		grid-auto-flow: column;
		grid-auto-columns: 132px;
		gap: 1.25rem;
		overflow-x: auto;
		padding-bottom: 0.5rem;
		scroll-snap-type: x proximity;
	}
	.row-item {
		scroll-snap-align: start;
	}
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem;
		margin-bottom: 1.25rem;
	}
	.spacer {
		flex: 1;
	}
	.chips {
		display: flex;
		gap: 0.25rem;
		padding: 3px;
		border-radius: 999px;
		background: var(--surface-2);
	}
	.chip {
		border: 0;
		background: transparent;
		padding: 0.3rem 0.8rem;
		border-radius: 999px;
		cursor: pointer;
		font-size: 0.88rem;
	}
	.chip[aria-pressed='true'] {
		background: var(--surface);
		box-shadow: var(--shadow);
		font-weight: 600;
	}
	.sort select {
		padding: 0.4rem 0.6rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--surface);
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(130px, 1fr));
		gap: 1.75rem 1.25rem;
	}
	.empty {
		text-align: center;
		padding: 3rem 1rem;
	}
	.empty p {
		margin: 0.25rem 0;
	}
	.sentinel {
		height: 3rem;
		display: grid;
		place-items: center;
	}
	@media (max-width: 600px) {
		.brand span {
			display: none;
		}
		.grid {
			grid-template-columns: repeat(auto-fill, minmax(100px, 1fr));
			gap: 1.25rem 0.9rem;
		}
		.row {
			grid-auto-columns: 104px;
		}
	}
</style>
