<script lang="ts">
	import { api, type ReadingList } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import { goto } from '$app/navigation';
	import { useShortcuts } from '#lib/shortcuts.svelte.ts';

	useShortcuts('Lists', [
		{ keys: ['n'], label: 'New list', run: () => document.querySelector<HTMLElement>('input[aria-label="New list name"]')?.focus() }
	]);

	let lists = $state<ReadingList[] | null>(null);
	let error = $state('');
	let name = $state('');
	let creating = $state(false);

	$effect(() => {
		api.lists().then((l) => (lists = l)).catch((e) => (error = e.message));
	});

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (!name.trim()) return;
		creating = true;
		try {
			const l = await api.createList(name);
			goto(`/lists/${l.id}`);
		} catch (err) {
			error = (err as Error).message;
			creating = false;
		}
	}
</script>

<svelte:head><title>Lists · WeRead</title></svelte:head>

<AppHeader />

<main>
	<div class="head">
		<h1>Reading lists</h1>
		<form onsubmit={create}>
			<input type="text" placeholder="New list name" bind:value={name} maxlength="200" aria-label="New list name" />
			<button class="btn primary" disabled={creating || !name.trim()}>Create list</button>
		</form>
	</div>

	{#if error}
		<p class="muted">Couldn't load lists: {error}</p>
	{:else if lists === null}
		<p class="muted">Loading…</p>
	{:else if lists.length === 0}
		<div class="empty">
			<p>No reading lists yet.</p>
			<p class="muted">Make one here, or use “Add to list” on any book: a to-read pile, a book club, comfort reads.</p>
			<p class="muted">Or filter the library and use “Save as smart list” for a list that keeps itself up to date.</p>
		</div>
	{:else}
		<div class="grid">
			{#each lists as l (l.id)}
				<a class="list" href="/lists/{l.id}">
					<div class="mosaic" aria-hidden="true">
						{#each [0, 1, 2, 3] as i}
							<div class="tile">
								{#if l.preview[i]}
									<img src="/api/books/{l.preview[i]}/cover?w=200" alt="" loading="lazy" onerror={(e) => ((e.currentTarget as HTMLElement).style.display = 'none')} />
								{/if}
							</div>
						{/each}
					</div>
					<div class="name">{l.name}{#if l.query}<span class="smart" title="Smart list: fills itself from saved filters">Smart</span>{/if}</div>
					<div class="meta muted">
						{l.count} book{l.count === 1 ? '' : 's'}{#if l.count && l.unread < l.count}{` · ${l.count - l.unread} finished`}{/if}
					</div>
				</a>
			{/each}
		</div>
	{/if}
</main>

<style>
	main {
		max-width: 1200px;
		margin: 0 auto;
		padding: 1.5rem 1rem 4rem;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		margin-bottom: 1.5rem;
	}
	h1 {
		font-size: 1.6rem;
	}
	.smart {
		margin-left: 0.5rem;
		padding: 0.05rem 0.45rem;
		border-radius: 999px;
		font-size: 0.7rem;
		font-weight: 600;
		vertical-align: middle;
		color: var(--accent);
		border: 1px solid var(--accent);
	}
	form {
		display: flex;
		gap: 0.5rem;
	}
	form input {
		padding: 0.55rem 0.9rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
		min-width: 0;
		width: 16rem;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
		gap: 1.75rem 1.25rem;
	}
	.list {
		text-decoration: none;
	}
	.mosaic {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 3px;
		aspect-ratio: 4 / 3;
		border-radius: 12px;
		overflow: hidden;
		background: var(--surface-2);
		box-shadow: var(--shadow);
		transition: transform 0.15s;
	}
	.list:hover .mosaic {
		transform: translateY(-3px);
	}
	.tile {
		background: color-mix(in srgb, var(--surface-2) 70%, var(--border));
		overflow: hidden;
	}
	.tile img {
		width: 100%;
		height: 100%;
		object-fit: cover;
		display: block;
	}
	.name {
		margin-top: 0.7rem;
		font-weight: 600;
		font-family: var(--font-serif);
		font-size: 1.1rem;
	}
	.meta {
		font-size: 0.85rem;
	}
	.empty {
		text-align: center;
		padding: 3rem 1rem;
	}
	.empty p {
		margin: 0.25rem 0;
	}
	@media (max-width: 560px) {
		form,
		form input {
			width: 100%;
		}
		form input {
			flex: 1;
		}
		.grid {
			grid-template-columns: repeat(2, 1fr);
		}
	}
</style>
