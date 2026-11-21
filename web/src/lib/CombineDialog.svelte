<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, formatBytes, type CombinePart, type CombinePlan } from './api.ts';

	// Combine plain-text books (or the text files directly in a folder) into
	// one book whose files are read in order as chapters. Nothing on disk
	// changes; "Split back" on the book's page undoes it.
	let {
		bookIds = [],
		folder = '',
		library = 0,
		onclose
	}: { bookIds?: number[]; folder?: string; library?: number; onclose: () => void } = $props();

	let plan = $state<CombinePlan | null>(null);
	let parts = $state<CombinePart[]>([]);
	let title = $state('');
	let authors = $state('');
	let error = $state('');
	let busy = $state(false);
	let dialog = $state<HTMLDialogElement>();

	$effect(() => {
		dialog?.showModal();
	});
	$effect(() => {
		api.planCombine(bookIds.length ? { bookIds } : { folder, library: library || undefined })
			.then((p) => {
				plan = p;
				parts = p.parts;
				title = p.title;
				authors = p.authors.join(' & ');
			})
			.catch((e) => (error = e.message));
	});

	const books = $derived(new Set(parts.map((p) => p.bookId)).size);
	const words = $derived(parts.reduce((n, p) => n + p.words, 0));
	const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

	function move(i: number, by: number) {
		const j = i + by;
		if (j < 0 || j >= parts.length) return;
		const next = [...parts];
		[next[i], next[j]] = [next[j], next[i]];
		parts = next;
	}
	// Parts of an already-combined book come and go together.
	const remove = (p: CombinePart) => (parts = parts.filter((x) => x.bookId !== p.bookId));
	const sortByName = () => (parts = [...parts].sort((a, b) => collator.compare(a.path, b.path)));
	const reverse = () => (parts = [...parts].reverse());

	async function combine(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const ids = [...new Set(parts.map((p) => p.bookId))];
			const { bookId } = await api.combine({
				bookIds: ids,
				fileIds: parts.map((p) => p.fileId),
				title: title.trim(),
				authors: authors.split(/\s*(?:&|;)\s*/).map((a) => a.trim()).filter(Boolean)
			});
			dialog?.close();
			goto(`/books/${bookId}`);
		} catch (err) {
			error = (err as Error).message;
		} finally {
			busy = false;
		}
	}
</script>

<dialog bind:this={dialog} class="combine" onclose={onclose} aria-labelledby="combine-title">
	<form onsubmit={combine}>
		<header>
			<h2 id="combine-title">Combine into one book</h2>
			<button type="button" class="x" onclick={() => dialog?.close()} aria-label="Close">✕</button>
		</header>
		{#if !plan}
			<p class="muted">{error || 'Loading…'}</p>
		{:else if plan.parts.length < 2}
			<p>
				{folder && !bookIds.length ? 'This folder needs' : 'Pick'} at least two plain-text books to combine.
				{#if plan.skipped.length}<span class="muted">Other formats can't be combined: {plan.skipped.slice(0, 5).join(', ')}{plan.skipped.length > 5 ? '…' : ''}</span>{/if}
			</p>
		{:else}
			<p class="muted intro">The files are read in this order, each starting a new chapter. Your files aren't changed, and you can split the book back later.</p>
			<div class="fields">
				<label class="wide">Title <input bind:value={title} required /></label>
				<label class="wide">Authors <input bind:value={authors} placeholder="e.g. Jane Doe & John Roe" /></label>
			</div>
			<div class="order-head">
				<strong>{parts.length.toLocaleString()} parts</strong>
				<span class="muted">· {words.toLocaleString()} words</span>
				<span class="spacer"></span>
				<button type="button" class="link" onclick={sortByName}>Sort by file name</button>
				<button type="button" class="link" onclick={reverse}>Reverse</button>
			</div>
			<ol class="parts">
				{#each parts as p, i (p.fileId)}
					<li>
						<span class="num muted">{i + 1}</span>
						<span class="what">
							<span class="title">{p.title}</span>
							<span class="path muted" title={p.path}>{p.path}</span>
						</span>
						<span class="size muted">{formatBytes(p.size)}</span>
						<span class="tools">
							<button type="button" onclick={() => move(i, -1)} disabled={i === 0} aria-label="Move {p.title} up">↑</button>
							<button type="button" onclick={() => move(i, 1)} disabled={i === parts.length - 1} aria-label="Move {p.title} down">↓</button>
							<button type="button" onclick={() => remove(p)} aria-label="Leave out {p.title}" title="Leave out">✕</button>
						</span>
					</li>
				{/each}
			</ol>
			{#if plan.skipped.length}
				<p class="muted small">Left out (not plain text): {plan.skipped.slice(0, 5).join(', ')}{plan.skipped.length > 5 ? ` and ${plan.skipped.length - 5} more` : ''}</p>
			{/if}
			{#if plan.combined}
				<p class="muted small">Includes {plan.combined === 1 ? 'a book that was already combined' : `${plan.combined} books that were already combined`}; its parts are merged in.</p>
			{/if}
			{#if error}<p class="error">{error}</p>{/if}
			<div class="row">
				<button class="btn primary" disabled={busy || parts.length < 2 || !title.trim()}>
					{busy ? 'Combining…' : `Combine ${books.toLocaleString()} books into one`}
				</button>
				<button type="button" class="btn" onclick={() => dialog?.close()}>Cancel</button>
			</div>
		{/if}
	</form>
</dialog>

<style>
	dialog {
		width: min(44rem, calc(100vw - 2rem));
		max-height: calc(100vh - 2rem);
		padding: 0;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
		color: var(--text);
		box-shadow: 0 20px 50px rgb(0 0 0 / 0.35);
	}
	dialog::backdrop {
		background: rgb(0 0 0 / 0.45);
	}
	form {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding: 1rem 1.1rem 1.1rem;
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	h2 {
		margin: 0;
		font-size: 1.15rem;
	}
	.x {
		border: 0;
		background: none;
		color: var(--muted);
		font-size: 1rem;
		cursor: pointer;
	}
	.intro {
		margin: -0.25rem 0 0;
		font-size: 0.85rem;
	}
	.fields {
		display: grid;
		gap: 0.6rem;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		font-size: 0.82rem;
		font-weight: 600;
	}
	input {
		font: inherit;
		font-size: 0.92rem;
		font-weight: 400;
		padding: 0.45rem 0.65rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
	}
	.order-head {
		display: flex;
		align-items: baseline;
		flex-wrap: wrap;
		gap: 0.4rem;
		font-size: 0.88rem;
	}
	.spacer {
		flex: 1;
	}
	.link {
		border: 0;
		background: none;
		padding: 0;
		font: inherit;
		font-size: 0.8rem;
		color: var(--accent);
		cursor: pointer;
	}
	.parts {
		list-style: none;
		margin: 0;
		padding: 0;
		max-height: 45vh;
		overflow-y: auto;
		border: 1px solid var(--border);
		border-radius: 8px;
	}
	.parts li {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.35rem 0.6rem;
		border-bottom: 1px solid var(--border);
		font-size: 0.85rem;
	}
	.parts li:last-child {
		border-bottom: 0;
	}
	.num {
		width: 2.2em;
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.what {
		display: flex;
		flex-direction: column;
		min-width: 0;
		flex: 1;
	}
	.title,
	.path {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.path {
		font-size: 0.75rem;
	}
	.size {
		font-size: 0.75rem;
		white-space: nowrap;
	}
	.tools {
		display: flex;
		gap: 0.15rem;
	}
	.tools button {
		width: 1.8rem;
		height: 1.8rem;
		border: 1px solid var(--border);
		border-radius: 6px;
		background: var(--bg);
		color: var(--text);
		cursor: pointer;
	}
	.tools button:disabled {
		opacity: 0.35;
		cursor: default;
	}
	.small {
		font-size: 0.8rem;
		margin: 0;
	}
	.error {
		color: #b42318;
		font-size: 0.85rem;
		margin: 0;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	@media (max-width: 520px) {
		.size {
			display: none;
		}
	}
</style>
