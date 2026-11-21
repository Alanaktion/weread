<script lang="ts">
	import type { Snippet } from 'svelte';
	import BookCard from './BookCard.svelte';
	import type { Book } from './api.ts';

	// A horizontal row of books with an optional "See all" link.
	let {
		title,
		books,
		href,
		label
	}: { title: string; books: Book[]; href?: string; label?: Snippet<[Book, number]> } = $props();
</script>

{#if books.length}
	<section class="shelf">
		<div class="head">
			<h2>{title}</h2>
			{#if href}<a class="all" href={href}>See all</a>{/if}
		</div>
		<div class="row">
			{#each books as book, i (book.id)}
				<div class="item">
					{#if label}<div class="label">{@render label(book, i)}</div>{/if}
					<BookCard {book} eager={i < 8} />
				</div>
			{/each}
		</div>
	</section>
{/if}

<style>
	.shelf + :global(.shelf) {
		margin-top: 2rem;
	}
	.head {
		display: flex;
		align-items: baseline;
		gap: 1rem;
		margin-bottom: 0.9rem;
	}
	h2 {
		font-size: 1.3rem;
	}
	.all {
		font-size: 0.9rem;
		color: var(--accent);
		text-decoration: none;
		font-weight: 600;
	}
	.row {
		display: grid;
		grid-auto-flow: column;
		grid-auto-columns: 132px;
		gap: 1.25rem;
		overflow-x: auto;
		padding-bottom: 0.5rem;
		scroll-snap-type: x proximity;
	}
	.item {
		scroll-snap-align: start;
		min-width: 0;
	}
	.label {
		font-size: 0.78rem;
		font-weight: 600;
		color: var(--muted);
		margin-bottom: 0.35rem;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	@media (max-width: 600px) {
		.row {
			grid-auto-columns: 104px;
			gap: 0.9rem;
		}
	}
</style>
