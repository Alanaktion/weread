<script lang="ts">
	import '../app.css';
	import ShortcutHelp from '#lib/ShortcutHelp.svelte';
	let { children } = $props();
</script>

<ShortcutHelp />
{@render children()}
