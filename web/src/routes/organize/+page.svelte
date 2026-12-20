<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		api,
		type Folder,
		type FolderLayout,
		type LayoutMode,
		type Library,
		type LibraryType,
		type RebuildStatus,
		type Rule,
		type RuleInput,
		type ViewFacets
	} from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import RuleEditor from '#lib/RuleEditor.svelte';
	import CombineDialog from '#lib/CombineDialog.svelte';

	// Organize: browse the library's folders, see what needs tidying, and
	// set up folder rules that fill in details from where files sit.
	// Everything is stored in WeRead; files are never changed.
	const folder = $derived(page.url.searchParams.get('folder') ?? '');
	const crumbs = $derived(folder ? folder.split('/') : []);

	// Several library folders: pick one to browse its folders. With just
	// one, it is always picked.
	let libraries = $state<Library[] | null>(null);
	const libParam = $derived(Number(page.url.searchParams.get('library') ?? 0));
	const lib = $derived(
		libraries ? (libraries.length === 1 ? libraries[0] : libraries.find((l) => l.id === libParam) ?? null) : null
	);
	const multi = $derived((libraries?.length ?? 0) > 1);
	const libId = $derived(lib?.id ?? 0);
	// Folder queries are scoped to the picked library when there are several.
	const scopeId = $derived(multi ? libId : 0);
	const loadLibraries = () => api.libraries().then((l) => (libraries = l)).catch((e) => (error = e.message));
	loadLibraries();

	let folders = $state<Folder[]>([]);
	let loose = $state(0);
	let facets = $state<ViewFacets | null>(null);
	let total = $state(0);
	let rules = $state<Rule[]>([]);
	let editing = $state<RuleInput | null>(null);
	let message = $state('');
	let combining = $state(false);
	let error = $state('');

	let layout = $state<FolderLayout | null>(null);
	function load() {
		const f = folder;
		const l = scopeId || undefined;
		if (multi && !lib) {
			folders = [];
			loose = 0;
		} else {
			api.folders(f, scopeId).then((r) => {
				if (f !== folder) return;
				folders = r.folders;
				loose = r.loose;
			}).catch((e) => (error = e.message));
		}
		api.books({ folder: f || undefined, library: l, limit: 1, total: 1 }).then((r) => (total = r.total)).catch(() => {});
		api.viewFacets({ folder: f || undefined, library: l }).then((x) => f === folder && (facets = x)).catch(() => {});
		layout = null;
		if (libId) api.layout(libId, f).then((x) => f === folder && (layout = x)).catch(() => {});
		loadRules();
	}
	const loadRules = () => api.rules().then((r) => (rules = r));

	$effect(() => {
		void folder;
		void libId;
		if (!libraries) return;
		facets = null;
		editing = null;
		load();
	});
	$effect(() => {
		follow(); // pick up a rebuild that's already running
	});

	const open = (path: string, library = multi ? libId : 0) => {
		const p = new URLSearchParams();
		if (library) p.set('library', String(library));
		if (path) p.set('folder', path);
		goto(`/organize${p.size ? '?' + p : ''}`);
	};
	const crumbPath = (i: number) => crumbs.slice(0, i + 1).join('/');
	const here = $derived(folder ? crumbs[crumbs.length - 1] : multi && lib ? lib.name : multi ? 'All libraries' : 'Whole library');
	const libraryHref = (extra = '') =>
		`/?${scopeId ? `library=${scopeId}&` : ''}${folder ? `folder=${encodeURIComponent(folder)}&` : ''}label=${encodeURIComponent(here)}${extra}`;
	const libName = (id?: number) => libraries?.find((l) => l.id === id)?.name ?? 'library';

	// --- library type and comic layout ---------------------------------------
	const typeLabels: Record<LibraryType, string> = { books: 'Books', comics: 'Comics', manga: 'Manga' };
	async function setType(t: LibraryType) {
		if (!lib) return;
		const { rescan } = await api.updateLibrary(lib.id, { type: t });
		await loadLibraries();
		if (rescan) message = `${lib.name} is now a ${typeLabels[t].toLowerCase()} library. Rescanning to pick up the change.`;
		load();
	}
	// Library name: defaults to the type ("Books", "Books 2"); a name typed
	// here is kept until it's cleared.
	let nameDraft = $state('');
	$effect(() => {
		nameDraft = lib?.name ?? '';
	});
	async function saveName(name: string) {
		if (!lib) return;
		try {
			await api.updateLibrary(lib.id, { name });
			await loadLibraries();
			message = name ? `Renamed to ${name.trim()}.` : `Back to the default name.`;
		} catch (e) {
			message = (e as Error).message;
		}
	}
	const modes: { mode: LayoutMode; title: string; text: string }[] = [
		{ mode: 'chapters', title: 'Chapters of one book', text: 'Each folder holding image folders or CBZ/CBR files is one book; those are its chapters.' },
		{ mode: 'books', title: 'Separate books', text: 'Every image folder and CBZ/CBR file is a book of its own.' },
		{ mode: 'ignore', title: 'Skip image folders', text: 'Folders of images here are not comics. CBZ/CBR files are still books.' }
	];
	const defaultText = $derived(
		lib?.type === 'books'
			? 'Book libraries skip folders of images; CBZ/CBR files are books.'
			: 'Image folders are chapters of the folder holding them ({title}/{chapter}/page.jpg); CBZ/CBR files are books.'
	);
	let layoutBusy = $state(false);
	async function setLayout(mode: LayoutMode | '') {
		if (!libId) return;
		layoutBusy = true;
		try {
			layout = await api.setLayout(libId, folder, mode);
			message = 'Saved. Rescanning to regroup these comics; your files are not changed.';
			setTimeout(load, 1500);
		} catch (e) {
			message = (e as Error).message;
		} finally {
			layoutBusy = false;
		}
	}
	const showLayout = $derived(
		!!layout && (layout.type !== 'books' || !!layout.mode || !layout.default || (facets?.formats ?? []).some((f) => ['cbz', 'cbr', 'imgdir'].includes(f.value)))
	);

	const presets: { title: string; text: string; rule: Partial<RuleInput> }[] = $derived([
		{ title: 'Subfolders are authors', text: 'Jane Doe/… → author Jane Doe', rule: { pattern: '{author}/**' } },
		{ title: 'Authors, then series', text: 'Jane Doe/Saga/… → author and series', rule: { pattern: '{author}/{series}/**' } },
		{ title: 'Author - Title file names', text: 'Jane Doe - Story.txt → both', rule: { pattern: '**/{author} - {title}' } },
		{ title: 'Numbered series files', text: 'Saga/02 - Title.txt → series #2', rule: { pattern: '**/{series}/{index} - {title}' } },
		{ title: 'One author for all', text: 'Set the same author on everything here', rule: { pattern: '', set: { author: '' } } },
		{ title: 'Tag everything here', text: 'Add tags to every book in this folder', rule: { pattern: '', tags: [folder.split('/').pop() || 'tag'] } },
		{ title: 'Custom pattern', text: 'Write your own with placeholders', rule: { pattern: '' } }
	]);

	function startRule(p: Partial<RuleInput>) {
		message = '';
		editing = { folder, library: scopeId || undefined, pattern: '', mode: 'fill', enabled: true, tags: [], ...p, set: { ...(p.set ?? {}) } };
	}
	function editRule(r: Rule) {
		message = '';
		editing = { ...r, set: { ...(r.set ?? {}) }, tags: [...(r.tags ?? [])] };
	}
	// Rules are applied to books in the background; follow along until done.
	let progress = $state<RebuildStatus | null>(null);
	let polling = false;
	async function follow() {
		if (polling) return;
		polling = true;
		try {
			for (;;) {
				const st = await api.ruleStatus();
				progress = st.running ? st : null;
				if (!st.running) {
					if (st.error) message = `Updating books failed: ${st.error}`;
					break;
				}
				await new Promise((r) => setTimeout(r, 700));
			}
		} catch {
			progress = null;
		} finally {
			polling = false;
			load();
		}
	}
	function saved(msg: string) {
		message = msg;
		editing = null;
		load();
		follow();
	}
	async function toggle(r: Rule) {
		const { rebuilt } = await api.saveRule({ ...r, enabled: !r.enabled });
		message = `Rule ${r.enabled ? 'turned off' : 'turned on'}. Updating ${rebuilt.toLocaleString()} books.`;
		load();
		follow();
	}
	let confirmDelete = $state(0);
	async function remove(r: Rule) {
		const { rebuilt } = await api.deleteRule(r.id);
		confirmDelete = 0;
		message = `Rule deleted. Putting ${rebuilt.toLocaleString()} books back to their own details.`;
		load();
		follow();
	}
	async function move(r: Rule, by: number) {
		await api.moveRule(r.id, rules.indexOf(r) + by);
		load();
		follow();
	}
	const describe = (r: Rule) => {
		const parts: string[] = [];
		if (r.pattern) parts.push(r.pattern);
		for (const [k, v] of Object.entries(r.set ?? {})) if (v) parts.push(`${k} = ${v}`);
		if (r.tags?.length) parts.push(`tags: ${r.tags.join(', ')}`);
		return parts.join(' · ');
	};
	const inHere = (r: Rule) =>
		(!r.library || !scopeId || r.library === scopeId) &&
		(!folder || r.folder === folder || r.folder.startsWith(folder + '/') || folder.startsWith(r.folder + '/') || r.folder === '');
</script>

<svelte:head><title>Organize · WeRead</title></svelte:head>

<AppHeader />

<main>
	<div class="intro">
		<h1>Organize</h1>
		<p class="muted">Fix up books with missing or messy details. Rules and edits are stored in WeRead; your files are never changed.</p>
	</div>

	{#if folder || (multi && lib)}
	<nav class="crumbs" aria-label="Folder">
		{#if multi}
			<button class:here={!lib} onclick={() => open('', 0)}>Libraries</button>
			{#if lib}
				<span aria-hidden="true">/</span>
				<button class:here={!folder} onclick={() => open('')}>{lib.name}</button>
			{/if}
		{:else}
			<button class:here={!folder} onclick={() => open('')}>Library</button>
		{/if}
		{#each crumbs as c, i (i)}
			<span aria-hidden="true">/</span>
			<button class:here={i === crumbs.length - 1} onclick={() => open(crumbPath(i))}>{c}</button>
		{/each}
	</nav>
	{/if}

	<div class="layout">
		<aside class="folders">
			{#if multi && !lib}
				<h2>Libraries</h2>
				<ul>
					{#each libraries ?? [] as l (l.id)}
						<li>
							<button onclick={() => open('', l.id)}>
								<span class="name">{l.name}{#if !l.name.startsWith(typeLabels[l.type])}{' '}<span class="muted small">{typeLabels[l.type]}</span>{/if}</span>
								<span class="muted n">{l.books.toLocaleString()}</span>
							</button>
						</li>
					{/each}
				</ul>
			{:else}
			<h2>Folders</h2>
			{#if folders.length === 0}
				<p class="muted small">No subfolders.</p>
			{:else}
				<ul>
					{#each folders as f (f.path)}
						<li>
							<button onclick={() => open(f.path)}>
								<span class="name">{f.name}</span>
								<span class="muted n">{f.books.toLocaleString()}</span>
							</button>
						</li>
					{/each}
				</ul>
			{/if}
			{#if loose}<p class="muted small">{loose.toLocaleString()} book{loose === 1 ? '' : 's'} directly in this folder.</p>{/if}
			{/if}
		</aside>

		<div class="main">
			<section class="card">
				<div class="summary">
					<div>
						<h2>{here}</h2>
						<p class="muted">{total.toLocaleString()} books</p>
					</div>
					<a class="btn" href={libraryHref()}>View books</a>
				</div>
				{#if facets}
					<div class="attention">
						{#each facets.missing as m (m.value)}
							{#if m.count}
								<a class="chip" href={libraryHref(`&missing=${m.value}`)}>{m.label}<span class="n">{m.count.toLocaleString()}</span></a>
							{/if}
						{/each}
						{#if facets.missing.every((m) => !m.count)}<span class="muted small">Nothing obviously missing here.</span>{/if}
					</div>
					<p class="muted small">Open one of these, then use <strong>Select</strong> and <strong>Edit details…</strong> to fix several books at once.</p>
				{/if}
			</section>

			{#if lib && !folder}
				<section class="card row-card">
					<div>
						<h2>Library name</h2>
						<p class="muted small">
							{#if lib.nameSource === 'config'}
								Set in the server configuration, which wins at the next restart.
							{:else if lib.nameSource === 'custom'}
								Clear it to go back to the default name.
							{:else}
								Named after its type by default.
							{/if}
						</p>
					</div>
					<form class="name-form" onsubmit={(e) => { e.preventDefault(); void saveName(nameDraft); }}>
						<input aria-label="Library name" bind:value={nameDraft} maxlength="100" placeholder={typeLabels[lib.type]} />
						<button class="btn" type="submit" disabled={nameDraft.trim() === lib.name}>Save</button>
						{#if lib.nameSource === 'custom'}
							<button class="btn" type="button" onclick={() => saveName('')}>Use default</button>
						{/if}
					</form>
				</section>
				<section class="card row-card">
					<div>
						<h2>Library type</h2>
						<p class="muted small">
							{lib.path}. Comics and manga libraries treat folders of images as comics; manga reads right to left.
						</p>
					</div>
					<div class="seg" role="group" aria-label="Library type">
						{#each Object.entries(typeLabels) as [t, label] (t)}
							<button aria-pressed={lib.type === t} onclick={() => setType(t as LibraryType)}>{label}</button>
						{/each}
					</div>
				</section>
			{/if}

			{#if layout && showLayout}
				<section class="card">
					<h2>Comics in {folder ? `“${crumbs[crumbs.length - 1]}”` : 'this library'}</h2>
					<p class="muted small">
						{#if layout.mode}
							Set here.
						{:else if !layout.default}
							Following “{layout.from || lib?.name}”.
						{:else}
							Default: {defaultText}
						{/if}
						Subfolders follow this unless they have their own setting.
					</p>
					<div class="modes">
						<button class="preset" aria-pressed={!layout.mode} disabled={layoutBusy} onclick={() => setLayout('')}>
							<strong>{folder ? 'Same as the folder above' : 'Library default'}</strong>
							<span class="muted">{layout.mode ? (folder ? 'Follow the folder above, or the library default.' : defaultText) : !layout.default ? `Currently: ${modes.find((m) => m.mode === layout!.effective)?.title ?? 'default'}` : defaultText}</span>
						</button>
						{#each modes as m (m.mode)}
							<button class="preset" aria-pressed={layout.mode === m.mode} disabled={layoutBusy} onclick={() => setLayout(m.mode)}>
								<strong>{m.title}</strong>
								<span class="muted">{m.text}</span>
							</button>
						{/each}
					</div>
				</section>
			{/if}

			{#if loose >= 2 && lib?.type !== 'comics' && lib?.type !== 'manga'}
				<section class="card chapters">
					<div>
						<h2>Chapters as separate files?</h2>
						<p class="muted small">
							{loose.toLocaleString()} books sit directly in {folder ? 'this folder' : 'the library folder'}. If they're chapters of one story, combine
							the text files into a single book, read in order. You can split it back any time.
						</p>
					</div>
					<button class="btn" onclick={() => (combining = true)}>Combine…</button>
				</section>
			{/if}
			{#if combining}<CombineDialog {folder} library={scopeId} onclose={() => (combining = false)} />{/if}

			{#if message}<p class="message" role="status">{message}</p>{/if}
			{#if progress}
				<div class="progress" role="status">
					<span>Updating books in the background: {progress.done.toLocaleString()} of {progress.total.toLocaleString()}</span>
					<progress max={progress.total || 1} value={progress.done}></progress>
				</div>
			{/if}
			{#if error}<p class="error">{error}</p>{/if}

			{#if editing}
				<section class="card">
					<h2>{editing.id ? 'Edit rule' : 'New rule'}</h2>
					<RuleEditor bind:rule={editing} onsaved={saved} oncancel={() => (editing = null)} />
				</section>
			{:else}
				<section>
					<h2>Add a rule for {folder ? `“${crumbs[crumbs.length - 1]}”` : multi && lib ? lib.name : multi ? 'every library' : 'the library'}</h2>
					<div class="presets">
						{#each presets as p (p.title)}
							<button class="preset" onclick={() => startRule(p.rule)}>
								<strong>{p.title}</strong>
								<span class="muted">{p.text}</span>
							</button>
						{/each}
					</div>
				</section>
			{/if}

			<section>
				<h2>Rules</h2>
				{#if rules.length === 0}
					<p class="muted small">No rules yet. Rules apply in order, and your own edits on a book always win over them.</p>
				{:else}
					<ol class="rules">
						{#each rules as r, i (r.id)}
							<li class:off={!r.enabled} class:dim={!inHere(r)}>
								<div class="what">
									<span class="where">{#if multi}{r.library ? libName(r.library) : 'Every library'}{r.folder ? ' / ' : ''}{/if}{r.folder || (multi ? '' : 'Whole library')}</span>
									<code>{describe(r)}</code>
									<span class="muted small">{r.mode === 'replace' ? 'Replaces file details' : 'Fills in missing details'}{r.enabled ? '' : ' · off'}</span>
								</div>
								<div class="acts">
									<button class="icon" disabled={i === 0} onclick={() => move(r, -1)} aria-label="Move up">↑</button>
									<button class="icon" disabled={i === rules.length - 1} onclick={() => move(r, 1)} aria-label="Move down">↓</button>
									<button class="btn small" onclick={() => toggle(r)}>{r.enabled ? 'Turn off' : 'Turn on'}</button>
									<button class="btn small" onclick={() => editRule(r)}>Edit</button>
									{#if confirmDelete === r.id}
										<button class="btn small danger" onclick={() => remove(r)}>Delete</button>
									{:else}
										<button class="btn small" onclick={() => (confirmDelete = r.id)}>Delete…</button>
									{/if}
								</div>
							</li>
						{/each}
					</ol>
				{/if}
			</section>
		</div>
	</div>
</main>

<style>
	main {
		max-width: 1200px;
		margin: 0 auto;
		padding: 1.5rem 1rem 4rem;
	}
	h1 {
		font-size: 1.6rem;
		margin: 0;
	}
	h2 {
		font-size: 1.1rem;
		margin: 0 0 0.6rem;
	}
	.intro p {
		margin: 0.25rem 0 1rem;
	}
	.crumbs {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.3rem;
		margin-bottom: 1rem;
		font-size: 0.92rem;
	}
	.crumbs button {
		border: 0;
		background: none;
		padding: 0.1rem 0.2rem;
		font: inherit;
		color: var(--accent);
		cursor: pointer;
	}
	.crumbs button.here {
		color: var(--text);
		font-weight: 600;
	}
	.layout {
		display: grid;
		grid-template-columns: 240px minmax(0, 1fr);
		gap: 1.5rem;
		align-items: start;
	}
	.folders ul {
		list-style: none;
		padding: 0;
		margin: 0;
		max-height: 70vh;
		overflow: auto;
	}
	.folders button {
		display: flex;
		justify-content: space-between;
		gap: 0.5rem;
		width: 100%;
		border: 0;
		background: none;
		padding: 0.35rem 0.5rem;
		border-radius: 6px;
		font: inherit;
		font-size: 0.9rem;
		text-align: left;
		color: var(--text);
		cursor: pointer;
	}
	.folders button:hover {
		background: var(--surface-2);
	}
	.folders .name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.main {
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		min-width: 0;
	}
	.card {
		padding: 1rem 1.1rem;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
	}
	.summary {
		display: flex;
		justify-content: space-between;
		align-items: start;
		gap: 1rem;
	}
	.summary p {
		margin: 0;
	}
	.attention {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		margin-top: 0.75rem;
	}
	.chip {
		font-size: 0.82rem;
		padding: 0.25rem 0.75rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--bg);
		color: var(--text);
		text-decoration: none;
	}
	.chip:hover {
		border-color: var(--accent);
	}
	.chip .n {
		margin-left: 0.4rem;
		color: var(--accent);
		font-weight: 600;
	}
	.small {
		font-size: 0.82rem;
	}
	.presets {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
		gap: 0.6rem;
	}
	.preset {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		text-align: left;
		padding: 0.75rem 0.85rem;
		border-radius: var(--radius);
		border: 1px solid var(--border);
		background: var(--surface);
		font: inherit;
		color: var(--text);
		cursor: pointer;
	}
	.preset:hover {
		border-color: var(--accent);
	}
	.preset span {
		font-size: 0.8rem;
	}
	.rules {
		list-style: none;
		padding: 0;
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}
	.rules li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		padding: 0.6rem 0.8rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		background: var(--surface);
	}
	.rules li.off {
		opacity: 0.6;
	}
	.rules li.dim {
		opacity: 0.55;
	}
	.what {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		min-width: 0;
	}
	.where {
		font-weight: 600;
		font-size: 0.9rem;
	}
	.what code {
		font-size: 0.82rem;
		overflow-wrap: anywhere;
	}
	.acts {
		display: flex;
		gap: 0.3rem;
		align-items: center;
		flex-shrink: 0;
	}
	.btn.small {
		font-size: 0.8rem;
		padding: 0.25rem 0.6rem;
	}
	.icon {
		border: 1px solid var(--border);
		background: var(--surface);
		border-radius: 6px;
		width: 1.8rem;
		height: 1.8rem;
		cursor: pointer;
		color: var(--text);
	}
	.icon:disabled {
		opacity: 0.35;
		cursor: default;
	}
	.row-card {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
	}
	.row-card h2,
	.row-card p {
		margin: 0 0 0.2rem;
	}
	.name-form {
		display: flex;
		gap: 0.4rem;
		flex-shrink: 0;
	}
	.name-form input {
		width: 14rem;
		padding: 0.4rem 0.8rem;
		border-radius: 999px;
		border: 1px solid var(--border);
		background: var(--surface);
	}
	.seg {
		display: flex;
		flex-shrink: 0;
		border-radius: 8px;
		overflow: hidden;
		border: 1px solid var(--border);
	}
	.seg button {
		border: 0;
		background: var(--surface);
		color: var(--text);
		padding: 0.4rem 0.8rem;
		font: inherit;
		font-size: 0.85rem;
		cursor: pointer;
	}
	.seg button + button {
		border-left: 1px solid var(--border);
	}
	.seg button[aria-pressed='true'] {
		background: var(--accent);
		color: var(--bg);
		font-weight: 600;
	}
	.modes {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
		gap: 0.6rem;
		margin-top: 0.75rem;
	}
	.preset[aria-pressed='true'] {
		border-color: var(--accent);
		box-shadow: inset 0 0 0 1px var(--accent);
	}
	.chapters {
		display: flex;
		align-items: center;
		gap: 1rem;
	}
	.chapters h2 {
		margin: 0 0 0.2rem;
	}
	.chapters p {
		margin: 0;
	}
	.progress {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		font-size: 0.85rem;
		margin: 0 0 0.75rem;
	}
	.progress progress {
		width: 100%;
		accent-color: var(--accent);
	}
	.message {
		margin: 0;
		padding: 0.6rem 0.9rem;
		border-radius: 8px;
		background: var(--surface-2);
	}
	.error {
		color: #b42318;
	}
	@media (max-width: 760px) {
		.layout {
			grid-template-columns: 1fr;
		}
		.rules li {
			flex-direction: column;
			align-items: stretch;
		}
	}
</style>
