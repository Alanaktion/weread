<script lang="ts">
	import { coverUrl, coverSrcset, authorNames, type Book } from './api.ts';

	// sizes tells the browser how wide the cover is drawn, so it can pick the
	// smallest thumbnail that stays sharp.
	let {
		book,
		eager = false,
		sizes = '(max-width: 600px) 45vw, 200px'
	}: { book: Book; eager?: boolean; sizes?: string } = $props();
	let failed = $state(false);

	// Books without an embedded cover get an SVG drawn from their metadata.
	// It's computed in the browser, so the server never renders an image.
	const hue = $derived.by(() => {
		let h = 0;
		for (const c of book.title) h = (h * 31 + c.charCodeAt(0)) % 360;
		return h;
	});

	function wrap(text: string, maxChars: number, maxLines: number): string[] {
		const lines: string[] = [];
		let line = '';
		for (const word of text.split(/\s+/).filter(Boolean)) {
			const w = word.length > maxChars ? word.slice(0, maxChars - 1) + '…' : word;
			if (!line) line = w;
			else if (line.length + 1 + w.length <= maxChars) line += ' ' + w;
			else {
				lines.push(line);
				line = w;
			}
			if (lines.length === maxLines) break;
		}
		if (line && lines.length < maxLines) lines.push(line);
		else if (lines.length === maxLines && !lines[maxLines - 1].endsWith('…')) {
			lines[maxLines - 1] = lines[maxLines - 1].replace(/\s*\S*$/, '') + '…';
		}
		return lines;
	}

	const big = $derived(book.title.length <= 28);
	const titleLines = $derived(wrap(book.title, big ? 12 : 16, big ? 4 : 6));
	const author = $derived(wrap(authorNames(book), 22, 2));
</script>

{#if book.hasCover && !failed}
	<img
		class="cover"
		src={coverUrl(book, 400)}
		srcset={coverSrcset(book)}
		{sizes}
		alt=""
		loading={eager ? 'eager' : 'lazy'}
		decoding="async"
		onerror={() => (failed = true)}
	/>
{:else}
	<svg class="cover" viewBox="0 0 200 300" role="img" aria-label={book.title}>
		<defs>
			<linearGradient id="g{book.id}" x1="0" y1="0" x2="0.4" y2="1">
				<stop offset="0" stop-color="hsl({hue} 38% 44%)" />
				<stop offset="1" stop-color="hsl({(hue + 30) % 360} 42% 27%)" />
			</linearGradient>
		</defs>
		<rect width="200" height="300" fill="url(#g{book.id})" />
		<rect x="0" y="0" width="7" height="300" fill="rgb(0 0 0 / 0.18)" />
		<line x1="22" y1="34" x2="178" y2="34" stroke="hsl({hue} 45% 92% / 0.5)" stroke-width="1.5" />
		<text
			x="22"
			y="66"
			fill="hsl({hue} 45% 97%)"
			font-family="Iowan Old Style, Palatino Linotype, Palatino, Georgia, serif"
			font-weight="600"
			font-size={big ? 24 : 18}
		>
			{#each titleLines as l, i}<tspan x="22" dy={i ? (big ? 29 : 22) : 0}>{l}</tspan>{/each}
		</text>
		<text x="22" y={author.length > 1 ? 252 : 268} fill="hsl({hue} 40% 90% / 0.9)" font-family="system-ui, sans-serif" font-size="13">
			{#each author as l, i}<tspan x="22" dy={i ? 16 : 0}>{l}</tspan>{/each}
		</text>
	</svg>
{/if}

<style>
	.cover {
		display: block;
		width: 100%;
		height: auto;
		aspect-ratio: 2 / 3;
		object-fit: cover;
		border-radius: 4px 8px 8px 4px;
		background: var(--surface-2);
		box-shadow: var(--shadow);
	}
</style>
