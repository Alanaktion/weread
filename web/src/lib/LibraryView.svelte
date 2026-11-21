<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { onDestroy } from 'svelte';
	import { SvelteMap, SvelteSet } from 'svelte/reactivity';
	import { api, toParams, type Book, type Stats, type ScanStatus, type ListQuery, type Jump, type ViewFacets } from './api.ts';
	import BookCard from './BookCard.svelte';
	import AppHeader from './AppHeader.svelte';
	import Shelf from './Shelf.svelte';
	import BulkBar from './BulkBar.svelte';
	import type { Home } from './api.ts';

	let {
		title = 'Library',
		base = {},
		defaultSort = 'title',
		home = false,
		empty,
		toolbar,
		smart = true,
		statusFilter = true
	}: {
		title?: string;
		/** Fixed filters for this view, e.g. { favorite: 1 }. */
		base?: Omit<ListQuery, 'limit' | 'offset' | 'total'>;
		defaultSort?: string;
		/** The home view shows shelves (continue reading, up next, ...) above the grid. */
		home?: boolean;
		empty?: import('svelte').Snippet;
		/** Extra controls next to the view's title. */
		toolbar?: import('svelte').Snippet;
		/** Offer "Save as smart list" for filtered views. */
		smart?: boolean;
		/** Show the reading-status chips (off when the view fixes a status). */
		statusFilter?: boolean;
	} = $props();

	// The library grid is virtualized: only rows near the viewport are in the
	// DOM, and pages of books are fetched by offset as they scroll into view.
	// This keeps a 100K-book library as light as a 100-book one, and the
	// scrollbar reflects the whole library so you can jump anywhere.
	const PAGE = 120;
	const META_H = 68; // must match BookCard's fixed text height
	const GAP_X = 20;
	const GAP_Y = 28;

	const params = $derived(page.url.searchParams);
	const q = $derived(params.get('q') ?? '');
	const sort = $derived(params.get('sort') ?? (q ? 'relevance' : defaultSort));
	const status = $derived(params.get('status') ?? '');
	const author = $derived(params.get('author') ?? '');
	const series = $derived(params.get('series') ?? '');
	const tag = $derived(params.get('tag') ?? '');
	const format = $derived(params.get('format') ?? '');
	const lang = $derived(params.get('lang') ?? '');
	const label = $derived(params.get('label') ?? '');
	const filtered = $derived(Boolean(q || status || author || series || tag || format || lang));
	const viewQuery = $derived({ ...base, q, sort, status, author, series, tag, format, lang });
	const filterKey = $derived(JSON.stringify(viewQuery));

	let total = $state(-1);
	let error = $state('');
	const books = new SvelteMap<number, Book>(); // index -> book
	let loaded = new Set<number>(); // page numbers fetched for the current filter
	let generation = 0;

	let shelves = $state<Home | null>(null);
	let stats = $state<Stats | null>(null);
	let scan = $state<ScanStatus | null>(null);

	// --- layout ---------------------------------------------------------
	let gridEl = $state<HTMLElement>();
	let width = $state(0);
	let scrollY = $state(0);
	let viewH = $state(800);
	let gridTop = $state(0);

	const minCard = $derived(width && width < 560 ? 100 : 132);
	const cols = $derived(Math.max(2, Math.floor((width + GAP_X) / (minCard + GAP_X))));
	const cardW = $derived(width ? (width - GAP_X * (cols - 1)) / cols : minCard);
	const rowH = $derived(cardW * 1.5 + META_H + GAP_Y);
	const rows = $derived(total > 0 ? Math.ceil(total / cols) : 0);
	const firstRow = $derived(Math.max(0, Math.floor((scrollY - gridTop) / rowH) - 2));
	const lastRow = $derived(Math.min(rows - 1, Math.ceil((scrollY + viewH - gridTop) / rowH) + 2));
	const visible = $derived.by(() => {
		const out: number[] = [];
		for (let i = firstRow * cols; i < Math.min(total, (lastRow + 1) * cols); i++) out.push(i);
		return out;
	});

	function measure() {
		scrollY = window.scrollY;
		viewH = window.innerHeight;
		if (gridEl) gridTop = gridEl.getBoundingClientRect().top + window.scrollY;
	}

	// --- data -----------------------------------------------------------
	function query(offset: number, withTotal: boolean) {
		return api.books({ ...viewQuery, limit: PAGE, offset, total: withTotal ? 1 : undefined });
	}

	async function fetchPage(n: number, gen: number, withTotal = false) {
		loaded.add(n);
		try {
			const res = await query(n * PAGE, withTotal);
			if (gen !== generation) return;
			if (withTotal) total = res.total;
			res.books.forEach((b, i) => books.set(n * PAGE + i, b));
			error = '';
		} catch (e) {
			if (gen !== generation) return;
			loaded.delete(n);
			error = (e as Error).message;
		}
	}

	// New filter: start over.
	$effect(() => {
		void filterKey;
		generation++;
		books.clear();
		loaded = new Set();
		total = -1;
		fetchPage(0, generation, true);
	});

	// Fetch whatever pages the viewport needs.
	$effect(() => {
		if (total <= 0) return;
		const gen = generation;
		const pages = new Set(visible.map((i) => Math.floor(i / PAGE)));
		for (const n of pages) if (!loaded.has(n)) fetchPage(n, gen);
	});

	/** Re-fetch the count and the visible pages without clearing the grid. */
	function refresh() {
		const gen = ++generation;
		loaded = new Set();
		const pages = new Set([0, ...visible.map((i) => Math.floor(i / PAGE))]);
		for (const n of pages) fetchPage(n, gen, n === 0);
		if (jumpable) loadJumps();
	}

	function loadShelf() {
		if (!home) {
			api.stats().then((s) => (stats = s)).catch(() => {});
			return;
		}
		api.home().then((h) => (shelves = h)).catch(() => {});
		api.stats().then((s) => (stats = s)).catch(() => {});
	}

	// While a scan runs, newly found books appear every couple of seconds.
	let poll: ReturnType<typeof setInterval> | undefined;
	let lastSeen = -1;
	function watchScan() {
		clearInterval(poll);
		poll = setInterval(async () => {
			try {
				scan = await api.scanStatus();
			} catch {
				return;
			}
			const changed = scan.added + scan.updated + scan.missing;
			if (changed !== lastSeen) {
				lastSeen = changed;
				refresh();
				loadShelf();
			}
			if (!scan.running) clearInterval(poll);
		}, 2000);
	}

	$effect(() => {
		loadShelf();
		api.scanStatus().then((s) => {
			scan = s;
			if (s.running) watchScan();
		}).catch(() => {});
	});
	onDestroy(() => clearInterval(poll));

	async function rescan() {
		scan = await api.startScan();
		lastSeen = -1;
		watchScan();
	}

	function setParam(changes: Record<string, string | null>) {
		const u = new URL(page.url.href);
		for (const [k, v] of Object.entries(changes)) {
			if (v === null || v === '') u.searchParams.delete(k);
			else u.searchParams.set(k, v);
		}
		goto(u.pathname + u.search, { reset: false, replace: 'q' in changes });
	}

	$effect(() => {
		// Grid position moves when the shelves appear.
		void shelves;
		void filtered;
		requestAnimationFrame(measure);
	});

	// --- A-Z jump bar ---------------------------------------------------
	// Shown for the title and author sorts on bigger views; each letter
	// scrolls the virtual grid straight to the row holding its first book.
	let jumps = $state<Jump[]>([]);
	const jumpable = $derived((sort === 'title' || sort === 'author') && total >= 60);
	let jumpKey = '';
	function loadJumps() {
		const key = filterKey;
		api.jump(viewQuery)
			.then((j) => key === filterKey && (jumps = j))
			.catch(() => (jumps = []));
	}
	$effect(() => {
		if (!jumpable) return;
		if (jumpKey === filterKey) return;
		jumpKey = filterKey;
		jumps = [];
		loadJumps();
	});
	const gridInView = $derived(scrollY + viewH > gridTop + 160);
	function jumpTo(j: Jump) {
		const row = Math.floor(j.offset / cols);
		window.scrollTo({ top: gridTop + row * rowH - 84 });
	}

	// --- filter chips ---------------------------------------------------
	let facets = $state<ViewFacets | null>(null);
	let facetKey = '';
	$effect(() => {
		// After the first page, so the grid isn't held up by the counts.
		if (total < 0 || facetKey === filterKey) return;
		const key = (facetKey = filterKey);
		api.viewFacets(viewQuery)
			.then((f) => key === filterKey && (facets = f))
			.catch(() => (facets = null));
	});
	const langName = (code: string) => {
		try {
			return new Intl.DisplayNames(undefined, { type: 'language' }).of(code) ?? code;
		} catch {
			return code;
		}
	};
	type Chip = { key: string; value: string; text: string; count?: number; on: boolean };
	const chips = $derived.by(() => {
		const out: Chip[] = [];
		if (!facets) return out;
		const count = (n: number) => (facets!.capped ? undefined : n);
		if (format) out.push({ key: 'format', value: '', text: format.toUpperCase(), on: true });
		else if (facets.formats.length > 1)
			for (const f of facets.formats) out.push({ key: 'format', value: f.value, text: f.value.toUpperCase(), count: count(f.count), on: false });
		if (lang) out.push({ key: 'lang', value: '', text: langName(lang), on: true });
		else if (facets.languages.length > 1)
			for (const l of facets.languages) out.push({ key: 'lang', value: l.value, text: langName(l.value), count: count(l.count), on: false });
		if (!tag)
			for (const t of facets.tags.slice(0, 8))
				if (t.count < total || facets.capped) out.push({ key: 'tag', value: t.value, text: t.label ?? t.value, count: count(t.count), on: false });
		return out;
	});
	function toggleChip(c: Chip) {
		if (c.key === 'tag') setParam({ tag: c.value, label: c.text });
		else setParam({ [c.key]: c.value || null });
	}

	// --- save as smart list ---------------------------------------------
	let saving = $state(false);
	let smartName = $state('');
	async function saveSmart(e: SubmitEvent) {
		e.preventDefault();
		const name = smartName.trim();
		if (!name) return;
		const query = toParams({ q, status, author, series, tag, format, lang, label, sort: params.get('sort') ?? '', favorite: base.favorite });
		try {
			const l = await api.createList(name, '', query.toString());
			saving = false;
			smartName = '';
			goto(`/lists/${l.id}`);
		} catch (err) {
			toast = (err as Error).message;
		}
	}

	// --- selection ------------------------------------------------------
	let selecting = $state(false);
	const selected = new SvelteSet<number>(); // book ids
	let anchor = -1; // grid index of the last plain click, for shift-click ranges
	let toast = $state('');
	let toastTimer: ReturnType<typeof setTimeout> | undefined;

	function select(i: number, e: MouseEvent) {
		const b = books.get(i);
		if (!b) return;
		if (e.shiftKey && anchor >= 0) {
			for (let k = Math.min(anchor, i); k <= Math.max(anchor, i); k++) {
				const x = books.get(k);
				if (x) selected.add(x.id);
			}
		} else {
			if (selected.has(b.id)) selected.delete(b.id);
			else selected.add(b.id);
			anchor = i;
		}
	}
	function stopSelecting() {
		selecting = false;
		selected.clear();
		anchor = -1;
	}
	function bulkDone(message: string) {
		toast = message;
		clearTimeout(toastTimer);
		toastTimer = setTimeout(() => (toast = ''), 3000);
		refresh();
		loadShelf();
	}
	// A new filter or view starts a fresh selection.
	$effect(() => {
		void filterKey;
		selected.clear();
		anchor = -1;
	});

	const statuses = [
		['', 'All'],
		['reading', 'Reading'],
		['unread', 'Unread'],
		['finished', 'Finished']
	];
</script>

<svelte:window onscroll={measure} onresize={measure} onkeydown={(e) => e.key === 'Escape' && selecting && stopSelecting()} />

<svelte:head><title>{q ? `“${q}” · WeRead` : home ? 'WeRead' : `${title} · WeRead`}</title></svelte:head>

<AppHeader>
	{#snippet actions()}
		<button class="icon-btn" title={scan?.running ? 'Scanning…' : 'Rescan library'} onclick={rescan} disabled={scan?.running}>
			<svg viewBox="0 0 24 24" class:spin={scan?.running} aria-hidden="true"><path fill="currentColor" d="M12 4a8 8 0 0 1 7.75 6h-2.08A6 6 0 0 0 6.34 7.76L9 10.4H2v-7l2.93 2.93A8 8 0 0 1 12 4Zm-7.75 10h2.08a6 6 0 0 0 11.33 2.24L15 13.6h7v7l-2.93-2.93A8 8 0 0 1 4.25 14Z"/></svg>
			<span class="visually-hidden">Rescan library</span>
		</button>
	{/snippet}
</AppHeader>

<main class:selecting class:jumpable={jumpable && jumps.length > 0}>
	{#if home && !filtered && shelves}
		<div class="shelves">
			<Shelf title="Continue reading" books={shelves.continue} href="/?status=reading&sort=recent" />
			<Shelf title="Up next" books={shelves.upNext.map((u) => u.book)}>
				{#snippet label(_b, i)}<a class="reason" href={shelves!.upNext[i].href}>{shelves!.upNext[i].reason}</a>{/snippet}
			</Shelf>
			<Shelf title="Favorites to read" books={shelves.favorites} href="/favorites?status=unread" />
			<Shelf title="Recently added" books={shelves.recent} href="/?sort=added" />
			<Shelf title="Rediscover" books={shelves.rediscover ?? []} href="/?status=unread" />
		</div>
	{/if}

	<section>
		<div class="toolbar">
			<h2>
				{#if q}{home ? '' : `${title}: `}Results for “{q}”{:else if label}{label}{:else}{title}{/if}
				{#if total >= 0}<span class="count muted">{total.toLocaleString()}</span>{/if}
			</h2>
			{#if scan?.running}
				<span class="scan-note muted">Scanning… {scan.seen.toLocaleString()} books checked</span>
			{/if}
			{#if author || series || tag || format || lang}
				<button class="btn" onclick={() => setParam({ author: null, series: null, tag: null, label: null, format: null, lang: null })}>Clear filter ✕</button>
			{/if}
			{@render toolbar?.()}
			{#if smart && filtered && !base.list}
				{#if saving}
					<form class="save-smart" onsubmit={saveSmart}>
						<!-- svelte-ignore a11y_autofocus -->
						<input bind:value={smartName} placeholder="Smart list name" aria-label="Smart list name" maxlength="200" autofocus
							onkeydown={(e) => e.key === 'Escape' && (saving = false)} />
						<button class="btn primary" disabled={!smartName.trim()}>Save</button>
					</form>
				{:else}
					<button class="btn" title="Save these filters as a list that updates itself" onclick={() => ((saving = true), (smartName = label || q))}>Save as smart list</button>
				{/if}
			{/if}
			<div class="spacer"></div>
			{#if statusFilter}
				<div class="chips" role="group" aria-label="Reading status">
					{#each statuses as [value, name]}
						<button class="chip" aria-pressed={status === value} onclick={() => setParam({ status: value || null })}>{name}</button>
					{/each}
				</div>
			{/if}
			<label class="sort">
				<span class="visually-hidden">Sort by</span>
				<select value={sort} onchange={(e) => setParam({ sort: e.currentTarget.value })}>
					{#if q}<option value="relevance">Best match</option>{/if}
					<option value="title">Title</option>
					<option value="author">Author</option>
					<option value="series">Series</option>
					<option value="added">Recently added</option>
					<option value="recent">Recently read</option>
					{#if base.favorite}<option value="favorited">Recently favorited</option>{/if}
					{#if status === 'finished'}<option value="finished">Recently finished</option>{/if}
				</select>
			</label>
			<button class="btn" aria-pressed={selecting} onclick={() => (selecting ? stopSelecting() : (selecting = true))}>
				{selecting ? 'Cancel' : 'Select'}
			</button>
		</div>

		{#if chips.length}
			<div class="facets" role="group" aria-label="Filters">
				{#each chips as c (c.key + c.value)}
					<button class="facet" class:on={c.on} aria-pressed={c.on} onclick={() => toggleChip(c)}>
						{c.text}{#if c.count !== undefined}<span class="n">{c.count.toLocaleString()}</span>{/if}{#if c.on}<span aria-hidden="true"> ✕</span>{/if}
					</button>
				{/each}
			</div>
		{/if}

		{#if error && total <= 0}
			<p class="empty">Couldn't load books: {error}</p>
		{:else if total === 0}
			<div class="empty">
				{#if filtered}
					<p>No books match.</p>
				{:else if empty}
					{@render empty()}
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

		<div
			class="grid-wrap"
			bind:this={gridEl}
			bind:clientWidth={width}
			style:height="{rows ? rows * rowH - GAP_Y : 0}px"
			style:--card-meta-h="{META_H}px"
		>
			{#if rows}
				<div
					class="grid"
					style:transform="translateY({firstRow * rowH}px)"
					style:grid-template-columns="repeat({cols}, minmax(0, 1fr))"
					style:column-gap="{GAP_X}px"
					style:row-gap="{GAP_Y}px"
				>
					{#each visible as i (i)}
						{@const book = books.get(i)}
						{#if book}
							<BookCard {book} eager selectable={selecting} selected={selected.has(book.id)} onselect={(e) => select(i, e)} />
						{:else}
							<div class="placeholder" aria-hidden="true">
								<div class="ph-cover"></div>
								<div class="ph-line"></div>
								<div class="ph-line short"></div>
							</div>
						{/if}
					{/each}
				</div>
			{/if}
		</div>
	</section>
</main>

{#if jumpable && jumps.length && gridInView}
	<nav class="jump" aria-label="Jump to letter">
		{#each jumps as j (j.letter)}
			<button disabled={!j.count} onclick={() => jumpTo(j)} title={j.count ? `${j.count.toLocaleString()} books` : undefined}>{j.letter}</button>
		{/each}
	</nav>
{/if}

{#if selecting}
	<BulkBar ids={[...selected]} onclear={stopSelecting} ondone={bulkDone} />
{/if}
{#if toast}
	<div class="toast" role="status">{toast}</div>
{/if}

<style>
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
	.shelves {
		margin-bottom: 2.75rem;
	}
	.reason {
		color: var(--accent);
		text-decoration: none;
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
	.grid-wrap {
		position: relative;
	}
	.grid {
		position: absolute;
		inset: 0 0 auto 0;
		display: grid;
		will-change: transform;
	}
	.placeholder {
		height: 100%;
	}
	.ph-cover {
		aspect-ratio: 2 / 3;
		border-radius: 4px 8px 8px 4px;
		background: var(--surface-2);
	}
	.ph-line {
		height: 0.8rem;
		margin-top: 0.7rem;
		border-radius: 4px;
		background: var(--surface-2);
	}
	.ph-line.short {
		width: 60%;
		margin-top: 0.4rem;
	}
	.scan-note {
		font-size: 0.85rem;
	}
	.empty {
		text-align: center;
		padding: 3rem 1rem;
	}
	.empty p {
		margin: 0.25rem 0;
	}
	.toast {
		position: fixed;
		left: 50%;
		bottom: 5.5rem;
		transform: translateX(-50%);
		z-index: 31;
		padding: 0.5rem 1rem;
		border-radius: 999px;
		background: var(--text);
		color: var(--surface);
		font-size: 0.9rem;
		box-shadow: var(--shadow);
	}
	.facets {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		margin: -0.5rem 0 1.25rem;
	}
	.facet {
		font: inherit;
		font-size: 0.82rem;
		padding: 0.25rem 0.75rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
		cursor: pointer;
	}
	.facet:hover {
		border-color: var(--accent);
	}
	.facet.on {
		background: var(--accent);
		border-color: var(--accent);
		color: #fff;
	}
	.facet .n {
		margin-left: 0.4rem;
		color: var(--muted);
		font-size: 0.75rem;
	}
	.save-smart {
		display: flex;
		gap: 0.4rem;
	}
	.save-smart input {
		font: inherit;
		padding: 0.4rem 0.8rem;
		border-radius: 999px;
		border: 1px solid var(--accent);
		background: var(--surface);
		color: var(--text);
		width: 12rem;
	}
	.jump {
		position: fixed;
		right: 4px;
		top: 50%;
		transform: translateY(-50%);
		z-index: 20;
		display: flex;
		flex-direction: column;
		padding: 4px 2px;
		border-radius: 999px;
		background: color-mix(in srgb, var(--surface) 85%, transparent);
		backdrop-filter: blur(6px);
		box-shadow: var(--shadow);
	}
	.jump button {
		border: 0;
		background: none;
		padding: 0 6px;
		font-size: 0.68rem;
		font-weight: 600;
		line-height: 1.45;
		color: var(--accent);
		cursor: pointer;
	}
	.jump button:hover:not(:disabled) {
		color: var(--text);
		transform: scale(1.3);
	}
	.jump button:disabled {
		color: var(--muted);
		opacity: 0.4;
		cursor: default;
	}
	@media (max-height: 560px) {
		.jump button {
			font-size: 0.55rem;
			line-height: 1.2;
		}
	}
	main.jumpable {
		padding-right: 2.25rem;
	}
	main.selecting {
		padding-bottom: 8rem;
	}
</style>
