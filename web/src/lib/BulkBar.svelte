<script lang="ts">
	import { api, type BulkAction, type MetadataChanges, type ReadingList } from './api.ts';
	import CombineDialog from './CombineDialog.svelte';
	import { isAdmin } from './session.svelte.ts';

	// Actions for the books picked in selection mode. Each action runs as one
	// request; the parent refreshes the grid afterwards.
	let { ids, onclear, ondone }: { ids: number[]; onclear: () => void; ondone: (message: string) => void } = $props();

	let menu = $state<'' | 'list' | 'tag' | 'untag' | 'edit'>('');
	let edit = $state({ authors: '', series: '', number: false, language: '', publisher: '' });
	let lists = $state<ReadingList[] | null>(null);
	let tagName = $state('');
	let newList = $state('');
	let busy = $state(false);
	let combining = $state(false);
	let tagSuggestions = $state<string[]>([]);
	let root = $state<HTMLElement>();

	const n = $derived(ids.length);
	const plural = (k: number) => `${k} book${k === 1 ? '' : 's'}`;

	async function run(action: Omit<BulkAction, 'bookIds'>, done: (changed: number) => string) {
		busy = true;
		try {
			const { changed } = await api.bulk({ ...action, bookIds: ids });
			menu = '';
			ondone(done(changed));
		} catch (e) {
			ondone(`Couldn't do that: ${(e as Error).message}`);
		} finally {
			busy = false;
		}
	}

	async function openMenu(m: typeof menu) {
		menu = menu === m ? '' : m;
		tagName = '';
		if (m === 'list' && !lists) lists = (await api.lists()).filter((l) => !l.query);
	}

	async function createAndAdd(e: SubmitEvent) {
		e.preventDefault();
		const name = newList.trim();
		if (!name) return;
		const l = await api.createList(name);
		lists = [l, ...(lists ?? [])];
		newList = '';
		run({ action: 'addToList', listId: l.id }, (c) => `Added ${plural(c)} to ${l.name}`);
	}

	async function suggestTags() {
		const q = tagName.trim();
		if (!q) return (tagSuggestions = []);
		const { items } = await api.facets('tags', { q, limit: 8, sort: 'count' });
		tagSuggestions = items.map((t) => t.name);
	}

	function submitTag(e: SubmitEvent) {
		e.preventDefault();
		const tag = tagName.trim();
		if (!tag) return;
		if (menu === 'tag') run({ action: 'tag', tag }, (c) => `Tagged ${plural(c)} “${tag}”`);
		else run({ action: 'untag', tag }, (c) => `Removed “${tag}” from ${plural(c)}`);
	}

	async function submitEdit(e: SubmitEvent) {
		e.preventDefault();
		const changes: MetadataChanges = {};
		const authors = edit.authors.split(/\s*(?:&|;)\s*/).filter(Boolean);
		if (authors.length) changes.authors = authors;
		if (edit.series.trim()) changes.series = edit.series.trim();
		if (edit.language.trim()) changes.language = edit.language.trim();
		if (edit.publisher.trim()) changes.publisher = edit.publisher.trim();
		const numberSeries = edit.number && !!changes.series;
		if (!Object.keys(changes).length) return;
		await runEdit(changes, numberSeries, (c) => `Updated ${plural(c)}`);
		edit = { authors: '', series: '', number: false, language: '', publisher: '' };
	}
	async function clearEdits() {
		const all: MetadataChanges = { title: null, subtitle: null, authors: null, series: null, seriesIndex: null,
			language: null, publisher: null, published: null, isbn: null, description: null };
		await runEdit(all, false, (c) => `Restored file details for ${plural(c)}`);
	}
	async function runEdit(changes: MetadataChanges, numberSeries: boolean, done: (n: number) => string) {
		busy = true;
		try {
			const { changed } = await api.editBooks(ids, changes, numberSeries);
			menu = '';
			ondone(done(changed));
		} catch (e) {
			ondone(`Couldn't do that: ${(e as Error).message}`);
		} finally {
			busy = false;
		}
	}

	function onWindowClick(e: MouseEvent) {
		if (menu && root && !root.contains(e.target as Node)) menu = '';
	}
</script>

<svelte:window onclick={onWindowClick} />

<div class="bar" role="toolbar" aria-label="Selected books" bind:this={root}>
	<strong class="n">{n} selected</strong>
	<div class="actions">
		<button disabled={!n || busy} onclick={() => run({ action: 'favorite' }, (c) => `Favorited ${plural(c)}`)}>♥ Favorite</button>
		<button disabled={!n || busy} onclick={() => run({ action: 'unfavorite' }, (c) => `Unfavorited ${plural(c)}`)}>Unfavorite</button>
		<div class="pop">
			<button disabled={!n || busy} aria-expanded={menu === 'list'} onclick={() => openMenu('list')}>Add to list ▾</button>
			{#if menu === 'list'}
				<div class="menu">
					{#each lists ?? [] as l (l.id)}
						<button class="item" onclick={() => run({ action: 'addToList', listId: l.id }, (c) => `Added ${plural(c)} to ${l.name}`)}>
							{l.name}<span class="muted">{l.count}</span>
						</button>
					{/each}
					<form onsubmit={createAndAdd}>
						<input bind:value={newList} placeholder="New list…" aria-label="New list name" />
					</form>
				</div>
			{/if}
		</div>
		<div class="pop">
			<button disabled={!n || busy} aria-expanded={menu === 'tag'} onclick={() => openMenu('tag')}>Tag…</button>
			{#if menu === 'tag' || menu === 'untag'}
				<form class="menu" onsubmit={submitTag}>
					<div class="seg">
						<button type="button" aria-pressed={menu === 'tag'} onclick={() => (menu = 'tag')}>Add tag</button>
						<button type="button" aria-pressed={menu === 'untag'} onclick={() => (menu = 'untag')}>Remove tag</button>
					</div>
					<!-- svelte-ignore a11y_autofocus -->
					<input list="bulk-tags" bind:value={tagName} oninput={suggestTags} placeholder="Tag name" aria-label="Tag name" autofocus />
					<datalist id="bulk-tags">{#each tagSuggestions as t}<option value={t}></option>{/each}</datalist>
					<button type="submit" class="primary" disabled={!tagName.trim() || busy}>{menu === 'tag' ? 'Add' : 'Remove'}</button>
				</form>
			{/if}
		</div>
		{#if isAdmin()}
		<div class="pop">
			<button disabled={!n || busy} aria-expanded={menu === 'edit'} onclick={() => openMenu('edit')}>Edit details…</button>
			{#if menu === 'edit'}
				<form class="menu edit" onsubmit={submitEdit}>
					<p class="muted note">Fill in what to set on all {plural(n)}. Empty fields are left alone.</p>
					<label>Authors <input bind:value={edit.authors} placeholder="e.g. Jane Doe & John Roe" /></label>
					<label>Series <input bind:value={edit.series} placeholder="Series name" /></label>
					<label class="check"><input type="checkbox" bind:checked={edit.number} disabled={!edit.series.trim()} /> Number them 1, 2, 3… in the order selected</label>
					<label>Language <input bind:value={edit.language} placeholder="e.g. en" /></label>
					<label>Publisher <input bind:value={edit.publisher} /></label>
					<button type="submit" class="primary" disabled={busy}>Apply to {plural(n)}</button>
					<button type="button" class="link" onclick={clearEdits} disabled={busy}>Undo all my edits on these books</button>
				</form>
			{/if}
		</div>
		<button disabled={n < 2 || busy} onclick={() => ((menu = ''), (combining = true))} title="Read several text files as one book">Combine…</button>
		{/if}
		<button disabled={!n || busy} onclick={() => run({ action: 'status', status: 'finished' }, (c) => `Marked ${plural(c)} finished`)}>Mark finished</button>
		<button disabled={!n || busy} onclick={() => run({ action: 'status', status: 'unread' }, (c) => `Marked ${plural(c)} unread`)}>Mark unread</button>
	</div>
	<button class="done" onclick={onclear}>Done</button>
	{#if combining}<CombineDialog bookIds={ids} onclose={() => (combining = false)} />{/if}
</div>

<style>
	.bar {
		position: fixed;
		left: 50%;
		bottom: 1rem;
		transform: translateX(-50%);
		z-index: 30;
		display: flex;
		align-items: center;
		gap: 0.75rem;
		width: max-content;
		max-width: calc(100vw - 2rem);
		padding: 0.55rem 0.75rem;
		border-radius: 14px;
		background: var(--surface);
		border: 1px solid var(--border);
		box-shadow: 0 10px 30px rgb(0 0 0 / 0.25);
	}
	.n {
		white-space: nowrap;
		padding: 0 0.25rem;
	}
	.actions {
		display: flex;
		gap: 0.35rem;
	}
	@media (max-width: 900px) {
		.bar {
			flex-wrap: wrap;
		}
		.actions {
			flex-wrap: wrap;
		}
	}
	button {
		font: inherit;
		font-size: 0.88rem;
		padding: 0.35rem 0.75rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--surface-2);
		color: var(--text);
		cursor: pointer;
		white-space: nowrap;
	}
	button:disabled {
		opacity: 0.5;
		cursor: default;
	}
	.done,
	.primary {
		background: var(--accent);
		border-color: var(--accent);
		color: #fff;
	}
	.pop {
		position: relative;
	}
	.menu {
		position: absolute;
		bottom: calc(100% + 8px);
		left: 0;
		min-width: 14rem;
		max-height: 50vh;
		overflow: auto;
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		padding: 0.5rem;
		border-radius: 10px;
		background: var(--surface);
		border: 1px solid var(--border);
		box-shadow: var(--shadow);
	}
	.item {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		border: 0;
		background: none;
		text-align: left;
	}
	.item:hover {
		background: var(--surface-2);
	}
	input {
		font: inherit;
		font-size: 0.88rem;
		padding: 0.4rem 0.6rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.edit {
		min-width: 19rem;
	}
	.edit label {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		font-size: 0.8rem;
		font-weight: 600;
	}
	.edit label.check {
		flex-direction: row;
		align-items: center;
		font-weight: 400;
	}
	.note {
		margin: 0;
		font-size: 0.78rem;
	}
	.link {
		border: 0;
		background: none;
		color: var(--muted);
		text-decoration: underline;
		font-size: 0.8rem;
	}
	.seg {
		display: flex;
		gap: 0.25rem;
	}
	.seg button {
		flex: 1;
	}
	.seg button[aria-pressed='true'] {
		background: var(--surface);
		border-color: var(--accent);
		font-weight: 600;
	}
</style>
