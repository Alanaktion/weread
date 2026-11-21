<script lang="ts">
	import Cover from './Cover.svelte';
	import { authorNames, type Book } from './api';

	let { book, eager = false }: { book: Book; eager?: boolean } = $props();
	const pct = $derived(book.progress && book.progress.status === 'reading' ? Math.round(book.progress.percent * 100) : null);
</script>

<a class="card" href="/books/{book.id}">
	<div class="cover-wrap">
		<Cover {book} {eager} />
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
