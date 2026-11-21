<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, authorNames, type Book, type ReadingList } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import Cover from '#lib/Cover.svelte';
	import LibraryView from '#lib/LibraryView.svelte';

	let list = $state<ReadingList | null>(null);
	let books = $state<Book[]>([]);
	let error = $state('');
	let editing = $state(false);
	let editName = $state('');
	let editDesc = $state('');
	let confirmDelete = $state(false);

	async function load(id: string) {
		try {
			list = await api.list(id);
			books = [];
			if (list.query) return; // smart lists render as a library view
			// Lists are hand-curated, but page through in case one gets big.
			const all: Book[] = [];
			for (let offset = 0; ; offset += 500) {
				const res = await api.books({ list: id, sort: 'list', limit: 500, offset });
				all.push(...res.books);
				if (res.books.length < 500) break;
			}
			books = all;
		} catch (e) {
			error = (e as Error).message;
		}
	}
	$effect(() => {
		load(page.params.id!);
	});

	function startEdit() {
		if (!list) return;
		editName = list.name;
		editDesc = list.description;
		editing = true;
	}
	async function saveEdit(e: SubmitEvent) {
		e.preventDefault();
		if (!list) return;
		try {
			list = await api.updateList(list.id, { name: editName, description: editDesc });
			editing = false;
		} catch (err) {
			error = (err as Error).message;
		}
	}
	async function remove() {
		if (!list) return;
		await api.deleteList(list.id);
		goto('/lists');
	}

	async function removeBook(b: Book) {
		if (!list) return;
		books = books.filter((x) => x.id !== b.id);
		list.count--;
		await api.removeFromList(list.id, b.id);
	}

	async function move(from: number, to: number) {
		if (!list || to < 0 || to >= books.length || from === to) return;
		const next = [...books];
		const [b] = next.splice(from, 1);
		next.splice(to, 0, b);
		books = next;
		try {
			await api.moveInList(list.id, b.id, to);
		} catch {
			load(String(list.id));
		}
	}

	// Drag and drop reordering (buttons cover touch and keyboard).
	let dragFrom = $state(-1);
	let dragOver = $state(-1);

	const pct = (b: Book) => (b.progress ? Math.round(b.progress.percent * 100) : 0);
	const nextUp = $derived(books.find((b) => b.progress?.status !== 'finished'));
</script>

<svelte:head><title>{list ? `${list.name} · WeRead` : 'List · WeRead'}</title></svelte:head>

{#if list?.query}
	{@const saved = new URLSearchParams(list.query)}
	{#key list.id}
		<LibraryView title={list.name} base={{ list: list.id }} defaultSort={saved.get('sort') || 'title'} smart={false} statusFilter={!saved.get('status')}>
			{#snippet toolbar()}
				<span class="smart-badge">Smart list</span>
				<a class="btn" href="/?{list!.query}" title="Open these filters in the library to adjust and save again">Edit filters</a>
				{#if confirmDelete}
					<button class="btn danger" onclick={remove}>Delete list</button>
					<button class="btn" onclick={() => (confirmDelete = false)}>Keep</button>
				{:else}
					<button class="btn" onclick={() => (confirmDelete = true)}>Delete…</button>
				{/if}
			{/snippet}
			{#snippet empty()}
				<p>No books match this smart list's filters yet.</p>
			{/snippet}
		</LibraryView>
	{/key}
{:else}

<AppHeader />

<main>
	<a class="back muted" href="/lists">← All lists</a>
	{#if error}
		<p>Couldn't load this list: {error}</p>
	{:else if list}
		<div class="head">
			{#if editing}
				<form class="edit" onsubmit={saveEdit}>
					<input class="name-input" bind:value={editName} maxlength="200" aria-label="List name" required />
					<textarea bind:value={editDesc} rows="2" placeholder="Description (optional)" aria-label="Description"></textarea>
					<div class="row">
						<button class="btn primary">Save</button>
						<button type="button" class="btn" onclick={() => (editing = false)}>Cancel</button>
					</div>
				</form>
			{:else}
				<div>
					<h1>{list.name}</h1>
					{#if list.description}<p class="desc">{list.description}</p>{/if}
					<p class="muted stats">
						{list.count} book{list.count === 1 ? '' : 's'}{#if list.count}{` · ${list.count - list.unread} finished`}{/if}
					</p>
				</div>
				<div class="row">
					{#if nextUp}
						<a class="btn primary" href="/read/{nextUp.id}">Read next: {nextUp.title}</a>
					{/if}
					<button class="btn" onclick={startEdit}>Edit</button>
					{#if confirmDelete}
						<button class="btn danger" onclick={remove}>Delete list</button>
						<button class="btn" onclick={() => (confirmDelete = false)}>Keep</button>
					{:else}
						<button class="btn" onclick={() => (confirmDelete = true)}>Delete…</button>
					{/if}
				</div>
			{/if}
		</div>

		{#if books.length === 0}
			<div class="empty">
				<p>This list is empty.</p>
				<p class="muted">Open any book and use “Add to list”.</p>
			</div>
		{:else}
			<ol class="items">
				{#each books as b, i (b.id)}
					<li
						draggable="true"
						class:over={dragOver === i && dragFrom !== i}
						class:dragging={dragFrom === i}
						ondragstart={(e) => {
							dragFrom = i;
							e.dataTransfer?.setData('text/plain', String(b.id));
						}}
						ondragover={(e) => {
							e.preventDefault();
							dragOver = i;
						}}
						ondragend={() => {
							dragFrom = -1;
							dragOver = -1;
						}}
						ondrop={(e) => {
							e.preventDefault();
							move(dragFrom, i);
							dragFrom = -1;
							dragOver = -1;
						}}
					>
						<span class="handle" aria-hidden="true">⋮⋮</span>
						<span class="num muted">{i + 1}</span>
						<a class="thumb" href="/books/{b.id}"><Cover book={b} sizes="80px" /></a>
						<div class="info">
							<a class="title" href="/books/{b.id}">{b.title}</a>
							<div class="muted author">{authorNames(b) || 'Unknown author'}</div>
							{#if b.progress?.status === 'finished'}
								<div class="status done">Finished</div>
							{:else if b.progress?.status === 'reading'}
								<div class="status">{pct(b)}% read</div>
							{/if}
						</div>
						<div class="actions">
							<button class="icon-btn" aria-label="Move up" disabled={i === 0} onclick={() => move(i, i - 1)}>
								<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="m12 8-6 6 1.4 1.4 4.6-4.6 4.6 4.6L18 14z"/></svg>
							</button>
							<button class="icon-btn" aria-label="Move down" disabled={i === books.length - 1} onclick={() => move(i, i + 1)}>
								<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="m12 16 6-6-1.4-1.4-4.6 4.6-4.6-4.6L6 10z"/></svg>
							</button>
							<button class="icon-btn" aria-label="Remove from list" onclick={() => removeBook(b)}>
								<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M18.3 5.7 12 12l6.3 6.3-1.4 1.4L10.6 13.4 4.3 19.7 2.9 18.3 9.2 12 2.9 5.7 4.3 4.3l6.3 6.3 6.3-6.3z"/></svg>
							</button>
						</div>
					</li>
				{/each}
			</ol>
		{/if}
	{:else}
		<p class="muted">Loading…</p>
	{/if}
</main>
{/if}

<style>
	.smart-badge {
		padding: 0.1rem 0.55rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--accent);
		border: 1px solid var(--accent);
	}
	main {
		max-width: 860px;
		margin: 0 auto;
		padding: 1.25rem 1rem 4rem;
	}
	.back {
		display: inline-block;
		text-decoration: none;
		font-size: 0.9rem;
		margin-bottom: 1rem;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		align-items: flex-start;
		gap: 1rem;
		margin-bottom: 1.5rem;
	}
	h1 {
		font-size: 2rem;
	}
	.desc {
		font-family: var(--font-serif);
		font-size: 1.05rem;
		margin: 0.5rem 0 0;
		max-width: 40rem;
	}
	.stats {
		margin: 0.4rem 0 0;
		font-size: 0.9rem;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.row .btn.primary {
		max-width: 22rem;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.danger {
		color: #fff;
		background: #b3261e;
		border-color: #b3261e;
	}
	.edit {
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
		width: 100%;
		max-width: 36rem;
	}
	.edit input,
	.edit textarea {
		padding: 0.6rem 0.8rem;
		border-radius: 10px;
		border: 1px solid var(--border);
		background: var(--surface);
		font: inherit;
		resize: vertical;
	}
	.name-input {
		font-family: var(--font-serif) !important;
		font-size: 1.4rem !important;
	}
	.items {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.items li {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.6rem 0.5rem;
		border-top: 1px solid var(--border);
		background: var(--bg);
	}
	.items li.over {
		box-shadow: inset 0 2px 0 var(--accent);
	}
	.items li.dragging {
		opacity: 0.5;
	}
	.handle {
		cursor: grab;
		color: var(--muted);
		letter-spacing: -2px;
		user-select: none;
	}
	.num {
		width: 1.6rem;
		text-align: right;
		font-variant-numeric: tabular-nums;
		font-size: 0.85rem;
	}
	.thumb {
		width: 48px;
		flex: none;
	}
	.info {
		flex: 1;
		min-width: 0;
	}
	.title {
		font-weight: 600;
		text-decoration: none;
	}
	.title:hover {
		text-decoration: underline;
	}
	.author {
		font-size: 0.85rem;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.status {
		font-size: 0.78rem;
		color: var(--accent);
		font-weight: 600;
		margin-top: 0.15rem;
	}
	.status.done {
		color: var(--muted);
	}
	.actions {
		display: flex;
	}
	.actions .icon-btn {
		width: 34px;
		height: 34px;
	}
	.actions .icon-btn:disabled {
		opacity: 0.3;
		cursor: default;
	}
	.empty {
		text-align: center;
		padding: 3rem 1rem;
	}
	.empty p {
		margin: 0.25rem 0;
	}
	@media (max-width: 560px) {
		.handle,
		.num {
			display: none;
		}
	}
</style>
