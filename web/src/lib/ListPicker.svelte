<script lang="ts">
	import { tick } from 'svelte';
	import { api, type Book, type ReadingList } from './api.ts';

	// "Add to list" popover for a book: toggle membership, or create a new
	// list with the book already in it.
	let { book = $bindable() }: { book: Book } = $props();

	let open = $state(false);
	let lists = $state<ReadingList[] | null>(null);
	let newName = $state('');
	let busy = $state(false);
	let root = $state<HTMLElement>();

	const inList = $derived(new Set((book.lists ?? []).map((l) => l.id)));

	async function toggleOpen() {
		open = !open;
		if (open && !lists) lists = (await api.lists()).filter((l) => !l.query);
	}
	/** Open from the keyboard, with focus in the menu. */
	export async function openMenu() {
		if (!open) await toggleOpen();
		await tick();
		root?.querySelector<HTMLElement>('.menu input')?.focus();
	}
	function onEscape(e: KeyboardEvent) {
		if (e.key !== 'Escape' || !open) return;
		const inside = root?.contains(e.target as Node) || root?.contains(document.activeElement);
		open = false;
		if (inside) root?.querySelector<HTMLElement>('button')?.focus();
	}

	async function toggle(l: ReadingList) {
		busy = true;
		try {
			if (inList.has(l.id)) {
				await api.removeFromList(l.id, book.id);
				l.count--;
				book.lists = (book.lists ?? []).filter((x) => x.id !== l.id);
			} else {
				await api.addToList(l.id, book.id);
				l.count++;
				book.lists = [...(book.lists ?? []), { id: l.id, name: l.name }];
			}
		} finally {
			busy = false;
		}
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		const name = newName.trim();
		if (!name) return;
		busy = true;
		try {
			const l = await api.createList(name);
			await api.addToList(l.id, book.id);
			l.count = 1;
			lists = [l, ...(lists ?? [])];
			book.lists = [...(book.lists ?? []), { id: l.id, name: l.name }];
			newName = '';
		} finally {
			busy = false;
		}
	}

	function onWindowClick(e: MouseEvent) {
		if (open && root && !root.contains(e.target as Node)) open = false;
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onEscape} />

<div class="picker" bind:this={root}>
	<button class="btn" aria-expanded={open} onclick={toggleOpen}>
		<svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path fill="currentColor" d="M3 6h12v2H3zm0 5h12v2H3zm0 5h8v2H3zm14-3V9h2v4h4v2h-4v4h-2v-4h-4v-2z"/></svg>
		{inList.size ? `In ${inList.size} list${inList.size > 1 ? 's' : ''}` : 'Add to list'}
	</button>
	{#if open}
		<div class="menu" role="dialog" aria-label="Reading lists">
			{#if lists === null}
				<p class="muted pad">Loading…</p>
			{:else}
				{#if lists.length}
					<ul>
						{#each lists as l (l.id)}
							<li>
								<label>
									<input type="checkbox" checked={inList.has(l.id)} disabled={busy} onchange={() => toggle(l)} />
									<span>{l.name}</span>
									<span class="muted n">{l.count}</span>
								</label>
							</li>
						{/each}
					</ul>
				{:else}
					<p class="muted pad">No lists yet.</p>
				{/if}
				<form onsubmit={create}>
					<input type="text" placeholder="New list…" bind:value={newName} maxlength="200" aria-label="New list name" />
					<button class="btn" disabled={busy || !newName.trim()}>Create</button>
				</form>
			{/if}
		</div>
	{/if}
</div>

<style>
	.picker {
		position: relative;
	}
	.menu {
		position: absolute;
		z-index: 20;
		top: calc(100% + 6px);
		left: 0;
		width: min(300px, 80vw);
		padding: 0.4rem;
		border-radius: 12px;
		background: var(--surface);
		border: 1px solid var(--border);
		box-shadow: var(--shadow);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		max-height: 260px;
		overflow: auto;
	}
	label {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.45rem 0.5rem;
		border-radius: 8px;
		cursor: pointer;
	}
	label:hover {
		background: var(--surface-2);
	}
	label span:not(.n) {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	input[type='checkbox'] {
		width: 17px;
		height: 17px;
		accent-color: var(--accent);
	}
	.n {
		font-size: 0.8rem;
	}
	.pad {
		padding: 0.5rem;
		margin: 0;
	}
	form {
		display: flex;
		gap: 0.4rem;
		padding: 0.4rem;
		border-top: 1px solid var(--border);
		margin-top: 0.3rem;
	}
	form input {
		flex: 1;
		min-width: 0;
		padding: 0.45rem 0.7rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
	}
	form .btn {
		padding: 0.4rem 0.8rem;
	}
</style>
