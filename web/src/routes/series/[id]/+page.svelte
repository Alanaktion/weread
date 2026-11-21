<script lang="ts">
	import { page } from '$app/state';
	import { api, allBooks, type Book, type Facet, type Ref } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import BookGrid from '#lib/BookGrid.svelte';
	import { nextUnfinished, seriesGaps, seriesNumber } from '#lib/series.ts';

	let series = $state<Facet | null>(null);
	let books = $state<Book[]>([]);
	let error = $state('');

	$effect(() => {
		const id = page.params.id!;
		series = null;
		books = [];
		Promise.all([api.facet('series', id), allBooks({ series: id, sort: 'series' })])
			.then(([s, b]) => {
				series = s;
				books = b;
			})
			.catch((e) => (error = e.message));
	});

	const authors = $derived.by(() => {
		const m = new Map<number, Ref>();
		for (const b of books) for (const a of b.authors) m.set(a.id, a);
		return [...m.values()].slice(0, 4);
	});
	const finished = $derived(books.filter((b) => b.progress?.status === 'finished').length);
	const gaps = $derived(seriesGaps(books));
	const next = $derived(nextUnfinished(books));
</script>

<svelte:head><title>{series ? `${series.name} · WeRead` : 'Series · WeRead'}</title></svelte:head>

<AppHeader />

<main>
	<a class="back muted" href="/browse/series">← Series</a>
	{#if error}
		<p>Couldn't load this series: {error}</p>
	{:else if series}
		<header class="head">
			<div>
				<h1>{series.name}</h1>
				<p class="by">
					{#each authors as a, i}{#if i > 0}{', '}{/if}<a href="/authors/{a.id}">{a.name}</a>{/each}
				</p>
				<p class="muted">
					{books.length} book{books.length === 1 ? '' : 's'}{#if finished}{` · ${finished} of ${books.length} finished`}{/if}
				</p>
				{#if books.length}
					<div class="progress" aria-label="{finished} of {books.length} finished">
						<div style:width="{(finished / books.length) * 100}%"></div>
					</div>
				{/if}
			</div>
			{#if next}
				<a class="btn primary" href={next.progress?.status === 'reading' ? `/read/${next.id}` : `/books/${next.id}`}>
					{next.progress?.status === 'reading' ? 'Continue' : finished ? 'Next' : 'Start'}: {seriesNumber(next)} {next.title}
				</a>
			{/if}
		</header>

		{#if gaps.length}
			<p class="gaps muted">
				Not in your library: {gaps.map((g) => `#${g}`).join(', ')}
			</p>
		{/if}

		<BookGrid {books}>
			{#snippet label(b)}{seriesNumber(b) || ' '}{/snippet}
		</BookGrid>
	{:else}
		<p class="muted">Loading…</p>
	{/if}
</main>

<style>
	main {
		max-width: 1200px;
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
		align-items: flex-end;
		gap: 1rem;
		margin-bottom: 1.5rem;
	}
	h1 {
		font-size: 2rem;
	}
	.by {
		margin: 0.3rem 0 0;
		font-size: 1.05rem;
	}
	.by a {
		text-decoration: none;
	}
	.by a:hover {
		text-decoration: underline;
	}
	.head p.muted {
		margin: 0.3rem 0 0;
		font-size: 0.9rem;
	}
	.progress {
		margin-top: 0.6rem;
		width: 220px;
		height: 6px;
		border-radius: 3px;
		background: var(--surface-2);
		overflow: hidden;
	}
	.progress div {
		height: 100%;
		background: var(--accent);
	}
	.btn.primary {
		max-width: 26rem;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.gaps {
		font-size: 0.9rem;
		margin: -0.5rem 0 1.5rem;
	}
</style>
