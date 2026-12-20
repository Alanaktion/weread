<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { onDestroy, tick } from 'svelte';
	import { useShortcuts } from './shortcuts.svelte.ts';
	import { isAdmin } from './session.svelte.ts';
	import { SvelteMap, SvelteSet } from 'svelte/reactivity';
	import { api, toParams, type Library, type Book, type Stats, type ScanStatus, type ListQuery, type Jump, type ViewFacets } from './api.ts';
	import BookCard from './BookCard.svelte';
	import AppHeader from './AppHeader.svelte';
	import Shelf from './Shelf.svelte';
	import BulkBar from './BulkBar.svelte';
	import FilterPanel from './FilterPanel.svelte';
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
	const words = $derived(params.get('words') ?? '');
	const size = $derived(params.get('size') ?? '');
	const missing = $derived(params.get('missing') ?? '');
	const folder = $derived(params.get('folder') ?? '');
	const library = $derived(params.get('library') ?? '');
	const tagIds = $derived(tag ? tag.split(',').filter(Boolean) : []);
	const label = $derived(params.get('label') ?? '');
	const filtered = $derived(Boolean(q || status || author || series || tag || format || lang || words || size || missing || folder));
	const viewQuery = $derived({ ...base, q, sort, status, author, series, tag, format, lang, words, size, missing, folder, library });

	// Several library folders (books, comics, manga...) get tabs.
	let libraries = $state<Library[]>([]);
	api.libraries().then((l) => (libraries = l)).catch(() => {});
	function libHref(id: number | '') {
		const u = new URL(page.url.href);
		if (id) u.searchParams.set('library', String(id));
		else u.searchParams.delete('library');
		u.searchParams.delete('folder');
		return u.pathname + u.search;
	}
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
	// Title for a tag-filtered view reached without a label (several tags).
	const tagTitle = $derived(tagIds.length && facets ? facets.selectedTags.map((t) => t.label).join(' + ') : '');

	// --- save as smart list ---------------------------------------------
	let saving = $state(false);
	let smartName = $state('');
	async function saveSmart(e: SubmitEvent) {
		e.preventDefault();
		const name = smartName.trim();
		if (!name) return;
		const query = toParams({ q, status, author, series, tag, format, lang, words, size, missing, folder, library, label, sort: params.get('sort') ?? '', favorite: base.favorite });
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
		api.viewFacets(viewQuery).then((f) => (facets = f)).catch(() => {});
	}
	// A new filter or view starts a fresh selection.
	$effect(() => {
		void filterKey;
		selected.clear();
		anchor = -1;
	});

	// --- keyboard ---------------------------------------------------------
	// Arrow keys move through the grid by index, so they work the same at
	// any depth of a 100K-book library: the target row is scrolled into view
	// (which renders and fetches it), then its card gets focus.
	let filtersOpen = $state(false);
	let wantFocus = $state(-1);
	const HEADER = 84;
	function focusedIndex() {
		const v = (document.activeElement as HTMLElement | null)?.closest?.('.grid [data-index]')?.getAttribute('data-index');
		return v == null ? -1 : Number(v);
	}
	function firstVisibleIndex() {
		const row = Math.max(0, Math.ceil((window.scrollY + HEADER - gridTop) / rowH));
		return Math.min(total - 1, Math.min(row, rows - 1) * cols);
	}
	function focusCard(i: number) {
		const el = gridEl?.querySelector<HTMLElement>(`[data-index="${i}"]`);
		if (el) {
			el.focus({ preventScroll: true });
			wantFocus = -1;
		} else wantFocus = i; // not loaded yet: focus it when it arrives
	}
	$effect(() => {
		if (wantFocus >= 0 && books.get(wantFocus)) tick().then(() => focusCard(wantFocus));
	});
	function moveTo(i: number) {
		i = Math.max(0, Math.min(total - 1, i));
		measure();
		const top = gridTop + Math.floor(i / cols) * rowH;
		const bottom = top + rowH - GAP_Y;
		if (top < window.scrollY + HEADER) window.scrollTo({ top: top - HEADER - 8 });
		else if (bottom > window.scrollY + viewH) window.scrollTo({ top: bottom - viewH + 16 });
		measure();
		tick().then(() => focusCard(i));
	}
	const onCard = () => focusedIndex() >= 0;
	// Arrows take over from page scrolling once a card has focus, or when
	// nothing is focused and the grid is on screen.
	const gridKeys = () => total > 0 && (onCard() || (document.activeElement === document.body && gridInView));
	function step(delta: number) {
		const i = focusedIndex();
		moveTo(i < 0 ? firstVisibleIndex() : i + delta);
	}
	function toggleFocused(e: KeyboardEvent) {
		const i = focusedIndex();
		if (i < 0) return false;
		selecting = true;
		select(i, { shiftKey: e.shiftKey } as MouseEvent);
	}
	async function toggleFilters() {
		filtersOpen = !filtersOpen;
		if (!filtersOpen) return;
		await tick();
		document.querySelector<HTMLElement>('.panel button:not(:disabled), .panel input')?.focus();
	}
	useShortcuts('Library', [
		{ keys: ['ArrowRight'], label: 'Next book', run: () => step(1), when: gridKeys },
		{ keys: ['ArrowLeft'], label: 'Previous book', run: () => step(-1), when: gridKeys },
		{ keys: ['ArrowDown'], label: 'Book below', run: () => step(cols), when: gridKeys },
		{ keys: ['ArrowUp'], label: 'Book above', run: () => step(-cols), when: gridKeys },
		{ keys: ['Home'], label: 'First book', run: () => moveTo(0), when: onCard },
		{ keys: ['End'], label: 'Last book', run: () => moveTo(total - 1), when: onCard },
		{ keys: ['Enter'], label: 'Open book', run: () => false, when: onCard },
		{ keys: ['x', 'X'], show: ['x'], label: 'Select book (Shift+x selects a range)', run: toggleFocused, when: onCard },
		{ keys: ['s'], label: 'Select mode', run: () => (selecting ? stopSelecting() : (selecting = true)) },
		{ keys: ['Escape'], label: 'Cancel selection', run: stopSelecting, when: () => selecting },
		{ keys: ['f'], label: 'Filters', run: () => void toggleFilters() },
		{ keys: ['o'], label: 'Sort', run: () => document.querySelector<HTMLElement>('.sort select')?.focus() },
		{ keys: ['1', '2', '3', '4', '5', '6', '7', '8', '9'], show: ['1–9'], label: 'Library tabs (1 is All)', when: () => libraries.length > 1,
			run: (e) => {
				const n = Number(e.key);
				if (n === 1) goto(libHref(''));
				else if (libraries[n - 2]) goto(libHref(libraries[n - 2].id));
				else return false;
			} },
		{ keys: ['R'], label: 'Rescan library', run: () => void rescan(), when: () => !scan?.running && isAdmin() }
	]);

	const statuses = [
		['', 'All'],
		['reading', 'Reading'],
		['unread', 'Unread'],
		['finished', 'Finished']
	];
</script>

<svelte:window onscroll={measure} onresize={measure} />

<svelte:head><title>{q ? `“${q}” · WeRead` : home ? 'WeRead' : `${title} · WeRead`}</title></svelte:head>

<AppHeader>
	{#snippet actions()}
{#if isAdmin()}
				<button class="icon-btn" title={scan?.running ? 'Scanning…' : 'Rescan library'} onclick={rescan} disabled={scan?.running}>
			<svg viewBox="0 0 24 24" class:spin={scan?.running} aria-hidden="true"><path fill="currentColor" d="M12 4a8 8 0 0 1 7.75 6h-2.08A6 6 0 0 0 6.34 7.76L9 10.4H2v-7l2.93 2.93A8 8 0 0 1 12 4Zm-7.75 10h2.08a6 6 0 0 0 11.33 2.24L15 13.6h7v7l-2.93-2.93A8 8 0 0 1 4.25 14Z"/></svg>
			<span class="visually-hidden">Rescan library</span>
		</button>
		{/if}
	{/snippet}
</AppHeader>

<main class:selecting class:jumpable={jumpable && jumps.length > 0}>
	{#if libraries.length > 1}
		<nav class="libs" aria-label="Libraries">
			<a href={libHref('')} class:on={!library} aria-current={!library ? 'page' : undefined}>All</a>
			{#each libraries as l (l.id)}
				<a href={libHref(l.id)} class:on={library === String(l.id)} aria-current={library === String(l.id) ? 'page' : undefined}>{l.name}</a>
			{/each}
		</nav>
	{/if}
	{#if home && !filtered && !library && shelves}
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
				{#if q}{home ? '' : `${title}: `}Results for “{q}”{:else if label}{label}{:else if tagTitle && !base.list}{tagTitle}{:else}{title}{/if}
				{#if total >= 0}<span class="count muted">{total.toLocaleString()}</span>{/if}
			</h2>
			{#if scan?.running}
				<span class="scan-note muted">Scanning… {scan.seen.toLocaleString()} books checked</span>
			{/if}
			{#if author || series}
				<button class="btn" onclick={() => setParam({ author: null, series: null, label: null })}>Clear filter ✕</button>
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
					<option value="longest">Longest</option>
					<option value="shortest">Shortest</option>
					<option value="largest">Largest file</option>
				</select>
			</label>
			<button class="btn" aria-pressed={selecting} onclick={() => (selecting ? stopSelecting() : (selecting = true))}>
				{selecting ? 'Cancel' : 'Select'}
			</button>
		</div>

		<FilterPanel bind:open={filtersOpen} {facets} {total} tags={tagIds} {format} {lang} {words} {size} missing={missing ? missing.split(',') : []} {folder} onchange={setParam} />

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
							<BookCard {book} index={i} eager selectable={selecting} selected={selected.has(book.id)} onselect={(e) => select(i, e)} />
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
	.libs {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		margin: 0 0 1.25rem;
	}
	.libs a {
		padding: 0.3rem 0.9rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		color: var(--text);
		text-decoration: none;
		font-size: 0.9rem;
	}
	.libs a:hover {
		border-color: var(--accent);
	}
	.libs a.on {
		background: var(--accent);
		border-color: var(--accent);
		color: var(--bg);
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
