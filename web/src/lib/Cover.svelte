<script lang="ts">
	import { coverUrl, authorNames, type Book } from './api';

	let { book, eager = false }: { book: Book; eager?: boolean } = $props();
	let failed = $state(false);

	// Generated covers get a stable hue per title.
	const hue = $derived.by(() => {
		let h = 0;
		for (const c of book.title) h = (h * 31 + c.charCodeAt(0)) % 360;
		return h;
	});
</script>

{#if book.hasCover && !failed}
	<img
		class="cover"
		src={coverUrl(book)}
		alt=""
		loading={eager ? 'eager' : 'lazy'}
		decoding="async"
		onerror={() => (failed = true)}
	/>
{:else}
	<div class="cover generated" style:--h={hue} aria-hidden="true">
		<span class="t">{book.title}</span>
		{#if book.authors.length}<span class="a">{authorNames(book)}</span>{/if}
	</div>
{/if}

<style>
	.cover {
		display: block;
		width: 100%;
		aspect-ratio: 2 / 3;
		object-fit: cover;
		border-radius: 4px 8px 8px 4px;
		background: var(--surface-2);
		box-shadow: var(--shadow);
	}
	.generated {
		display: flex;
		flex-direction: column;
		justify-content: space-between;
		padding: 14% 10%;
		background: linear-gradient(160deg, hsl(var(--h) 35% 42%), hsl(calc(var(--h) + 30) 40% 28%));
		color: hsl(var(--h) 40% 96%);
		overflow: hidden;
		container-type: inline-size;
	}
	.t {
		font-family: var(--font-serif);
		font-weight: 600;
		font-size: clamp(0.8rem, 12cqi, 1.6rem);
		line-height: 1.15;
		overflow-wrap: anywhere;
		display: -webkit-box;
		-webkit-line-clamp: 5;
		line-clamp: 5;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}
	.a {
		font-size: clamp(0.65rem, 8cqi, 0.95rem);
		opacity: 0.85;
	}
</style>
