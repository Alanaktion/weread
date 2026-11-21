<script lang="ts">
	import Cover from './Cover.svelte';
	import { authorNames, type Book } from './api';

	let {
		book,
		eager = false,
		selectable = false,
		selected = false,
		index,
		onselect
	}: {
		book: Book;
		eager?: boolean;
		/** In selection mode a click toggles selection instead of opening the book. */
		selectable?: boolean;
		selected?: boolean;
		/** Position in a grid, for keyboard navigation. */
		index?: number;
		onselect?: (e: MouseEvent) => void;
	} = $props();

	function click(e: MouseEvent) {
		if (!selectable) return;
		e.preventDefault();
		onselect?.(e);
	}
	const pct = $derived(book.progress && book.progress.status === 'reading' ? Math.round(book.progress.percent * 100) : null);
</script>

<a
	class="card"
	class:selectable
	class:selected
	href="/books/{book.id}"
	data-index={index}
	onclick={click}
	aria-pressed={selectable ? selected : undefined}
	role={selectable ? 'button' : undefined}
>
	<div class="cover-wrap">
		<Cover {book} {eager} />
		{#if selectable}
			<span class="check" aria-hidden="true">
				{#if selected}<svg viewBox="0 0 24 24" width="16" height="16"><path fill="currentColor" d="M9.5 16.2 5.3 12l-1.4 1.4 5.6 5.6L21 7.5l-1.4-1.4z"/></svg>{/if}
			</span>
		{/if}
		{#if book.favorite}
			<span class="heart" title="Favorite" aria-label="Favorite">
				<svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true"><path fill="currentColor" d="M12 20.5s-7.5-4.6-7.5-10.2A4.3 4.3 0 0 1 12 7.6a4.3 4.3 0 0 1 7.5 2.7c0 5.6-7.5 10.2-7.5 10.2Z"/></svg>
			</span>
		{/if}
		{#if book.progress?.status === 'finished'}
			<span class="badge">Finished</span>
		{/if}
		{#if pct !== null}
			<div class="bar" aria-label="{pct}% read"><div style:width="{Math.max(pct, 3)}%"></div></div>
		{/if}
	</div>
	<div class="meta">
		<div class="title">{book.title}</div>
		<div class="author muted">{authorNames(book) || 'Unknown author'}</div>
	</div>
</a>

<style>
	.card {
		display: block;
		text-decoration: none;
		min-width: 0;
	}
	.cover-wrap {
		position: relative;
		transition: transform 0.15s ease;
	}
	.card:hover .cover-wrap {
		transform: translateY(-3px);
	}
	/* Fixed height so the virtualized library grid can compute row positions. */
	.meta {
		height: var(--card-meta-h, 68px);
		padding-top: 0.6rem;
		overflow: hidden;
	}
	.title {
		font-weight: 600;
		font-size: 0.92rem;
		line-height: 1.3;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}
	.author {
		font-size: 0.82rem;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.check {
		position: absolute;
		bottom: 8px;
		right: 8px;
		display: grid;
		place-items: center;
		width: 26px;
		height: 26px;
		border-radius: 50%;
		background: rgb(255 255 255 / 0.85);
		border: 2px solid rgb(0 0 0 / 0.35);
		color: #fff;
		box-shadow: var(--shadow);
	}
	.selected .check {
		background: var(--accent);
		border-color: var(--accent);
	}
	.selectable .cover-wrap {
		transition: transform 0.12s ease, opacity 0.12s ease;
	}
	.selectable:not(.selected) .cover-wrap {
		opacity: 0.8;
	}
	.selected .cover-wrap {
		transform: scale(0.94);
		outline: 3px solid var(--accent);
		outline-offset: 2px;
		border-radius: 6px;
	}
	.card.selected:hover .cover-wrap {
		transform: scale(0.94);
	}
	.badge {
		position: absolute;
		top: 6px;
		right: 6px;
		font-size: 0.7rem;
		font-weight: 600;
		padding: 2px 8px;
		border-radius: 999px;
		background: var(--surface);
		color: var(--text);
		box-shadow: var(--shadow);
	}
	.heart {
		position: absolute;
		top: 6px;
		left: 6px;
		display: grid;
		place-items: center;
		width: 24px;
		height: 24px;
		border-radius: 50%;
		background: var(--surface);
		color: #c2410c;
		box-shadow: var(--shadow);
	}
	.bar {
		position: absolute;
		left: 8px;
		right: 8px;
		bottom: 8px;
		height: 4px;
		border-radius: 2px;
		background: rgb(0 0 0 / 0.35);
		overflow: hidden;
	}
	.bar div {
		height: 100%;
		background: #fff;
	}
</style>
