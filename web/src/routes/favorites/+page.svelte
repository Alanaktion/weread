<script lang="ts">
	import LibraryView from '#lib/LibraryView.svelte';
</script>

<LibraryView title="Favorites" base={{ favorite: 1 }} defaultSort="favorited">
	{#snippet empty()}
		<p>No favorites yet.</p>
		<p class="muted">Tap the heart on any book to keep it here.</p>
	{/snippet}
</LibraryView>
