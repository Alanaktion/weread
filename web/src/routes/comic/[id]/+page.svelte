<script lang="ts">
	import { page } from '$app/state';
	import { afterNavigate, goto } from '$app/navigation';
	import { onDestroy, tick } from 'svelte';
	import { api, deviceId, pageUrl, type Book, type Comic } from '#lib/api.ts';
	import { toggleFullscreen, useShortcuts } from '#lib/shortcuts.svelte.ts';

	// The comic reader pages through images served one at a time by the
	// server (straight out of the CBZ/CBR or the folder), so phones never
	// download or unpack a whole archive.

	interface Settings {
		layout: 'pages' | 'scroll'; // scroll: one long strip, for webtoons
		fit: 'screen' | 'width';
		spread: boolean; // two pages on wide screens (side by side, or stacked for wide pages)
		direction: 'auto' | 'ltr' | 'rtl';
	}
	const KEY = 'weread.comic';
	function loadSettings(): Settings {
		const d: Settings = { layout: 'pages', fit: 'screen', spread: true, direction: 'auto' };
		try {
			return { ...d, ...JSON.parse(localStorage.getItem(KEY) ?? '{}') };
		} catch {
			return d;
		}
	}

	let book = $state<Book | null>(null);
	let comic = $state<Comic | null>(null);
	let error = $state('');
	let loading = $state(true);
	let current = $state(0); // page index (the left/first page of a spread)
	let chrome = $state(true);
	let panel = $state<'' | 'chapters' | 'settings'>('');
	let settings = $state<Settings>(loadSettings());
	let winW = $state(1024);
	let winH = $state(768);
	let fileId = 0;
	let stage = $state<HTMLElement>();
	// Width / height of each page seen so far, from the preloader or the page
	// itself. Used to stack wide pages instead of putting them side by side.
	let aspects = $state<Record<number, number>>({});
	let lastAspect = 0.7; // best guess for pages not loaded yet

	const total = $derived(comic?.pages ?? 0);
	const rtl = $derived(settings.direction === 'auto' ? comic?.direction === 'rtl' : settings.direction === 'rtl');
	const wide = $derived(winW > winH * 1.1 && winW >= 800);
	const spread = $derived(settings.layout === 'pages' && settings.spread && wide);
	const chapterIndex = $derived.by(() => {
		if (!comic) return -1;
		let idx = 0;
		comic.chapters.forEach((c, i) => {
			if (c.pages && current >= c.start) idx = i;
		});
		return idx;
	});
	const chapter = $derived(comic && chapterIndex >= 0 ? comic.chapters[chapterIndex] : null);
	// The cover stands alone; after it pages pair up (1+2, 3+4, ...).
	const shown = $derived.by(() => {
		if (!spread || current === 0) return [current];
		const first = current % 2 === 1 ? current : current - 1;
		return first + 1 < total ? [first, first + 1] : [first];
	});
	// Two wide (landscape) pages read better one above the other: pick
	// stacking when the pages are wider than tall, or when it simply shows
	// them bigger on this screen.
	const stacked = $derived.by(() => {
		if (shown.length !== 2) return false;
		const known = shown.map((n) => aspects[n]).filter((a) => a > 0);
		const a = known.length ? Math.min(...known) : lastAspect;
		if (a >= 1) return true;
		const side = Math.min(winW / 2 / a, winH);
		const stack = Math.min(winW / a, winH / 2);
		return stack > side;
	});
	function noteAspect(n: number, img: HTMLImageElement) {
		if (!img.naturalWidth || !img.naturalHeight) return;
		const a = img.naturalWidth / img.naturalHeight;
		lastAspect = a;
		if (aspects[n] !== a) aspects[n] = a;
	}

	function update<K extends keyof Settings>(k: K, v: Settings[K]) {
		settings[k] = v;
		try {
			localStorage.setItem(KEY, JSON.stringify($state.snapshot(settings)));
		} catch {
			/* storage unavailable */
		}
		if (k === 'layout') tick().then(() => scrollToPage(current));
	}

	// --- progress ------------------------------------------------------------
	let saveTimer: ReturnType<typeof setTimeout> | undefined;
	let dirty = false;
	function queueSave() {
		dirty = true;
		clearTimeout(saveTimer);
		saveTimer = setTimeout(() => flush(), 1200);
	}
	function flush(keepalive = false) {
		clearTimeout(saveTimer);
		if (!dirty || !book || !total) return;
		dirty = false;
		const last = shown[shown.length - 1];
		const percent = total > 1 ? Math.min(1, last / (total - 1)) : 1;
		api.saveProgress(book.id, { fileId, locator: `page:${current}`, percent, device: deviceId() }, keepalive).catch((e) =>
			console.warn('saving progress failed', e)
		);
	}
	const onHide = () => document.visibilityState === 'hidden' && flush(true);
	onDestroy(() => flush(true));

	// --- loading ---------------------------------------------------------------
	async function open(id: string) {
		loading = true;
		error = '';
		try {
			const [b, c] = await Promise.all([api.book(id), api.comic(id)]);
			book = b;
			comic = c;
			fileId = c.chapters[0]?.fileId ?? 0;
			const m = /^page:(\d+)$/.exec(b.progress?.locator ?? '');
			current = m ? Math.min(Number(m[1]), Math.max(0, c.pages - 1)) : 0;
			if (!c.pages) throw new Error('This comic has no pages.');
			loading = false;
			await tick();
			scrollToPage(current);
			setTimeout(() => (chrome = false), 1200);
		} catch (e) {
			error = (e as Error).message || 'This comic could not be opened.';
			loading = false;
		}
	}
	$effect(() => {
		open(page.params.id!);
	});

	// Fetch and decode the pages around the current one ahead of time so
	// turning is instant: the next few (two spreads' worth) first, then the
	// previous ones. Images stay referenced while they're in the window, so
	// the browser keeps them decoded; the HTTP cache keeps the rest.
	const preloaded = new Map<number, HTMLImageElement>();
	function preload(n: number) {
		if (!book || n < 0 || n >= total || preloaded.has(n)) return;
		const img = new Image();
		img.decoding = 'async';
		img.src = pageUrl(book, n);
		img.decode().then(
			() => noteAspect(n, img),
			() => preloaded.delete(n)
		);
		preloaded.set(n, img);
	}
	$effect(() => {
		if (!book || !total) return;
		let want: number[];
		if (settings.layout === 'pages') {
			const last = shown[shown.length - 1];
			const ahead = spread ? 4 : 3;
			want = [];
			for (let n = last + 1; n <= last + ahead; n++) want.push(n);
			want.push(shown[0] - 1, shown[0] - 2);
		} else if (chapter && comic && chapterIndex < comic.chapters.length - 1) {
			// The strip loads its own pages lazily; warm up the next chapter.
			const next = comic.chapters[chapterIndex + 1].start;
			want = current >= chapter.start + chapter.pages - 4 ? [next, next + 1] : [];
		} else want = [];
		for (const n of want) preload(n);
		for (const n of preloaded.keys()) if (!want.includes(n) && !shown.includes(n)) preloaded.delete(n);
	});

	// --- navigation --------------------------------------------------------
	function go(n: number) {
		n = Math.max(0, Math.min(total - 1, n));
		if (n === current) return;
		current = n;
		queueSave();
		if (settings.layout === 'scroll') scrollToPage(n);
		else stage?.scrollTo({ top: 0 }); // fit-to-width pages start at the top
	}
	const forward = () => go(shown[shown.length - 1] + 1);
	const back = () => go(spread && current > 1 ? shown[0] - 2 : current - 1);
	// Left and right follow the reading direction.
	const left = () => (rtl ? forward() : back());
	const right = () => (rtl ? back() : forward());

	// Closing goes back to wherever the comic was opened from (keeping that
	// page's scroll position), or to the book's page on a fresh load.
	let cameFromApp = false;
	afterNavigate((nav) => {
		if (nav.from) cameFromApp = true;
	});
	function close() {
		flush();
		if (cameFromApp && history.length > 1) history.back();
		else goto(book ? `/books/${book.id}` : '/', { replaceState: true });
	}
	// Esc: close a panel, else show the controls, else (controls already
	// showing) close the comic.
	function escape() {
		if (panel) panel = '';
		else if (!chrome && !loading && !error) chrome = true;
		else close();
	}

	// Open a panel from the keyboard and move focus into it.
	async function togglePanel(p: 'chapters' | 'settings') {
		panel = panel === p ? '' : p;
		if (!panel) return;
		await tick();
		document.querySelector<HTMLElement>('.panel button.current, .panel button')?.focus();
	}
	const paged = () => settings.layout === 'pages' && !!comic;
	const chapters = () => (comic?.chapters.length ?? 0) > 1;
	useShortcuts('Comic reader', [
		{ keys: ['ArrowRight'], label: 'Page to the right', run: right, when: paged },
		{ keys: ['ArrowLeft'], label: 'Page to the left', run: left, when: paged },
		{ keys: [' ', 'PageDown'], label: 'Next page', run: forward, when: paged },
		{ keys: ['PageUp'], label: 'Previous page', run: back, when: paged },
		{ keys: ['Home'], label: 'First page', run: () => go(0), when: paged },
		{ keys: ['End'], label: 'Last page', run: () => go(total - 1), when: paged },
		{ keys: ['n', ']'], label: 'Next chapter', run: () => goChapter(Math.min(chapterIndex + 1, comic!.chapters.length - 1)), when: chapters },
		{ keys: ['p', '['], label: 'Previous chapter', run: () => goChapter(Math.max(chapterIndex - 1, 0)), when: chapters },
		{ keys: ['c'], label: 'Chapters', run: () => void togglePanel('chapters'), when: chapters },
		{ keys: ['s'], label: 'Reading settings', run: () => void togglePanel('settings') },
		{ keys: ['v'], label: 'Switch pages / scroll', run: () => update('layout', settings.layout === 'pages' ? 'scroll' : 'pages') },
		{ keys: ['w'], label: 'Fit whole page / width', run: () => update('fit', settings.fit === 'screen' ? 'width' : 'screen') },
		{ keys: ['d'], label: 'Two pages on wide screens', run: () => update('spread', !settings.spread) },
		{ keys: ['r'], label: 'Reading direction', run: () => update('direction', settings.direction === 'auto' ? (rtl ? 'ltr' : 'rtl') : settings.direction === 'rtl' ? 'ltr' : 'rtl') },
		{ keys: ['m'], label: 'Show or hide controls', run: () => (chrome = !chrome) },
		{ keys: ['f'], label: 'Full screen', run: toggleFullscreen },
		{ keys: ['Escape'], label: 'Show controls, then close', run: escape }
	]);

	function tap(e: MouseEvent) {
		if (panel) {
			panel = '';
			return;
		}
		const x = e.clientX / window.innerWidth;
		if (settings.layout === 'pages' && x < 0.3) left();
		else if (settings.layout === 'pages' && x > 0.7) right();
		else chrome = !chrome;
	}

	// Swipe to turn pages (only when not zoomed in).
	let touchX = 0;
	let touchY = 0;
	function onTouchStart(e: TouchEvent) {
		touchX = e.touches[0].clientX;
		touchY = e.touches[0].clientY;
	}
	function onTouchEnd(e: TouchEvent) {
		if (settings.layout !== 'pages' || (window.visualViewport && window.visualViewport.scale > 1.05)) return;
		const dx = e.changedTouches[0].clientX - touchX;
		const dy = e.changedTouches[0].clientY - touchY;
		if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.5) (dx < 0 ? right : left)();
	}

	// --- scroll layout -------------------------------------------------------
	// The strip shows one chapter at a time, so a 1,000-chapter series never
	// puts 20,000 images in the page.
	let strip = $state<HTMLElement>();
	const stripPages = $derived.by(() => {
		if (!chapter) return [] as number[];
		return Array.from({ length: chapter.pages }, (_, i) => chapter.start + i);
	});
	let observer: IntersectionObserver | null = null;
	$effect(() => {
		if (settings.layout !== 'scroll' || !strip) return;
		void stripPages;
		observer?.disconnect();
		observer = new IntersectionObserver(
			(entries) => {
				for (const en of entries) {
					if (en.isIntersecting) {
						const n = Number((en.target as HTMLElement).dataset.page);
						if (n !== current) {
							current = n;
							queueSave();
						}
					}
				}
			},
			{ rootMargin: '-45% 0px -45% 0px' }
		);
		tick().then(() => strip?.querySelectorAll('img').forEach((img) => observer?.observe(img)));
		return () => observer?.disconnect();
	});
	function scrollToPage(n: number) {
		if (settings.layout !== 'scroll') return;
		tick().then(() => strip?.querySelector(`[data-page="${n}"]`)?.scrollIntoView({ block: 'start' }));
	}
	function goChapter(i: number) {
		if (!comic) return;
		const c = comic.chapters[i];
		panel = '';
		current = c.start;
		queueSave();
		if (settings.layout === 'scroll') {
			tick().then(() => strip?.scrollTo({ top: 0 }));
		}
	}
</script>

<svelte:head><title>{book ? `${book.title} · WeRead` : 'Reading · WeRead'}</title></svelte:head>
<svelte:window onpagehide={() => flush(true)} bind:innerWidth={winW} bind:innerHeight={winH} />
<svelte:document onvisibilitychange={onHide} />

<div class="reader" class:fit-width={settings.fit === 'width'}>
	<header class="bar top" class:hidden={!chrome && !panel}>
		<a class="icon-btn" href={book ? `/books/${book.id}` : '/'} aria-label="Close comic" onclick={(e) => (e.preventDefault(), close())}>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M15.4 5.4 14 4l-8 8 8 8 1.4-1.4L8.8 12z" /></svg>
		</a>
		<div class="heading">
			<div class="book-title">{book?.title ?? ''}</div>
			{#if comic && comic.chapters.length > 1 && chapter}<div class="chapter">{chapter.title}</div>{/if}
		</div>
		<button
			class="icon-btn"
			aria-label="Chapters"
			aria-pressed={panel === 'chapters'}
			disabled={!comic || comic.chapters.length < 2}
			onclick={() => (panel = panel === 'chapters' ? '' : 'chapters')}
		>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M3 5h2v2H3zm4 0h14v2H7zM3 11h2v2H3zm4 0h14v2H7zm-4 6h2v2H3zm4 0h14v2H7z" /></svg>
		</button>
		<button class="icon-btn" aria-label="Reading settings" aria-pressed={panel === 'settings'} onclick={() => (panel = panel === 'settings' ? '' : 'settings')}>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M3 17v2h6v-2zM3 5v2h10V5zm10 16v-2h8v-2h-8v-2h-2v6zM7 9v2H3v2h4v2h2V9zm14 4v-2H11v2zm-6-4h2V7h4V5h-4V3h-2z" /></svg>
		</button>
	</header>

	{#if loading}
		<div class="overlay"><div class="spinner" aria-label="Opening comic"></div></div>
	{:else if error}
		<div class="overlay">
			<div class="error">
				<p>{error}</p>
				<a class="btn" href={book ? `/books/${book.id}` : '/'}>Back</a>
			</div>
		</div>
	{:else if book && comic}
		{#if settings.layout === 'pages'}
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
			<div class="stage" class:rtl class:stacked bind:this={stage} onclick={tap} ontouchstart={onTouchStart} ontouchend={onTouchEnd}>
				{#each shown as n (n)}
					<img
						class="page"
						class:half={shown.length === 2}
						src={pageUrl(book, n)}
						alt="Page {n + 1}"
						draggable="false"
						onload={(e) => noteAspect(n, e.currentTarget as HTMLImageElement)}
					/>
				{/each}
			</div>
		{:else}
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
			<div class="strip" bind:this={strip} onclick={tap}>
				{#each stripPages as n (n)}
					<img class="page" src={pageUrl(book, n)} alt="Page {n + 1}" data-page={n} loading="lazy" draggable="false" />
				{/each}
				<div class="strip-end">
					{#if chapterIndex < comic.chapters.length - 1}
						<button class="btn" onclick={(e) => (e.stopPropagation(), goChapter(chapterIndex + 1))}>
							Next: {comic.chapters[chapterIndex + 1].title}
						</button>
					{:else}
						<p>The end.</p>
						<a class="btn" href="/books/{book.id}" onclick={() => flush()}>Back to the book</a>
					{/if}
				</div>
			</div>
		{/if}
	{/if}

	<footer class="bar bottom" class:hidden={!chrome && !panel}>
		<input
			type="range"
			min="0"
			max={Math.max(0, total - 1)}
			step="1"
			value={current}
			dir={rtl ? 'rtl' : 'ltr'}
			aria-label="Page"
			onchange={(e) => go(parseInt(e.currentTarget.value))}
		/>
		<span class="pct">{shown.map((n) => n + 1).join('–')} / {total}</span>
	</footer>

	{#if panel === 'chapters' && comic}
		<aside class="panel toc" aria-label="Chapters">
			<h2>Chapters</h2>
			<ul>
				{#each comic.chapters as c, i (c.fileId)}
					<li>
						<button class:current={i === chapterIndex} onclick={() => goChapter(i)}>
							<span>{c.title}</span><span class="n">{c.pages}</span>
						</button>
					</li>
				{/each}
			</ul>
		</aside>
	{:else if panel === 'settings'}
		<aside class="panel" aria-label="Reading settings">
			<div class="group row">
				<span>Layout</span>
				<div class="seg">
					<button aria-pressed={settings.layout === 'pages'} onclick={() => update('layout', 'pages')}>Pages</button>
					<button aria-pressed={settings.layout === 'scroll'} onclick={() => update('layout', 'scroll')}>Scroll</button>
				</div>
			</div>
			<div class="group row">
				<span>Direction</span>
				<div class="seg">
					<button aria-pressed={settings.direction === 'auto'} onclick={() => update('direction', 'auto')}>Auto</button>
					<button aria-pressed={settings.direction === 'ltr'} onclick={() => update('direction', 'ltr')}>Left to right</button>
					<button aria-pressed={settings.direction === 'rtl'} onclick={() => update('direction', 'rtl')}>Right to left</button>
				</div>
			</div>
			<p class="hint">Auto reads manga libraries and comics marked as manga right to left.</p>
			<div class="group row">
				<span>Fit</span>
				<div class="seg">
					<button aria-pressed={settings.fit === 'screen'} onclick={() => update('fit', 'screen')}>Whole page</button>
					<button aria-pressed={settings.fit === 'width'} onclick={() => update('fit', 'width')}>Width</button>
				</div>
			</div>
			<label class="group row check">
				<span>Two pages on wide screens</span>
				<input type="checkbox" checked={settings.spread} onchange={(e) => update('spread', e.currentTarget.checked)} />
			</label>
		</aside>
	{/if}
</div>

<style>
	.reader {
		position: fixed;
		inset: 0;
		background: #111;
		color: #eee;
		overflow: hidden;
		--rbg: #111;
		--rfg: #eee;
	}
	.stage {
		position: absolute;
		inset: 0;
		display: flex;
		justify-content: center;
		align-items: center;
		user-select: none;
	}
	.stage.rtl {
		flex-direction: row-reverse;
	}
	.stage .page {
		max-width: 100%;
		max-height: 100%;
		object-fit: contain;
	}
	.stage .page.half {
		max-width: 50%;
	}
	/* Wide pages: one above the other, with a gap so the seam is obvious. */
	.stage.stacked,
	.stage.stacked.rtl {
		flex-direction: column;
		gap: 14px;
	}
	.stage.stacked .page.half {
		max-width: 100%;
		max-height: calc(50% - 7px);
		min-height: 0;
	}
	.fit-width .stage {
		overflow-y: auto;
		align-items: flex-start;
	}
	.fit-width .stage .page {
		width: 100%;
		max-height: none;
	}
	.fit-width .stage .page.half {
		width: 50%;
	}
	.fit-width .stage.stacked {
		justify-content: flex-start;
	}
	.fit-width .stage.stacked .page.half {
		width: 100%;
		max-height: none;
		flex: none;
	}
	.strip {
		position: absolute;
		inset: 0;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		align-items: center;
	}
	.strip .page {
		display: block;
		width: min(100%, 900px);
		min-height: 40vh;
	}
	.fit-width .strip .page {
		width: 100%;
	}
	.strip-end {
		padding: 3rem 1rem 6rem;
		text-align: center;
	}
	.bar {
		position: absolute;
		left: 0;
		right: 0;
		z-index: 5;
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.5rem 0.75rem;
		background: rgb(17 17 17 / 0.92);
		backdrop-filter: blur(8px);
		transition:
			opacity 0.2s,
			transform 0.2s;
	}
	.top {
		top: 0;
		padding-top: max(0.5rem, env(safe-area-inset-top));
		border-bottom: 1px solid rgb(255 255 255 / 0.1);
	}
	.bottom {
		bottom: 0;
		padding-bottom: max(0.6rem, env(safe-area-inset-bottom));
		border-top: 1px solid rgb(255 255 255 / 0.1);
	}
	.top.hidden {
		opacity: 0;
		transform: translateY(-100%);
		pointer-events: none;
	}
	.bottom.hidden {
		opacity: 0;
		transform: translateY(100%);
		pointer-events: none;
	}
	.icon-btn {
		color: inherit;
	}
	.icon-btn:hover {
		background: rgb(255 255 255 / 0.1);
	}
	.icon-btn[aria-pressed='true'] {
		background: rgb(255 255 255 / 0.14);
	}
	.icon-btn:disabled {
		opacity: 0.35;
		cursor: default;
	}
	.heading {
		flex: 1;
		min-width: 0;
		text-align: center;
		line-height: 1.25;
	}
	.book-title {
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.chapter {
		font-size: 0.8rem;
		opacity: 0.7;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	input[type='range'] {
		flex: 1;
		accent-color: var(--accent);
	}
	.pct {
		font-size: 0.85rem;
		min-width: 5.5em;
		text-align: right;
		font-variant-numeric: tabular-nums;
		opacity: 0.8;
	}
	.overlay {
		position: absolute;
		inset: 0;
		display: grid;
		place-items: center;
		z-index: 4;
	}
	.error {
		text-align: center;
		max-width: 28rem;
		padding: 1rem;
	}
	.spinner {
		width: 36px;
		height: 36px;
		border-radius: 50%;
		border: 3px solid rgb(255 255 255 / 0.2);
		border-top-color: #eee;
		animation: spin 0.9s linear infinite;
	}
	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}
	.panel {
		position: absolute;
		z-index: 6;
		top: calc(56px + env(safe-area-inset-top));
		right: 0.75rem;
		width: min(380px, calc(100vw - 1.5rem));
		max-height: calc(100% - 140px);
		overflow: auto;
		padding: 1rem;
		border-radius: 14px;
		background: #1b1b1b;
		color: #eee;
		border: 1px solid rgb(255 255 255 / 0.15);
		box-shadow: 0 12px 40px rgb(0 0 0 / 0.4);
	}
	.toc {
		left: 0.75rem;
		right: auto;
	}
	.toc h2 {
		font-size: 1.1rem;
		margin: 0 0 0.5rem;
	}
	.toc ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.toc button {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		width: 100%;
		text-align: left;
		padding: 0.45rem 0.5rem;
		border: 0;
		border-radius: 6px;
		background: transparent;
		color: inherit;
		cursor: pointer;
		font-size: 0.92rem;
	}
	.toc button:hover {
		background: rgb(255 255 255 / 0.08);
	}
	.toc button.current {
		font-weight: 700;
		background: rgb(255 255 255 / 0.1);
	}
	.toc .n {
		opacity: 0.6;
		font-variant-numeric: tabular-nums;
	}
	.group + .group {
		margin-top: 0.9rem;
	}
	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		font-size: 0.92rem;
	}
	.hint {
		font-size: 0.78rem;
		opacity: 0.65;
		margin: 0.4rem 0 0;
	}
	.seg {
		display: flex;
		border-radius: 8px;
		overflow: hidden;
		border: 1px solid rgb(255 255 255 / 0.18);
	}
	.seg button {
		border: 0;
		background: transparent;
		color: inherit;
		padding: 0.35rem 0.6rem;
		cursor: pointer;
		font-size: 0.82rem;
	}
	.seg button + button {
		border-left: 1px solid rgb(255 255 255 / 0.18);
	}
	.seg button[aria-pressed='true'] {
		background: rgb(255 255 255 / 0.14);
		font-weight: 600;
	}
	.check input {
		width: 18px;
		height: 18px;
		accent-color: var(--accent);
	}
</style>
