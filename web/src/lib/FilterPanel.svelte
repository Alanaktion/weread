<script lang="ts">
	import { api, type FacetCount, type ViewFacets } from './api.ts';

	// Library filters: a row of the active filters (each removable) with a
	// "Filters" button that opens every option with counts for the current
	// view. All state lives in the URL; changes go through onchange.
	let {
		facets,
		total,
		tags,
		format,
		lang,
		words,
		size,
		missing,
		folder = '',
		open = $bindable(false),
		onchange
	}: {
		facets: ViewFacets | null;
		total: number;
		tags: string[];
		format: string;
		lang: string;
		words: string;
		size: string;
		missing: string[];
		folder?: string;
		open?: boolean;
		onchange: (changes: Record<string, string | null>) => void;
	} = $props();

	let tagQuery = $state('');
	let tagMatches = $state<{ id: number; name: string; count: number }[]>([]);

	const active = $derived(tags.length + missing.length + (folder ? 1 : 0) + (format ? 1 : 0) + (lang ? 1 : 0) + (words ? 1 : 0) + (size ? 1 : 0));
	const count = (n: number) => (facets?.capped ? '' : n.toLocaleString());

	const langName = (code: string) => {
		try {
			return new Intl.DisplayNames(undefined, { type: 'language' }).of(code) ?? code;
		} catch {
			return code;
		}
	};
	const tagName = (id: string) =>
		facets?.selectedTags.find((t) => t.value === id)?.label ?? facets?.tags.find((t) => t.value === id)?.label ?? 'Tag';
	const rangeLabel = (list: FacetCount[] | undefined, v: string, unit: string) =>
		list?.find((b) => b.value === v)?.label ??
		(v.startsWith('<') ? `Under ${v.slice(1)} ${unit}` : v.startsWith('>') ? `Over ${v.slice(1)} ${unit}` : `${v} ${unit}`);
	const empty = (b: FacetCount, on: boolean) => !on && b.count === 0 && !facets?.capped;

	function setTags(next: string[]) {
		// A tag-page title no longer fits once the tag set changes.
		onchange({ tag: next.length ? next.join(',') : null, label: null });
	}
	function toggleTag(id: string) {
		setTags(tags.includes(id) ? tags.filter((t) => t !== id) : [...tags, id]);
	}
	const missingLabel = (v: string) => facets?.missing.find((m) => m.value === v)?.label ?? `No ${v}`;
	const toggleMissing = (v: string) => {
		const next = missing.includes(v) ? missing.filter((m) => m !== v) : [...missing, v];
		onchange({ missing: next.length ? next.join(',') : null });
	};
	const toggle = (key: string, cur: string, v: string) => onchange({ [key]: cur === v ? null : v });

	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	function searchTags() {
		clearTimeout(searchTimer);
		const q = tagQuery.trim();
		if (!q) return (tagMatches = []);
		searchTimer = setTimeout(async () => {
			const { items } = await api.facets('tags', { q, limit: 8, sort: 'count' });
			tagMatches = items.filter((t) => !tags.includes(String(t.id)));
		}, 150);
	}
	function pickTag(id: number) {
		tagQuery = '';
		tagMatches = [];
		setTags([...tags, String(id)]);
	}
</script>

<div class="row" role="group" aria-label="Filters">
	<button class="toggle" aria-expanded={open} onclick={() => (open = !open)}>
		<svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path fill="currentColor" d="M3 5h18l-7 8.5V20l-4-2v-4.5z" /></svg>
		Filters{#if active}<span class="badge">{active}</span>{/if}
	</button>
	{#each tags as id (id)}
		<button class="chip on" onclick={() => toggleTag(id)} aria-label="Remove tag filter {tagName(id)}">{tagName(id)} ✕</button>
	{/each}
	{#if folder}<button class="chip on" onclick={() => onchange({ folder: null })} title={folder}>In {folder.split('/').pop()} ✕</button>{/if}
	{#each missing as v (v)}
		<button class="chip on" onclick={() => toggleMissing(v)}>{missingLabel(v)} ✕</button>
	{/each}
	{#if words}<button class="chip on" onclick={() => onchange({ words: null })}>{rangeLabel(facets?.length, words, 'words')} ✕</button>{/if}
	{#if size}<button class="chip on" onclick={() => onchange({ size: null })}>{rangeLabel(facets?.size, size, '')} ✕</button>{/if}
	{#if format}<button class="chip on" onclick={() => onchange({ format: null })}>{format.toUpperCase()} ✕</button>{/if}
	{#if lang}<button class="chip on" onclick={() => onchange({ lang: null })}>{langName(lang)} ✕</button>{/if}
	{#if active > 1}
		<button class="clear" onclick={() => onchange({ tag: null, label: null, words: null, size: null, format: null, lang: null, missing: null, folder: null })}>Clear all</button>
	{/if}
</div>

{#if open}
	<div class="panel">
		{#if !facets}
			<p class="muted">Loading…</p>
		{:else}
			<section>
				<h3>Tags <span class="muted hint">books must have every tag you pick</span></h3>
				<div class="opts">
					{#each facets.tags as t (t.value)}
						{#if tags.includes(t.value) || t.count < total || facets.capped}
							<button class="chip" class:on={tags.includes(t.value)} aria-pressed={tags.includes(t.value)} onclick={() => toggleTag(t.value)}>
								{t.label}<span class="n">{count(t.count)}</span>
							</button>
						{/if}
					{/each}
					<div class="tag-search">
						<input type="search" placeholder="Find a tag…" aria-label="Find a tag" bind:value={tagQuery} oninput={searchTags} />
						{#if tagMatches.length}
							<ul class="matches">
								{#each tagMatches as t (t.id)}
									<li><button onclick={() => pickTag(t.id)}>{t.name}<span class="n">{t.count.toLocaleString()}</span></button></li>
								{/each}
							</ul>
						{/if}
					</div>
				</div>
			</section>
			<section>
				<h3>Length <span class="muted hint">estimated words</span></h3>
				<div class="opts">
					{#each facets.length as b (b.value)}
						<button class="chip" class:on={words === b.value} aria-pressed={words === b.value} disabled={empty(b, words === b.value)} onclick={() => toggle('words', words, b.value)}>
							{b.label}<span class="sub">{b.value.replace('<', 'under ').replace('>', 'over ')}</span><span class="n">{count(b.count)}</span>
						</button>
					{/each}
				</div>
			</section>
			<section>
				<h3>File size</h3>
				<div class="opts">
					{#each facets.size as b (b.value)}
						<button class="chip" class:on={size === b.value} aria-pressed={size === b.value} disabled={empty(b, size === b.value)} onclick={() => toggle('size', size, b.value)}>
							{b.label}<span class="n">{count(b.count)}</span>
						</button>
					{/each}
				</div>
			</section>
			{#if facets.formats.length > 1 || format}
				<section>
					<h3>Format</h3>
					<div class="opts">
						{#each facets.formats as f (f.value)}
							<button class="chip" class:on={format === f.value} aria-pressed={format === f.value} onclick={() => toggle('format', format, f.value)}>
								{f.value.toUpperCase()}<span class="n">{count(f.count)}</span>
							</button>
						{/each}
					</div>
				</section>
			{/if}
			{#if facets.languages.length > 1 || lang}
				<section>
					<h3>Language</h3>
					<div class="opts">
						{#each facets.languages as l (l.value)}
							<button class="chip" class:on={lang === l.value} aria-pressed={lang === l.value} onclick={() => toggle('lang', lang, l.value)}>
								{langName(l.value)}<span class="n">{count(l.count)}</span>
							</button>
						{/each}
					</div>
				</section>
			{/if}
			<section>
				<h3>Needs attention <span class="muted hint">books to tidy up with Edit details or folder rules</span></h3>
				<div class="opts">
					{#each facets.missing as m (m.value)}
						<button class="chip" class:on={missing.includes(m.value)} aria-pressed={missing.includes(m.value)}
							disabled={empty(m, missing.includes(m.value))} onclick={() => toggleMissing(m.value)}>
							{m.label}<span class="n">{count(m.count)}</span>
						</button>
					{/each}
				</div>
			</section>
			<p class="muted tip">
				{#if facets.capped}Counts are hidden for views this large. {/if}You can also type <code>words:&gt;100k</code>, <code>size:&lt;5mb</code>, <code>missing:author</code> or <code>tag:</code> in the search box.
			</p>
		{/if}
	</div>
{/if}

<style>
	.row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.4rem;
		margin: -0.5rem 0 1rem;
	}
	button {
		font: inherit;
		cursor: pointer;
	}
	.toggle {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		font-size: 0.85rem;
		padding: 0.3rem 0.8rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.toggle[aria-expanded='true'] {
		border-color: var(--accent);
	}
	.badge {
		min-width: 1.2rem;
		padding: 0 0.3rem;
		border-radius: 999px;
		background: var(--accent);
		color: var(--accent-text);
		font-size: 0.72rem;
		font-weight: 600;
		text-align: center;
	}
	.chip {
		font-size: 0.82rem;
		padding: 0.25rem 0.75rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.chip:hover:not(:disabled) {
		border-color: var(--accent);
	}
	.chip:disabled {
		opacity: 0.45;
		cursor: default;
	}
	.chip.on {
		background: var(--accent);
		border-color: var(--accent);
		color: var(--accent-text);
	}
	.chip .n,
	.matches .n {
		margin-left: 0.4rem;
		color: var(--muted);
		font-size: 0.75rem;
	}
	.chip .sub {
		margin-left: 0.35rem;
		font-size: 0.75rem;
		opacity: 0.75;
	}
	.chip.on .n,
	.chip.on .sub {
		color: inherit;
		opacity: 0.8;
	}
	.clear {
		border: 0;
		background: none;
		color: var(--muted);
		font-size: 0.82rem;
		text-decoration: underline;
	}
	.panel {
		margin: 0 0 1.25rem;
		padding: 0.9rem 1rem;
		border-radius: var(--radius);
		border: 1px solid var(--border);
		background: var(--surface);
		box-shadow: var(--shadow);
	}
	section + section {
		margin-top: 0.85rem;
	}
	h3 {
		font-family: var(--font-ui);
		font-size: 0.8rem;
		font-weight: 600;
		text-transform: uppercase;
		letter-spacing: 0.04em;
		margin: 0 0 0.4rem;
	}
	.hint {
		text-transform: none;
		letter-spacing: 0;
		font-weight: 400;
		margin-left: 0.3rem;
	}
	.opts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.4rem;
	}
	.tag-search {
		position: relative;
	}
	.tag-search input {
		font: inherit;
		font-size: 0.82rem;
		padding: 0.25rem 0.75rem;
		border-radius: 999px;
		border: 1px dashed var(--border);
		background: var(--surface);
		color: var(--text);
		width: 10rem;
	}
	.matches {
		position: absolute;
		z-index: 25;
		top: calc(100% + 4px);
		left: 0;
		min-width: 14rem;
		list-style: none;
		margin: 0;
		padding: 0.3rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--surface);
		box-shadow: var(--shadow);
	}
	.matches button {
		display: flex;
		justify-content: space-between;
		width: 100%;
		border: 0;
		background: none;
		padding: 0.35rem 0.5rem;
		border-radius: 6px;
		text-align: left;
		color: var(--text);
	}
	.matches button:hover {
		background: var(--surface-2);
	}
	.tip {
		margin: 0.9rem 0 0;
		font-size: 0.8rem;
	}
</style>
