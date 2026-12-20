<script lang="ts">
	import { page } from '$app/state';
	import { afterNavigate, goto } from '$app/navigation';
	import { onDestroy, tick } from 'svelte';
	import { handleKey, toggleFullscreen, useShortcuts } from '#lib/shortcuts.svelte.ts';
	import { api, deviceId, isComic, readUrl, type Book } from '#lib/api.ts';
	import { bookCSS, loadSettings, saveSettings, themes, widths, type ReaderSettings } from '#lib/reader/settings.ts';

	interface TocItem {
		label: string;
		href: string;
		subitems?: TocItem[];
	}
	// Minimal typing for the foliate-js <foliate-view> element.
	interface FoliateView extends HTMLElement {
		book: { toc?: TocItem[]; dir?: string; metadata?: unknown };
		renderer: HTMLElement & { setStyles?(css: string): void; next(): Promise<void> };
		open(file: File): Promise<void>;
		init(opts: { lastLocation?: string; showTextStart?: boolean }): Promise<void>;
		goTo(target: string | number): Promise<void>;
		goToFraction(f: number): Promise<void>;
		goLeft(): Promise<void>;
		goRight(): Promise<void>;
		prev(): Promise<void>;
		next(): Promise<void>;
		close(): void;
	}

	// Served from static/, outside the bundle; vendored at a pinned commit.
	const FOLIATE: string = '/vendor/foliate-js/view.js';

	let book = $state<Book | null>(null);
	let error = $state('');
	let loading = $state(true);
	let settings = $state<ReaderSettings>(loadSettings());
	let chrome = $state(true);
	let panel = $state<'' | 'toc' | 'settings'>('');
	let toc = $state<TocItem[]>([]);
	let fraction = $state(0);
	let chapter = $state('');
	let currentHref = $state('');
	let stage = $state<HTMLElement>();
	let view: FoliateView | null = null;
	let fileId = 0;

	const theme = $derived(themes[settings.theme]);

	// --- progress saving -------------------------------------------------
	let pending: { locator: string; percent: number } | null = null;
	let saveTimer: ReturnType<typeof setTimeout> | undefined;
	function queueSave(locator: string, percent: number) {
		pending = { locator, percent };
		clearTimeout(saveTimer);
		saveTimer = setTimeout(() => flush(), 1500);
	}
	function flush(keepalive = false) {
		clearTimeout(saveTimer);
		if (!pending || !book) return;
		const p = pending;
		pending = null;
		api.saveProgress(book.id, { fileId, locator: p.locator, percent: p.percent, device: deviceId() }, keepalive).catch((e) => {
			console.warn('saving progress failed', e);
		});
	}
	const onHide = () => {
		if (document.visibilityState === 'hidden') flush(true);
	};
	const onPageHide = () => flush(true);

	// --- open the book -------------------------------------------------
	async function open(id: string) {
		try {
			const b = await api.book(id);
			if (isComic(b)) {
				// Comics have their own page-by-page reader.
				goto(`/comic/${b.id}`, { replaceState: true });
				return;
			}
			book = b;
			const files = b.files ?? [];
			if (!files.length) throw new Error('This book has no readable files.');
			const file = files.find((f) => f.id === b.progress?.fileId) ?? files[0];
			fileId = file.id;

			await import(/* @vite-ignore */ FOLIATE);
			const res = await fetch(readUrl(b.id, file.id));
			if (!res.ok) throw new Error(`Couldn't download the book (${res.status}).`);
			const blob = await res.blob();
			// foliate-js detects some formats (FB2) by name; TXT arrives as EPUB.
			const base = file.path.split('/').pop() ?? 'book';
			const name = file.format === 'txt' ? base.replace(/\.txt$/i, '') + '.epub' : base;

			view = document.createElement('foliate-view') as FoliateView;
			view.style.cssText = 'display:block;width:100%;height:100%';
			stage!.append(view);
			await view.open(new File([blob], name, { type: blob.type }));
			toc = view.book.toc ?? [];
			applySettings();
			view.addEventListener('load', onSectionLoad as EventListener);
			view.addEventListener('relocate', onRelocate as EventListener);

			const sameFile = !b.progress?.fileId || b.progress.fileId === file.id;
			const lastLocation = sameFile && b.progress?.locator ? b.progress.locator : undefined;
			// Progress synced from KOReader has a percentage but no CFI.
			const fraction = sameFile && !lastLocation && b.progress && b.progress.percent > 0 ? b.progress.percent : 0;
			await view.init({ lastLocation, showTextStart: !lastLocation && !fraction });
			if (fraction) await view.goToFraction(fraction);
			loading = false;
			setTimeout(() => (chrome = false), 1200);
		} catch (e) {
			console.error(e);
			error = (e as Error).message || 'This book could not be opened.';
			loading = false;
		}
	}

	$effect(() => {
		open(page.params.id!);
	});

	onDestroy(() => {
		flush(true);
		view?.close();
		view?.remove();
	});

	function onRelocate(e: CustomEvent) {
		const d = e.detail;
		fraction = d.fraction ?? 0;
		chapter = d.tocItem?.label ?? '';
		currentHref = d.tocItem?.href ?? '';
		if (d.cfi) queueSave(d.cfi, Math.min(1, Math.max(0, fraction)));
	}

	// Tap zones and keys inside the book's iframe.
	function onSectionLoad(e: CustomEvent) {
		const doc: Document = e.detail.doc;
		doc.addEventListener('keydown', handleKey);
		doc.addEventListener('click', (ev: MouseEvent) => {
			if ((ev.target as Element)?.closest?.('a[href]')) return;
			if (doc.getSelection()?.toString()) return;
			const frame = doc.defaultView?.frameElement as HTMLElement | null;
			const x = (frame?.getBoundingClientRect().left ?? 0) + ev.clientX;
			tap(x);
		});
	}

	function tap(x: number) {
		const w = window.innerWidth;
		if (panel) {
			panel = '';
			return;
		}
		if (settings.flow === 'paginated' && x < w * 0.3) view?.goLeft();
		else if (settings.flow === 'paginated' && x > w * 0.7) view?.goRight();
		else chrome = !chrome;
	}

	// Closing goes back to wherever the book was opened from (keeping that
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
	// showing) close the book.
	function escape() {
		if (panel) panel = '';
		else if (!chrome && !loading && !error) chrome = true;
		else close();
	}
	// Open a panel from the keyboard and move focus into it.
	async function togglePanel(p: 'toc' | 'settings') {
		panel = panel === p ? '' : p;
		if (!panel) return;
		await tick();
		document.querySelector<HTMLElement>('.panel button.current, .panel button')?.focus();
	}
	const ready = () => !!view && !loading;
	const themeKeys = Object.keys(themes) as ReaderSettings['theme'][];
	useShortcuts('Book reader', [
		{
			keys: ['ArrowRight', 'PageDown', ' '],
			label: 'Next page',
			// Space scrolls on its own in the scrolling layout.
			run: (e) => (e.key === ' ' && settings.flow !== 'paginated' ? false : void view?.goRight()),
			when: ready
		},
		{ keys: ['ArrowLeft', 'PageUp'], label: 'Previous page', run: () => void view?.goLeft(), when: ready },
		{ keys: ['c'], label: 'Contents', run: () => void togglePanel('toc'), when: () => toc.length > 0 },
		{ keys: ['s'], label: 'Reading settings', run: () => void togglePanel('settings') },
		{ keys: ['+', '='], label: 'Larger text', run: () => update('fontSize', Math.min(220, settings.fontSize + 10)) },
		{ keys: ['-'], label: 'Smaller text', run: () => update('fontSize', Math.max(70, settings.fontSize - 10)) },
		{ keys: ['t'], label: 'Next theme', run: () => update('theme', themeKeys[(themeKeys.indexOf(settings.theme) + 1) % themeKeys.length]) },
		{ keys: ['v'], label: 'Switch pages / scroll', run: () => update('flow', settings.flow === 'paginated' ? 'scrolled' : 'paginated') },
		{ keys: ['d'], label: 'Two pages on wide screens', run: () => update('spread', !settings.spread) },
		{ keys: ['m'], label: 'Show or hide controls', run: () => (chrome = !chrome) },
		{ keys: ['f'], label: 'Full screen', run: toggleFullscreen },
		{ keys: ['Escape'], label: 'Show controls, then close', run: escape }
	]);

	function applySettings() {
		if (!view) return;
		const r = view.renderer;
		r.setAttribute('flow', settings.flow);
		r.setAttribute('max-inline-size', widths[settings.width]);
		r.setAttribute('max-column-count', settings.spread ? '2' : '1');
		r.setAttribute('margin', '48px');
		r.setAttribute('gap', '6%');
		r.setStyles?.(bookCSS(settings));
	}

	function update<K extends keyof ReaderSettings>(key: K, value: ReaderSettings[K]) {
		settings[key] = value;
		saveSettings($state.snapshot(settings));
		applySettings();
	}

	function goToc(href: string) {
		view?.goTo(href);
		panel = '';
		chrome = false;
	}
</script>

<svelte:head><title>{book ? `${book.title} · WeRead` : 'Reading · WeRead'}</title></svelte:head>
<svelte:window onpagehide={onPageHide} />
<svelte:document onvisibilitychange={onHide} />

{#snippet tocList(items: TocItem[])}
	<ul>
		{#each items as item}
			<li>
				<button class:current={item.href === currentHref} onclick={() => goToc(item.href)}>{item.label}</button>
				{#if item.subitems?.length}{@render tocList(item.subitems)}{/if}
			</li>
		{/each}
	</ul>
{/snippet}

<div class="reader" style:--rbg={theme.bg} style:--rfg={theme.fg} data-theme={settings.theme}>
	<header class="bar top" class:hidden={!chrome && !panel}>
		<a class="icon-btn" href={book ? `/books/${book.id}` : '/'} aria-label="Close book" onclick={(e) => (e.preventDefault(), close())}>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M15.4 5.4 14 4l-8 8 8 8 1.4-1.4L8.8 12z"/></svg>
		</a>
		<div class="heading">
			<div class="book-title">{book?.title ?? ''}</div>
			{#if chapter}<div class="chapter">{chapter}</div>{/if}
		</div>
		<button class="icon-btn" aria-label="Contents" aria-pressed={panel === 'toc'} onclick={() => (panel = panel === 'toc' ? '' : 'toc')} disabled={!toc.length}>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M3 5h2v2H3zm4 0h14v2H7zM3 11h2v2H3zm4 0h14v2H7zm-4 6h2v2H3zm4 0h14v2H7z"/></svg>
		</button>
		<button class="icon-btn" aria-label="Reading settings" aria-pressed={panel === 'settings'} onclick={() => (panel = panel === 'settings' ? '' : 'settings')}>
			<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M9.6 4h2.2l5.4 14h-2.3l-1.4-3.8H7.9L6.5 18H4.2zm-1 8.2h4.6L10.7 6zM18 9h2v2h2v2h-2v2h-2v-2h-2v-2h2z"/></svg>
		</button>
	</header>

	<div class="stage" bind:this={stage}></div>

	{#if settings.flow === 'paginated' && !loading && !error}
		<!-- Large hit areas outside the text column (the iframe handles taps on the text itself). -->
		<button class="edge left" aria-label="Previous page" onclick={() => view?.goLeft()}></button>
		<button class="edge right" aria-label="Next page" onclick={() => view?.goRight()}></button>
	{/if}

	{#if loading}
		<div class="overlay"><div class="spinner" aria-label="Opening book"></div></div>
	{:else if error}
		<div class="overlay">
			<div class="error">
				<p>{error}</p>
				<a class="btn" href={book ? `/books/${book.id}` : '/'}>Back</a>
			</div>
		</div>
	{/if}

	<footer class="bar bottom" class:hidden={!chrome && !panel}>
		<input
			type="range"
			min="0"
			max="1"
			step="0.0005"
			value={fraction}
			aria-label="Position in book"
			onchange={(e) => view?.goToFraction(parseFloat(e.currentTarget.value))}
		/>
		<span class="pct">{Math.round(fraction * 100)}%</span>
	</footer>

	{#if panel === 'toc'}
		<aside class="panel toc" aria-label="Table of contents">
			<h2>Contents</h2>
			{@render tocList(toc)}
		</aside>
	{:else if panel === 'settings'}
		<aside class="panel settings" aria-label="Reading settings">
			<div class="group themes">
				{#each Object.entries(themes) as [key, t]}
					<button
						class="swatch"
						style:background={t.bg}
						style:color={t.fg}
						aria-pressed={settings.theme === key}
						onclick={() => update('theme', key as ReaderSettings['theme'])}>{t.label}</button>
				{/each}
			</div>
			<div class="group row">
				<span>Text size</span>
				<div class="stepper">
					<button onclick={() => update('fontSize', Math.max(70, settings.fontSize - 10))} aria-label="Smaller text">A−</button>
					<span>{settings.fontSize}%</span>
					<button onclick={() => update('fontSize', Math.min(220, settings.fontSize + 10))} aria-label="Larger text">A+</button>
				</div>
			</div>
			<div class="group row">
				<span>Line spacing</span>
				<div class="seg">
					{#each [1.3, 1.5, 1.8] as v}
						<button aria-pressed={settings.lineHeight === v} onclick={() => update('lineHeight', v)}>{v}</button>
					{/each}
				</div>
			</div>
			<div class="group row">
				<span>Font</span>
				<div class="seg">
					{#each [['book', 'Book'], ['serif', 'Serif'], ['sans', 'Sans']] as [v, l]}
						<button aria-pressed={settings.font === v} onclick={() => update('font', v as ReaderSettings['font'])}>{l}</button>
					{/each}
				</div>
			</div>
			<div class="group row">
				<span>Layout</span>
				<div class="seg">
					<button aria-pressed={settings.flow === 'paginated'} onclick={() => update('flow', 'paginated')}>Pages</button>
					<button aria-pressed={settings.flow === 'scrolled'} onclick={() => update('flow', 'scrolled')}>Scroll</button>
				</div>
			</div>
			<div class="group row">
				<span>Width</span>
				<div class="seg">
					{#each [['narrow', 'Narrow'], ['normal', 'Normal'], ['wide', 'Wide']] as [v, l]}
						<button aria-pressed={settings.width === v} onclick={() => update('width', v as ReaderSettings['width'])}>{l}</button>
					{/each}
				</div>
			</div>
			<label class="group row check">
				<span>Two pages on wide screens</span>
				<input type="checkbox" checked={settings.spread} onchange={(e) => update('spread', e.currentTarget.checked)} />
			</label>
			<label class="group row check">
				<span>Justify text</span>
				<input type="checkbox" checked={settings.justify} onchange={(e) => update('justify', e.currentTarget.checked)} />
			</label>
		</aside>
	{/if}
</div>

<style>
	.reader {
		position: fixed;
		inset: 0;
		background: var(--rbg);
		color: var(--rfg);
		overflow: hidden;
	}
	.stage {
		position: absolute;
		inset: 0;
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
		background: color-mix(in srgb, var(--rbg) 92%, transparent);
		backdrop-filter: blur(8px);
		transition:
			opacity 0.2s,
			transform 0.2s;
	}
	.top {
		top: 0;
		padding-top: max(0.5rem, env(safe-area-inset-top));
		border-bottom: 1px solid color-mix(in srgb, var(--rfg) 12%, transparent);
	}
	.bottom {
		bottom: 0;
		padding-bottom: max(0.6rem, env(safe-area-inset-bottom));
		border-top: 1px solid color-mix(in srgb, var(--rfg) 12%, transparent);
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
	.icon-btn:hover {
		background: color-mix(in srgb, var(--rfg) 10%, transparent);
	}
	.icon-btn[aria-pressed='true'] {
		background: color-mix(in srgb, var(--rfg) 14%, transparent);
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
		font-family: var(--font-serif);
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
		min-width: 3em;
		text-align: right;
		font-variant-numeric: tabular-nums;
		opacity: 0.8;
	}
	.edge {
		position: absolute;
		top: 64px;
		bottom: 64px;
		width: 6vw;
		min-width: 24px;
		z-index: 2;
		background: transparent;
		border: 0;
		cursor: pointer;
	}
	.edge.left {
		left: 0;
	}
	.edge.right {
		right: 0;
	}
	.overlay {
		position: absolute;
		inset: 0;
		display: grid;
		place-items: center;
		z-index: 4;
		background: var(--rbg);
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
		border: 3px solid color-mix(in srgb, var(--rfg) 20%, transparent);
		border-top-color: var(--rfg);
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
		width: min(360px, calc(100vw - 1.5rem));
		max-height: calc(100% - 140px);
		overflow: auto;
		padding: 1rem;
		border-radius: 14px;
		background: var(--rbg);
		color: var(--rfg);
		border: 1px solid color-mix(in srgb, var(--rfg) 15%, transparent);
		box-shadow: 0 12px 40px rgb(0 0 0 / 0.25);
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
	.toc ul :global(ul) {
		padding-left: 1rem;
	}
	.toc button {
		display: block;
		width: 100%;
		text-align: left;
		padding: 0.45rem 0.5rem;
		border: 0;
		border-radius: 6px;
		background: transparent;
		cursor: pointer;
		font-size: 0.92rem;
	}
	.toc button:hover {
		background: color-mix(in srgb, var(--rfg) 8%, transparent);
	}
	.toc button.current {
		font-weight: 700;
		background: color-mix(in srgb, var(--rfg) 10%, transparent);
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
	.themes {
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: 0.5rem;
	}
	.swatch {
		padding: 0.6rem 0;
		border-radius: 10px;
		border: 2px solid color-mix(in srgb, var(--rfg) 15%, transparent);
		cursor: pointer;
		font-family: var(--font-serif);
	}
	.swatch[aria-pressed='true'] {
		border-color: var(--accent);
	}
	.seg,
	.stepper {
		display: flex;
		border-radius: 8px;
		overflow: hidden;
		border: 1px solid color-mix(in srgb, var(--rfg) 18%, transparent);
	}
	.seg button,
	.stepper button {
		border: 0;
		background: transparent;
		padding: 0.35rem 0.7rem;
		cursor: pointer;
		font-size: 0.85rem;
	}
	.seg button + button {
		border-left: 1px solid color-mix(in srgb, var(--rfg) 18%, transparent);
	}
	.seg button[aria-pressed='true'] {
		background: color-mix(in srgb, var(--rfg) 14%, transparent);
		font-weight: 600;
	}
	.stepper span {
		padding: 0.35rem 0.5rem;
		font-size: 0.85rem;
		min-width: 3.5em;
		text-align: center;
		font-variant-numeric: tabular-nums;
	}
	.check input {
		width: 18px;
		height: 18px;
		accent-color: var(--accent);
	}
</style>
