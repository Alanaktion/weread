<script lang="ts">
	import { page } from '$app/state';
	import { api, authorNames, downloadUrl, formatBytes, isComic, type Book, type Progress } from '#lib/api.ts';
	import Cover from '#lib/Cover.svelte';
	import AppHeader from '#lib/AppHeader.svelte';
	import ListPicker from '#lib/ListPicker.svelte';
	import EditDetails from '#lib/EditDetails.svelte';
	import { isAdmin } from '#lib/session.svelte.ts';
	import Shelf from '#lib/Shelf.svelte';
	import { seriesNumber } from '#lib/series.ts';
	import { goto } from '$app/navigation';
	import { useShortcuts } from '#lib/shortcuts.svelte.ts';

	let book = $state<Book | null>(null);
	let picker = $state<ListPicker>();
	let error = $state('');

	let seriesBooks = $state<Book[]>([]);
	let byAuthor = $state<Book[]>([]);
	let similar = $state<Book[]>([]);

	let editing = $state(false);
	let reload = $state(0);

	$effect(() => {
		const id = page.params.id!;
		void reload;
		editing = false;
		book = null;
		error = '';
		seriesBooks = [];
		byAuthor = [];
		similar = [];
		api.similar(id).then((r) => (similar = r)).catch(() => {});
		api.book(id)
			.then((b) => {
				book = b;
				// Jumping-off points: the rest of the series and more by the author.
				if (b.series) api.books({ series: b.series.id, sort: 'series', limit: 60 }).then((r) => (seriesBooks = r.books));
				const a = b.authors[0];
				if (a)
					api.books({ author: a.id, sort: 'series', limit: 25 }).then(
						(r) => (byAuthor = r.books.filter((x) => x.id !== b.id && x.series?.id !== b.series?.id).slice(0, 20))
					);
			})
			.catch((e) => (error = e.message));
	});

	const seriesPos = $derived(book ? seriesBooks.findIndex((b) => b.id === book!.id) : -1);
	const prevInSeries = $derived(seriesPos > 0 ? seriesBooks[seriesPos - 1] : null);
	const nextInSeries = $derived(seriesPos >= 0 && seriesPos < seriesBooks.length - 1 ? seriesBooks[seriesPos + 1] : null);

	const pct = $derived(book?.progress ? Math.round(book.progress.percent * 100) : 0);
	const readable = $derived(book?.files?.length ? true : false);

	// A combined book reads several text files in order; they can be
	// reordered or split back into their own books.
	const parts = $derived(book?.files?.some((f) => f.part) ? book.files : null);
	let confirmSplit = $state(false);
	let partsBusy = $state(false);
	let partsError = $state('');
	const fileName = (p: string) => p.slice(p.lastIndexOf('/') + 1).replace(/\.txt$/i, '');
	async function partsAction(f: () => Promise<unknown>) {
		partsBusy = true;
		partsError = '';
		try {
			await f();
		} catch (e) {
			partsError = (e as Error).message;
		} finally {
			partsBusy = false;
		}
	}
	const moveFile = (i: number, by: number) =>
		partsAction(async () => {
			const ids = parts!.map((f) => f.id);
			[ids[i], ids[i + by]] = [ids[i + by], ids[i]];
			await api.reorderParts(book!.id, ids);
			reload++;
		});
	const splitOff = (fileId: number) =>
		partsAction(async () => {
			await api.splitBook(book!.id, [fileId]);
			if (parts!.length <= 2) return afterSplitAll();
			reload++;
		});
	const splitAll = () =>
		partsAction(async () => {
			await api.splitBook(book!.id);
			afterSplitAll();
		});
	function afterSplitAll() {
		const p = parts![0].path;
		const dir = p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '';
		goto(dir ? `/?folder=${encodeURIComponent(dir)}&label=${encodeURIComponent(dir)}` : '/');
	}

	async function setStatus(status: Progress['status']) {
		if (!book) return;
		const update: Parameters<typeof api.saveProgress>[1] = { status };
		if (status === 'unread') Object.assign(update, { locator: '', percent: 0 });
		book.progress = await api.saveProgress(book.id, update);
	}

	async function toggleFavorite() {
		if (!book) return;
		const on = !book.favorite;
		book.favorite = on;
		try {
			await api.setFavorite(book.id, on);
		} catch {
			book.favorite = !on;
		}
	}

	let addingTag = $state(false);
	let tagInput = $state('');
	let tagSuggestions = $state<string[]>([]);
	let tagError = $state('');

	async function suggestTags() {
		const q = tagInput.trim();
		if (!q) return (tagSuggestions = []);
		const { items } = await api.facets('tags', { q, limit: 8, sort: 'count' });
		tagSuggestions = items.map((t) => t.name);
	}
	async function addTag() {
		if (!book || !tagInput.trim()) return;
		tagError = '';
		try {
			const t = await api.addTag(book.id, tagInput.trim());
			const tags = (book.tags ?? []).filter((x) => x.id !== t.id);
			book.tags = [...tags, t].sort((a, b) => a.name.localeCompare(b.name));
			tagInput = '';
			tagSuggestions = [];
		} catch (e) {
			tagError = (e as Error).message;
		}
	}
	async function removeTag(tagId: number) {
		if (!book) return;
		await api.removeTag(book.id, tagId);
		book.tags = book.tags?.filter((t) => t.id !== tagId);
	}

	const has = () => !!book;
	const canRead = () => !!book && readable && !book.missing;
	const readHref = () => `/${isComic(book!) ? 'comic' : 'read'}/${book!.id}`;
	const openEditor = () => (editing = !editing); // the form focuses its first field
	useShortcuts('Book', [
		{ keys: ['r', 'Enter'], label: 'Read', run: () => void goto(readHref()), when: canRead },
		{ keys: ['f'], label: 'Favorite', run: () => void toggleFavorite(), when: has },
		{ keys: ['l'], label: 'Add to list', run: () => void picker?.openMenu(), when: has },
		{ keys: ['x'], label: 'Mark as finished', run: () => void setStatus('finished'), when: () => !!book && book.progress?.status !== 'finished' },
		{ keys: ['u'], label: 'Mark as unread', run: () => void setStatus('unread'), when: () => !!book?.progress && book.progress.status !== 'unread' },
		{ keys: ['e'], label: 'Edit details', run: () => void openEditor(), when: () => has() && isAdmin() },
		{ keys: ['t'], label: 'Add tag', run: () => (addingTag = true), when: has },
		{ keys: ['['], label: 'Previous in series', run: () => void goto(`/books/${prevInSeries!.id}`), when: () => !!prevInSeries },
		{ keys: [']'], label: 'Next in series', run: () => void goto(`/books/${nextInSeries!.id}`), when: () => !!nextInSeries }
	]);

	// Rounded, since most counts are estimates; reading time at 250 words a minute.
	function lengthText(words: number) {
		const round = words < 1000 ? words : Math.round(words / 1000) * 1000;
		const mins = Math.round(words / 250);
		const time = mins < 60 ? `${Math.max(1, mins)} min` : `${Math.floor(mins / 60)} h ${mins % 60} min`;
		return `about ${round.toLocaleString()} word${round === 1 ? '' : 's'} · ${time} read`;
	}

	function seriesLabel(b: Book) {
		if (!b.series) return '';
		return b.series.index != null ? `${b.series.name} #${b.series.index}` : b.series.name;
	}
	const filterHref = (key: string, id: number, label: string) =>
		`/?${key}=${id}&label=${encodeURIComponent(label)}`;
</script>

<svelte:head><title>{book ? `${book.title} · WeRead` : 'WeRead'}</title></svelte:head>

<AppHeader />

<main>
	{#if error}
		<p class="center">Couldn't load this book: {error}</p>
	{:else if book}
		<div class="layout">
			<div class="cover"><Cover {book} eager sizes="(max-width: 600px) 60vw, 300px" /></div>
			<div class="info">
				{#if book.series}
					<a class="series" href="/series/{book.series.id}">{seriesLabel(book)}</a>
				{/if}
				<h1>{book.title}</h1>
				{#if book.subtitle}<p class="subtitle">{book.subtitle}</p>{/if}
				<p class="authors">
					{#each book.authors as a, i}
						{#if i > 0}{', '}{/if}<a href="/authors/{a.id}">{a.name}</a>
					{:else}
						<span class="muted">Unknown author</span>
					{/each}
				</p>

				{#if book.missing}
					<p class="warn">The file for this book is missing from the library folder.</p>
				{/if}

				<div class="actions">
					{#if readable && !book.missing}
						<a class="btn primary" href="/{isComic(book) ? 'comic' : 'read'}/{book.id}">
							{#if book.progress?.status === 'reading' && pct > 0}Continue reading · {pct}%{:else if book.progress?.status === 'finished'}Read again{:else}Start reading{/if}
						</a>
					{/if}
					<button
						class="btn fav"
						aria-pressed={book.favorite}
						onclick={toggleFavorite}
						title={book.favorite ? 'Remove from favorites' : 'Add to favorites'}
					>
						<svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
							<path
								fill={book.favorite ? 'currentColor' : 'none'}
								stroke="currentColor"
								stroke-width="2"
								d="M12 20.5s-7.5-4.6-7.5-10.2A4.3 4.3 0 0 1 12 7.6a4.3 4.3 0 0 1 7.5 2.7c0 5.6-7.5 10.2-7.5 10.2Z"
							/>
						</svg>
						Favorite
					</button>
					<ListPicker bind:book bind:this={picker} />
					{#if book.progress?.status !== 'finished'}
						<button class="btn" onclick={() => setStatus('finished')}>Mark as finished</button>
					{/if}
					{#if book.progress && book.progress.status !== 'unread'}
						<button class="btn" onclick={() => setStatus('unread')}>Mark as unread</button>
					{/if}
					{#if isAdmin()}<button class="btn" aria-expanded={editing} onclick={() => void openEditor()}>Edit details</button>{/if}
				</div>
				{#if editing && isAdmin()}
					<EditDetails bookId={book.id} onsaved={() => reload++} oncancel={() => (editing = false)} />
				{/if}

				{#if book.series && seriesBooks.length > 1}
					<nav class="series-nav" aria-label="Series">
						{#if prevInSeries}
							<a href="/books/{prevInSeries.id}">← {seriesNumber(prevInSeries)} {prevInSeries.title}</a>
						{:else}<span></span>{/if}
						<span class="muted">Book {seriesPos + 1} of {seriesBooks.length}</span>
						{#if nextInSeries}
							<a href="/books/{nextInSeries.id}">{seriesNumber(nextInSeries)} {nextInSeries.title} →</a>
						{:else}<span></span>{/if}
					</nav>
				{/if}

				{#if book.description}
					<div class="description">
						{#each book.description.split(/\n{2,}/) as para}<p>{para}</p>{/each}
					</div>
				{/if}

				<dl class="meta">
					{#if book.publisher}<dt>Publisher</dt><dd>{book.publisher}</dd>{/if}
					{#if book.publishedAt}<dt>Published</dt><dd>{book.publishedAt.slice(0, 10)}</dd>{/if}
					{#if book.language}<dt>Language</dt><dd>{book.language}</dd>{/if}
					{#if book.isbn}<dt>ISBN</dt><dd>{book.isbn}</dd>{/if}
					{#if book.pages}<dt>Length</dt><dd>{book.pages.toLocaleString()} pages</dd>
					{:else if book.words}<dt>Length</dt><dd>{lengthText(book.words)}</dd>{/if}
					{#if book.progress?.finishedAt}<dt>Finished</dt><dd>{new Date(book.progress.finishedAt).toLocaleDateString()}</dd>{/if}
					<dt>Added</dt><dd>{new Date(book.addedAt).toLocaleDateString()}</dd>
				</dl>

				{#if book.lists?.length}
					<p class="in-lists muted">
						{'In '}{#each book.lists as l, i}{#if i > 0}{', '}{/if}<a href="/lists/{l.id}">{l.name}</a>{/each}
					</p>
				{/if}

				<div class="tags">
					{#each book.tags ?? [] as t (t.id)}
						<span class="tag" class:mine={t.origin === 'user'}>
							<a href={filterHref('tag', t.id, t.name)}>{t.name}</a>
							{#if t.origin === 'user'}
								<button class="untag" aria-label="Remove tag {t.name}" onclick={() => removeTag(t.id)}>×</button>
							{/if}
						</span>
					{/each}
					{#if addingTag}
						<form class="tag-form" onsubmit={(e) => (e.preventDefault(), addTag())}>
							<!-- svelte-ignore a11y_autofocus -->
							<input
								list="tag-suggestions"
								bind:value={tagInput}
								oninput={suggestTags}
								onkeydown={(e) => e.key === 'Escape' && (addingTag = false)}
								onblur={() => !tagInput && (addingTag = false)}
								placeholder="Tag name"
								aria-label="New tag"
								autofocus
							/>
							<datalist id="tag-suggestions">
								{#each tagSuggestions as name}<option value={name}></option>{/each}
							</datalist>
						</form>
					{:else}
						<button class="tag add" onclick={() => (addingTag = true)}>+ Add tag</button>
					{/if}
				</div>
				{#if tagError}<p class="muted small">{tagError}</p>{/if}

				{#if parts}
					<h2>Parts <span class="parts-note muted">{parts.length} files, read in this order</span></h2>
					<ol class="files parts">
						{#each parts as f, i (f.id)}
							<li>
								<span class="num muted">{i + 1}</span>
								<span class="path" title={f.path}>{fileName(f.path)}</span>
								<span class="muted">{formatBytes(f.size)}</span>
								{#if isAdmin()}<span class="part-tools">
									<button disabled={partsBusy || i === 0} onclick={() => moveFile(i, -1)} aria-label="Move {fileName(f.path)} up">↑</button>
									<button disabled={partsBusy || i === parts.length - 1} onclick={() => moveFile(i, 1)} aria-label="Move {fileName(f.path)} down">↓</button>
									<button disabled={partsBusy} onclick={() => splitOff(f.id)} title="Make this file its own book again">Split off</button>
								</span>{/if}
								<a href={downloadUrl(book.id, f.id)} download>Download</a>
							</li>
						{/each}
					</ol>
					{#if partsError}<p class="muted small">{partsError}</p>{/if}
					{#if isAdmin()}<p class="split">
						{#if confirmSplit}
							<button class="btn small danger" disabled={partsBusy} onclick={splitAll}>Split into {parts.length} books</button>
							<button class="btn small" onclick={() => (confirmSplit = false)}>Cancel</button>
							<span class="muted small">Each file becomes its own book again. Your place in this book isn't kept.</span>
						{:else}
							<button class="btn small" onclick={() => (confirmSplit = true)}>Split back into separate books…</button>
						{/if}
					</p>{/if}
				{:else if book.files?.length}
					{@const chapters = book.chapters && book.files.length > 1}
					<h2>{chapters ? 'Chapters' : 'Files'}{#if chapters}<span class="parts-note muted"> {book.files.length} chapters, read in this order</span>{/if}</h2>
					<ul class="files">
						{#each book.files as f (f.id)}
							<li>
								<span class="fmt">{f.format === 'imgdir' ? 'images' : f.format}</span>
								<span class="path muted" title={f.path}>{f.path}</span>
								<span class="muted">{f.pages ? `${f.pages} pages · ` : ''}{formatBytes(f.size)}</span>
								{#if f.format !== 'imgdir'}<a href={downloadUrl(book.id, f.id)} download>Download</a>{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		</div>

		<div class="more">
			{#if book.series && seriesBooks.length > 1}
				<Shelf title="More in {book.series.name}" books={seriesBooks} href="/series/{book.series.id}">
					{#snippet label(b)}{seriesNumber(b) || ' '}{/snippet}
				</Shelf>
			{/if}
			{#if byAuthor.length}
				<Shelf title="More by {book.authors[0].name}" books={byAuthor} href="/authors/{book.authors[0].id}" />
			{/if}
			{#if similar.length}
				<Shelf title="You might also like" books={similar} />
			{/if}
		</div>
	{:else}
		<p class="center muted">Loading…</p>
	{/if}
</main>

<style>
	main {
		max-width: 1000px;
		margin: 0 auto;
		padding: 2rem 1.25rem 4rem;
	}
	.center {
		text-align: center;
		padding: 3rem 0;
	}
	.layout {
		display: grid;
		grid-template-columns: 260px 1fr;
		gap: 2.5rem;
		align-items: start;
	}
	.cover {
		position: sticky;
		top: 1rem;
	}
	.series {
		display: inline-block;
		font-size: 0.9rem;
		color: var(--accent);
		text-decoration: none;
		font-weight: 600;
		margin-bottom: 0.3rem;
	}
	h1 {
		font-size: clamp(1.7rem, 4vw, 2.5rem);
	}
	.subtitle {
		font-family: var(--font-serif);
		font-size: 1.15rem;
		margin: 0.4rem 0 0;
		color: var(--muted);
	}
	.authors {
		font-size: 1.05rem;
		margin: 0.6rem 0 0;
	}
	.authors a {
		text-decoration: none;
	}
	.authors a:hover {
		text-decoration: underline;
	}
	.fav[aria-pressed='true'] {
		color: #c2410c;
		border-color: currentColor;
	}
	.in-lists {
		font-size: 0.9rem;
		margin: 0 0 1rem;
	}
	.in-lists a {
		color: var(--text);
	}
	.series-nav {
		display: grid;
		grid-template-columns: 1fr auto 1fr;
		gap: 1rem;
		align-items: center;
		font-size: 0.88rem;
		padding: 0.6rem 0.9rem;
		border-radius: 10px;
		background: var(--surface-2);
		margin-bottom: 1.5rem;
	}
	.series-nav a {
		text-decoration: none;
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.series-nav a:last-child {
		text-align: right;
	}
	.more {
		margin-top: 3rem;
	}
	.warn {
		color: #b3261e;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.6rem;
		margin: 1.5rem 0;
	}
	.description {
		font-family: var(--font-serif);
		font-size: 1.05rem;
		line-height: 1.65;
	}
	.description p {
		margin: 0 0 0.9em;
	}
	.meta {
		display: grid;
		grid-template-columns: max-content 1fr;
		gap: 0.3rem 1.25rem;
		font-size: 0.9rem;
		margin: 1.5rem 0;
	}
	.meta dt {
		color: var(--muted);
	}
	.meta dd {
		margin: 0;
	}
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}
	.tags {
		margin-top: 0.75rem;
		align-items: center;
	}
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.82rem;
		padding: 0.2rem 0.7rem;
		border-radius: 999px;
		background: var(--surface-2);
		border: 1px solid transparent;
	}
	.tag a {
		text-decoration: none;
		color: inherit;
	}
	.tag.mine {
		border-color: var(--accent);
	}
	.untag {
		border: 0;
		background: none;
		padding: 0;
		font-size: 1rem;
		line-height: 1;
		color: var(--muted);
		cursor: pointer;
	}
	.untag:hover {
		color: var(--text);
	}
	.tag.add {
		border: 1px dashed var(--border);
		background: none;
		color: var(--muted);
		cursor: pointer;
	}
	.tag-form input {
		font: inherit;
		font-size: 0.82rem;
		padding: 0.2rem 0.7rem;
		border-radius: 999px;
		border: 1px solid var(--accent);
		background: var(--surface);
		color: var(--text);
		width: 10rem;
	}
	h2 {
		font-size: 1.1rem;
		margin: 2rem 0 0.6rem;
	}
	.parts-note {
		font-family: var(--font-ui);
		font-weight: 400;
		font-size: 0.8rem;
		margin-left: 0.3rem;
	}
	.parts .num {
		min-width: 1.5em;
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.part-tools {
		display: flex;
		gap: 0.2rem;
	}
	.part-tools button {
		font: inherit;
		font-size: 0.75rem;
		padding: 0.1rem 0.45rem;
		border: 1px solid var(--border);
		border-radius: 6px;
		background: var(--bg);
		color: var(--text);
		cursor: pointer;
	}
	.part-tools button:disabled {
		opacity: 0.35;
		cursor: default;
	}
	.btn.small {
		font-size: 0.8rem;
		padding: 0.25rem 0.6rem;
	}
	.btn.danger {
		color: #b42318;
		border-color: #b42318;
	}
	.split {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}
	.files {
		list-style: none;
		padding: 0;
		margin: 0;
		font-size: 0.9rem;
	}
	.files li {
		display: flex;
		gap: 0.75rem;
		align-items: baseline;
		padding: 0.5rem 0;
		border-top: 1px solid var(--border);
	}
	.fmt {
		text-transform: uppercase;
		font-weight: 700;
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		min-width: 3.5em;
	}
	.path {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	@media (max-width: 700px) {
		.layout {
			grid-template-columns: 1fr;
			gap: 1.5rem;
		}
		.cover {
			position: static;
			width: 55%;
			max-width: 220px;
			margin: 0 auto;
		}
		.info {
			text-align: left;
		}
	}
</style>
