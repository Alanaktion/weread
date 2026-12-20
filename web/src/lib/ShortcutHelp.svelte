<script lang="ts">
	import { tick } from 'svelte';
	import { goto } from '$app/navigation';
	import { handleKey, keyCaps, shortcutGroups, useShortcuts } from './shortcuts.svelte.ts';
	import { isAdmin } from './session.svelte.ts';

	// The "?" overlay, plus the shortcuts that work on every page.
	let dialog = $state<HTMLDialogElement>();
	let groups = $state<ReturnType<typeof shortcutGroups>>([]);

	export async function show() {
		groups = shortcutGroups();
		await tick();
		if (!dialog?.open) {
			dialog?.showModal();
			dialog?.focus(); // not the close button, so it doesn't start with a focus ring
		}
	}

	useShortcuts('General', [
		{ keys: ['?'], label: 'Show keyboard shortcuts', run: () => void show() },
		{ keys: ['g h'], label: 'Go to Library', run: () => void goto('/') },
		{ keys: ['g f'], label: 'Go to Favorites', run: () => void goto('/favorites') },
		{ keys: ['g b'], label: 'Go to Browse', run: () => void goto('/browse/authors') },
		{ keys: ['g l'], label: 'Go to Lists', run: () => void goto('/lists') },
		{ keys: ['g s'], label: 'Go to Stats', run: () => void goto('/stats') },
		{ keys: ['g o'], label: 'Go to Organize', run: () => void goto('/organize'), when: isAdmin },
		{ keys: ['g a'], label: 'Go to Account', run: () => void goto('/account') },
		{ keys: ['g u'], label: 'Go to Users', run: () => void goto('/users'), when: isAdmin }
	]);
</script>

<svelte:window onkeydown={handleKey} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dialog} tabindex="-1" aria-labelledby="kbd-title" onclick={(e) => e.target === dialog && dialog?.close()}>
	<div class="inner">
		<header>
			<h2 id="kbd-title">Keyboard shortcuts</h2>
			<button class="icon-btn" aria-label="Close" onclick={() => dialog?.close()}>
				<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M18.3 5.7 16.9 4.3 12 9.2 7.1 4.3 5.7 5.7 10.6 12l-4.9 4.9 1.4 1.4 4.9-4.9 4.9 4.9 1.4-1.4-4.9-4.9z" /></svg>
			</button>
		</header>
		<div class="groups">
			{#each [...groups].reverse() as g (g.group)}
				<section>
					<h3>{g.group}</h3>
					<dl>
						{#each g.items as s, i (i)}
							<div class="row">
								<dt>{s.label}</dt>
								<dd>
									{#each s.show ?? s.keys as k, ki (k)}
										{#if ki > 0}<span class="or">or</span>{/if}
										{#each keyCaps(k) as cap, j (j)}
											{#if j > 0}<span class="then">then</span>{/if}<kbd>{cap}</kbd>
										{/each}
									{/each}
								</dd>
							</div>
						{/each}
					</dl>
				</section>
			{/each}
		</div>
	</div>
</dialog>

<style>
	dialog {
		width: min(760px, calc(100vw - 2rem));
		max-height: min(85vh, 760px);
		padding: 0;
		border: 1px solid var(--border);
		border-radius: 16px;
		background: var(--surface);
		color: var(--text);
		box-shadow: 0 20px 60px rgb(0 0 0 / 0.3);
	}
	dialog:focus {
		outline: none;
	}
	dialog::backdrop {
		background: rgb(0 0 0 / 0.45);
	}
	.inner {
		padding: 1rem 1.25rem 1.25rem;
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		margin-bottom: 0.5rem;
	}
	h2 {
		margin: 0;
		font-size: 1.25rem;
	}
	.groups {
		columns: 2 320px;
		column-gap: 2rem;
	}
	section {
		break-inside: avoid;
		margin-bottom: 1rem;
	}
	h3 {
		font-size: 0.8rem;
		text-transform: uppercase;
		letter-spacing: 0.05em;
		color: var(--muted);
		margin: 0 0 0.4rem;
		padding-top: 0.5rem;
	}
	dl {
		margin: 0;
	}
	.row {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		gap: 1rem;
		padding: 0.3rem 0;
		border-bottom: 1px solid var(--border);
		font-size: 0.9rem;
	}
	dd {
		margin: 0;
		white-space: nowrap;
		display: flex;
		align-items: baseline;
		gap: 0.25rem;
	}
	kbd {
		display: inline-block;
		min-width: 1.6em;
		padding: 0.05rem 0.4rem;
		border: 1px solid var(--border);
		border-bottom-width: 2px;
		border-radius: 6px;
		background: var(--bg);
		font-family: ui-monospace, monospace;
		font-size: 0.8rem;
		text-align: center;
	}
	.or,
	.then {
		font-size: 0.75rem;
		color: var(--muted);
	}
</style>
