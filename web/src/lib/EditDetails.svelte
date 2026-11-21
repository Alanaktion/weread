<script lang="ts">
	import { tick } from 'svelte';
	import { api, type BookDetails, type Metadata, type MetadataChanges } from './api.ts';

	// Edit one book's details. Edits are stored in WeRead, never in the file.
	// Each field shows what the file says; a field that matches the file is
	// not an edit, and "Use file" puts a field back.
	let { bookId, onsaved, oncancel }: { bookId: number; onsaved: () => void; oncancel: () => void } = $props();

	type Key = 'title' | 'subtitle' | 'authors' | 'series' | 'seriesIndex' | 'language' | 'publisher' | 'published' | 'isbn' | 'description';
	const fields: { key: Key; label: string; wide?: boolean; long?: boolean; hint?: string }[] = [
		{ key: 'title', label: 'Title', wide: true },
		{ key: 'subtitle', label: 'Subtitle', wide: true },
		{ key: 'authors', label: 'Authors', wide: true, hint: 'Separate several with &' },
		{ key: 'series', label: 'Series' },
		{ key: 'seriesIndex', label: 'Number in series' },
		{ key: 'language', label: 'Language', hint: 'e.g. en, de' },
		{ key: 'published', label: 'Published' },
		{ key: 'publisher', label: 'Publisher' },
		{ key: 'isbn', label: 'ISBN' },
		{ key: 'description', label: 'Description', wide: true, long: true }
	];

	let details = $state<BookDetails | null>(null);
	let values = $state<Record<Key, string>>({} as Record<Key, string>);
	let error = $state('');
	let saving = $state(false);
	let form = $state<HTMLFormElement>();

	const show = (m: Metadata, k: Key): string => {
		const v = m[k];
		if (v === undefined || v === null) return '';
		if (Array.isArray(v)) return v.join(' & ');
		return String(v);
	};
	const splitAuthors = (v: string) =>
		v
			.split(/\s*(?:&|;|\n)\s*/)
			.map((a) => a.trim())
			.filter(Boolean);

	$effect(() => {
		api.details(bookId)
			.then((d) => {
				details = d;
				for (const f of fields) values[f.key] = show(d.effective, f.key);
				tick().then(() => form?.querySelector<HTMLElement>('input')?.focus());
			})
			.catch((e) => (error = e.message));
	});

	const edited = (k: Key) => details !== null && details.override[k] !== undefined && details.override[k] !== null;
	const differs = (k: Key) => details !== null && values[k].trim() !== show(details.file, k);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!details) return;
		const changes: MetadataChanges = {};
		for (const { key } of fields) {
			const v = values[key].trim();
			if (!differs(key)) {
				if (edited(key)) changes[key] = null; // back to the file's value
				continue;
			}
			if (key === 'authors') changes.authors = splitAuthors(v);
			else if (key === 'seriesIndex') {
				if (v === '') changes.seriesIndex = null;
				else if (Number.isFinite(Number(v))) changes.seriesIndex = Number(v);
				else return (error = 'Number in series must be a number');
			} else (changes as Record<string, string>)[key] = v;
		}
		saving = true;
		error = '';
		try {
			await api.saveDetails(bookId, changes);
			onsaved();
		} catch (err) {
			error = (err as Error).message;
		} finally {
			saving = false;
		}
	}
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<form class="edit" onsubmit={save} bind:this={form} onkeydown={(e) => e.key === 'Escape' && oncancel()}>
	<div class="head">
		<h2>Edit details</h2>
		<p class="muted">Changes are saved in WeRead. The book file is never modified, and “Use file” undoes an edit.</p>
	</div>
	{#if !details}
		<p class="muted">{error || 'Loading…'}</p>
	{:else}
		<div class="grid">
			{#each fields as f (f.key)}
				<label class:wide={f.wide}>
					<span class="label">
						{f.label}
						{#if differs(f.key)}
							<span class="tag">edited</span>
							<button type="button" class="reset" onclick={() => (values[f.key] = show(details!.file, f.key))}
								title="File says: {show(details!.file, f.key) || '(nothing)'}">Use file</button>
						{/if}
					</span>
					{#if f.long}
						<textarea rows="5" bind:value={values[f.key]} placeholder={show(details.file, f.key)}></textarea>
					{:else}
						<input bind:value={values[f.key]} placeholder={show(details.file, f.key)} />
					{/if}
					{#if f.hint && !f.long}<span class="hint muted">{f.hint}</span>{/if}
				</label>
			{/each}
		</div>
		<p class="path muted" title={details.path}>
			File: {details.path}
			{#if details.path.includes('/')}
				· <a href="/organize?folder={encodeURIComponent(details.path.slice(0, details.path.lastIndexOf('/')))}">Rules for this folder</a>
			{/if}
		</p>
		{#if error}<p class="error">{error}</p>{/if}
		<div class="row">
			<button class="btn primary" disabled={saving}>{saving ? 'Saving…' : 'Save'}</button>
			<button type="button" class="btn" onclick={oncancel}>Cancel</button>
		</div>
	{/if}
</form>

<style>
	.edit {
		padding: 1rem 1.1rem;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
		margin: 1rem 0;
	}
	.head h2 {
		margin: 0;
		font-size: 1.15rem;
	}
	.head p {
		margin: 0.25rem 0 1rem;
		font-size: 0.85rem;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.75rem 1rem;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		min-width: 0;
	}
	label.wide {
		grid-column: 1 / -1;
	}
	.label {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		font-size: 0.82rem;
		font-weight: 600;
	}
	.tag {
		font-size: 0.68rem;
		font-weight: 600;
		padding: 0 0.4rem;
		border-radius: 999px;
		color: var(--accent);
		border: 1px solid var(--accent);
	}
	.reset {
		border: 0;
		background: none;
		padding: 0;
		font: inherit;
		font-size: 0.75rem;
		font-weight: 400;
		color: var(--muted);
		text-decoration: underline;
		cursor: pointer;
	}
	input,
	textarea {
		font: inherit;
		font-size: 0.92rem;
		padding: 0.45rem 0.65rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
		min-width: 0;
	}
	textarea {
		resize: vertical;
	}
	.hint {
		font-size: 0.75rem;
	}
	.path {
		font-size: 0.78rem;
		margin: 0.75rem 0 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.error {
		color: #b42318;
		font-size: 0.85rem;
	}
	.row {
		display: flex;
		gap: 0.5rem;
		margin-top: 0.9rem;
	}
	@media (max-width: 600px) {
		.grid {
			grid-template-columns: 1fr;
		}
	}
</style>
