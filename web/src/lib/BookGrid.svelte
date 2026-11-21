<script lang="ts">
	import type { Snippet } from 'svelte';
	import BookCard from './BookCard.svelte';
	import type { Book } from './api.ts';

	// A plain (non-virtualized) responsive grid for bounded sets of books.
	let { books, label }: { books: Book[]; label?: Snippet<[Book, number]> } = $props();
</script>

<div class="grid">
	{#each books as book, i (book.id)}
		<div class="item">
			{#if label}<div class="label">{@render label(book, i)}</div>{/if}
			<BookCard {book} eager={i < 12} />
		</div>
	{/each}
</div>

<style>
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(132px, 1fr));
		gap: 1.75rem 1.25rem;
	}
	.item {
		min-width: 0;
	}
	.label {
		font-size: 0.78rem;
		font-weight: 600;
		color: var(--muted);
		margin-bottom: 0.35rem;
	}
	@media (max-width: 560px) {
		.grid {
			grid-template-columns: repeat(auto-fill, minmax(100px, 1fr));
			gap: 1.25rem 0.9rem;
		}
	}
</style>
