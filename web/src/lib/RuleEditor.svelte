<script lang="ts">
	import { api, type Metadata, type RuleInput, type RulePreview } from './api.ts';

	// Create or edit a folder rule, with a live preview of what it does to
	// the books in its folder before anything is saved.
	let {
		rule = $bindable(),
		onsaved,
		oncancel
	}: { rule: RuleInput; onsaved: (message: string) => void; oncancel: () => void } = $props();

	// The parent passes rule.set as an object so the fixed-value inputs can bind to it.
	let preview = $state<RulePreview | null>(null);
	let error = $state('');
	let saving = $state(false);
	let tagText = $state((rule.tags ?? []).join(', '));
	let patternEl = $state<HTMLInputElement>();

	const placeholders = [
		['{author}', 'author'],
		['{title}', 'title'],
		['{series}', 'series'],
		['{index}', 'number in series'],
		['{year}', 'year'],
		['{tag}', 'a tag'],
		['{*}', 'skip text'],
		['**', 'any folders']
	];

	function insert(token: string) {
		const el = patternEl;
		const cur = rule.pattern;
		const at = el?.selectionStart ?? cur.length;
		rule.pattern = cur.slice(0, at) + token + cur.slice(el?.selectionEnd ?? at);
		requestAnimationFrame(() => {
			el?.focus();
			el?.setSelectionRange(at + token.length, at + token.length);
		});
	}

	const body = $derived({
		...rule,
		tags: tagText
			.split(',')
			.map((t) => t.trim())
			.filter(Boolean)
	});

	let ctrl: AbortController | undefined;
	let timer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const b = JSON.parse(JSON.stringify(body)) as RuleInput;
		clearTimeout(timer);
		timer = setTimeout(async () => {
			ctrl?.abort();
			ctrl = new AbortController();
			try {
				preview = await api.previewRule(b, ctrl.signal);
				error = '';
			} catch (e) {
				if ((e as Error).name === 'AbortError') return;
				preview = null;
				error = (e as Error).message;
			}
		}, 250);
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		try {
			const { rebuilt } = await api.saveRule(body);
			onsaved(`Rule saved. Updating ${rebuilt.toLocaleString()} book${rebuilt === 1 ? '' : 's'}.`);
		} catch (err) {
			error = (err as Error).message;
		} finally {
			saving = false;
		}
	}

	const authors = (m: Metadata) => (m.authors ?? []).join(' & ');
	const seriesText = (m: Metadata) => (m.series ? `${m.series}${m.seriesIndex != null ? ` #${m.seriesIndex}` : ''}` : '');
	const changed = (a: string, b: string) => a !== b;
</script>

<form class="editor" onsubmit={save}>
	<div class="grid">
		<label class="wide">
			<span>Folder</span>
			<input bind:value={rule.folder} placeholder="(whole library)" />
		</label>
		<label class="wide">
			<span>Pattern <em class="muted">for paths inside the folder, without the file extension</em></span>
			<input bind:this={patternEl} bind:value={rule.pattern} placeholder={'e.g. {author}/** or **/{author} - {title}'} spellcheck="false" />
		</label>
		<div class="tokens wide" role="group" aria-label="Insert placeholder">
			{#each placeholders as [tok, what] (tok)}
				<button type="button" onclick={() => insert(tok)} title="Insert {tok}"><code>{tok}</code> {what}</button>
			{/each}
		</div>
		<label>
			<span>Set author</span>
			<input bind:value={rule.set!.author} placeholder="same for every book" />
		</label>
		<label>
			<span>Set series</span>
			<input bind:value={rule.set!.series} placeholder="same for every book" />
		</label>
		<label>
			<span>Set language</span>
			<input bind:value={rule.set!.language} placeholder="e.g. en" />
		</label>
		<label>
			<span>Add tags</span>
			<input bind:value={tagText} placeholder="comma separated" />
		</label>
		<label class="wide">
			<span>When the file already has a detail</span>
			<select bind:value={rule.mode}>
				<option value="fill">Keep the file's value (only fill in what's missing)</option>
				<option value="replace">Use the rule's value instead</option>
			</select>
		</label>
	</div>

	<div class="preview">
		{#if error}
			<p class="error">{error}</p>
		{:else if !preview}
			<p class="muted">Previewing…</p>
		{:else}
			<p>
				<strong>Fits {preview.matched.toLocaleString()} of {preview.inFolder.toLocaleString()} books</strong>
				<span class="muted">in {rule.folder || 'the library'}.{#if preview.samples.length}{' A sample:'}{/if}</span>
			</p>
			{#if preview.samples.length}
				<div class="table-wrap">
					<table>
						<thead><tr><th>File</th><th>Title</th><th>Authors</th><th>Series</th></tr></thead>
						<tbody>
							{#each preview.samples as s (s.path)}
								<tr>
									<td class="path" title={s.path}>{s.path}</td>
									{#each [[s.before.title ?? '', s.after.title ?? ''], [authors(s.before), authors(s.after)], [seriesText(s.before), seriesText(s.after)]] as [b, a]}
										<td class:changed={changed(b, a)}>
											{#if changed(b, a)}<s class="muted">{b || '—'}</s> {a || '—'}{:else}{a || '—'}{/if}
										</td>
									{/each}
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
			{#if preview.missed.length}
				<p class="muted small">Doesn't fit, for example: {preview.missed.join(' · ')}</p>
			{/if}
		{/if}
	</div>

	<div class="row">
		<button class="btn primary" disabled={saving || !!error || !preview}>
			{saving ? 'Saving…' : 'Save rule'}{#if preview && !saving}{` and update ${preview.matched.toLocaleString()} books`}{/if}
		</button>
		<button type="button" class="btn" onclick={oncancel}>Cancel</button>
		<label class="enabled"><input type="checkbox" bind:checked={rule.enabled} /> Enabled</label>
	</div>
</form>

<style>
	.editor {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.7rem 1rem;
	}
	.wide {
		grid-column: 1 / -1;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		min-width: 0;
	}
	label > span {
		font-size: 0.82rem;
		font-weight: 600;
	}
	label em {
		font-style: normal;
		font-weight: 400;
	}
	input,
	select {
		font: inherit;
		font-size: 0.92rem;
		padding: 0.45rem 0.65rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
		min-width: 0;
	}
	input[spellcheck='false'] {
		font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
	}
	.tokens {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem;
		margin-top: -0.3rem;
	}
	.tokens button {
		font: inherit;
		font-size: 0.75rem;
		padding: 0.15rem 0.5rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--muted);
		cursor: pointer;
	}
	.tokens button:hover {
		border-color: var(--accent);
		color: var(--text);
	}
	.preview {
		padding: 0.75rem 0.9rem;
		border-radius: 8px;
		background: var(--surface-2);
	}
	.preview p {
		margin: 0 0 0.5rem;
	}
	.table-wrap {
		overflow-x: auto;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.82rem;
	}
	th {
		text-align: left;
		font-weight: 600;
		padding: 0.3rem 0.5rem;
		border-bottom: 1px solid var(--border);
	}
	td {
		padding: 0.3rem 0.5rem;
		border-bottom: 1px solid var(--border);
		vertical-align: top;
	}
	td.path {
		max-width: 16rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--muted);
	}
	td.changed {
		color: var(--accent);
		font-weight: 600;
	}
	td.changed s {
		font-weight: 400;
	}
	.small {
		font-size: 0.8rem;
	}
	.error {
		color: #b42318;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}
	.enabled {
		flex-direction: row;
		align-items: center;
		gap: 0.35rem;
		margin-left: auto;
		font-size: 0.85rem;
	}
	@media (max-width: 640px) {
		.grid {
			grid-template-columns: 1fr;
		}
	}
</style>
