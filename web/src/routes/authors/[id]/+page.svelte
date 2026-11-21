<script lang="ts">
	import { page } from '$app/state';
	import { api, allBooks, bookCoverUrl, type Book, type Facet } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import BookGrid from '#lib/BookGrid.svelte';
	import { seriesNumber } from '#lib/series.ts';

	let author = $state<Facet | null>(null);
	let books = $state<Book[]>([]);
	let error = $state('');

	$effect(() => {
		const id = page.params.id!;
		author = null;
		books = [];
		Promise.all([api.facet('authors', id), allBooks({ author: id, sort: 'series' })])
			.then(([a, b]) => {
				author = a;
				books = b;
			})
			.catch((e) => (error = e.message));
	});

	// Series first (in reading order), then standalone books.
	const groups = $derived.by(() => {
		const series = new Map<number, { id: number; name: string; books: Book[] }>();
		const standalone: Book[] = [];
		for (const b of books) {
			if (b.series) {
				const g = series.get(b.series.id) ?? { id: b.series.id, name: b.series.name, books: [] };
				g.books.push(b);
				series.set(b.series.id, g);
			} else standalone.push(b);
		}
		return { series: [...series.values()], standalone };
	});
	const finished = $derived(books.filter((b) => b.progress?.status === 'finished').length);
</script>

<svelte:head><title>{author ? `${author.name} · WeRead` : 'Author · WeRead'}</title></svelte:head>

<AppHeader />

<main>
	<a class="back muted" href="/browse/authors">← Authors</a>
	{#if error}
		<p>Couldn't load this author: {error}</p>
	{:else if author}
		<header class="head">
			<span class="avatar">
				{#if author.coverBookId}<img src={bookCoverUrl(author.coverBookId, 400)} alt="" />{/if}
			</span>
			<div>
				<h1>{author.name}</h1>
				<p class="muted">
					{author.count} book{author.count === 1 ? '' : 's'}{#if groups.series.length}{` · ${groups.series.length} series`}{/if}{#if finished}{` · ${finished} finished`}{/if}
				</p>
			</div>
		</header>

		{#each groups.series as g (g.id)}
			<section>
				<h2><a href="/series/{g.id}">{g.name}</a> <span class="muted n">{g.books.length}</span></h2>
				<BookGrid books={g.books}>
					{#snippet label(b)}{seriesNumber(b) || ' '}{/snippet}
				</BookGrid>
			</section>
		{/each}
		{#if groups.standalone.length}
			<section>
				{#if groups.series.length}<h2>Other books <span class="muted n">{groups.standalone.length}</span></h2>{/if}
				<BookGrid books={groups.standalone} />
			</section>
		{/if}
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
		align-items: center;
		gap: 1.25rem;
		margin-bottom: 2rem;
	}
	.avatar {
		width: 84px;
		height: 84px;
		border-radius: 50%;
		overflow: hidden;
		background: var(--surface-2);
		flex: none;
		box-shadow: var(--shadow);
	}
	.avatar img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	h1 {
		font-size: 2rem;
	}
	.head p {
		margin: 0.3rem 0 0;
	}
	section + section {
		margin-top: 2.5rem;
	}
	h2 {
		font-size: 1.3rem;
		margin-bottom: 1rem;
	}
	h2 a {
		text-decoration: none;
	}
	h2 a:hover {
		text-decoration: underline;
	}
	.n {
		font-family: var(--font-ui);
		font-size: 0.9rem;
		font-weight: 400;
	}
</style>
