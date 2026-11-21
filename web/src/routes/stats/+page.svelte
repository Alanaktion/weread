<script lang="ts">
	import { api, type Book, type ReadingStats } from '#lib/api.ts';
	import AppHeader from '#lib/AppHeader.svelte';
	import Shelf from '#lib/Shelf.svelte';

	let stats = $state<ReadingStats | null>(null);
	let finished = $state<Book[]>([]);
	let error = $state('');

	$effect(() => {
		api.readingStats().then((s) => (stats = s)).catch((e) => (error = e.message));
		api.books({ status: 'finished', sort: 'finished', limit: 30 }).then((r) => (finished = r.books)).catch(() => {});
	});

	const pad = (n: number) => String(n).padStart(2, '0');
	const ymd = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
	const monthLabel = (period: string) =>
		new Date(Number(period.slice(0, 4)), Number(period.slice(5, 7)) - 1, 1).toLocaleDateString(undefined, { month: 'short' });

	const maxMonth = $derived(Math.max(1, ...(stats?.perMonth.map((m) => m.count) ?? [1])));
	const maxYear = $derived(Math.max(1, ...(stats?.perYear.map((m) => m.count) ?? [1])));

	// The activity calendar: 53 weekly columns ending this week, Sunday first.
	const weeks = $derived.by(() => {
		const active = new Set(stats?.days ?? []);
		const today = new Date();
		const start = new Date(today);
		start.setDate(today.getDate() - today.getDay() - 52 * 7);
		const cols: { date: string; on: boolean; future: boolean }[][] = [];
		for (let w = 0; w < 53; w++) {
			const col = [];
			for (let d = 0; d < 7; d++) {
				const day = new Date(start);
				day.setDate(start.getDate() + w * 7 + d);
				const date = ymd(day);
				col.push({ date, on: active.has(date), future: day > today });
			}
			cols.push(col);
		}
		return cols;
	});
	const plural = (n: number, word: string) => `${n.toLocaleString()} ${word}${n === 1 ? '' : 's'}`;
</script>

<svelte:head><title>Reading stats · WeRead</title></svelte:head>

<AppHeader />

<main>
	<h1>Reading stats</h1>
	{#if error}
		<p class="muted">Couldn't load stats: {error}</p>
	{:else if !stats}
		<p class="muted">Loading…</p>
	{:else}
		<div class="tiles">
			<a class="tile" href="/?status=finished&sort=finished"><strong>{stats.finishedThisYear}</strong><span>finished this year</span></a>
			<div class="tile"><strong>{stats.finishedThisMonth}</strong><span>finished this month</span></div>
			<a class="tile" href="/?status=reading&sort=recent"><strong>{stats.reading}</strong><span>reading now</span></a>
			<div class="tile"><strong>{stats.currentStreak}</strong><span>day streak{stats.currentStreak ? '' : ' (read today to start one)'}</span></div>
			<div class="tile"><strong>{stats.longestStreak}</strong><span>longest streak</span></div>
			<div class="tile"><strong>{stats.daysRead}</strong><span>days with reading</span></div>
		</div>

		<section>
			<h2>Finished, last 12 months</h2>
			<div class="bars" role="img" aria-label="Books finished per month">
				{#each stats.perMonth as m (m.period)}
					<div class="bar-col" title="{plural(m.count, 'book')} in {m.period}">
						<span class="n">{m.count || ''}</span>
						<div class="bar" style:height="{(m.count / maxMonth) * 100}%"></div>
						<span class="label">{monthLabel(m.period)}</span>
					</div>
				{/each}
			</div>
		</section>

		<section>
			<h2>Reading days</h2>
			<div class="calendar" role="img" aria-label="{plural(stats.days.length, 'day')} with reading in the last year">
				{#each weeks as col, i (i)}
					<div class="week">
						{#each col as d (d.date)}
							<span class="day" class:on={d.on} class:future={d.future} title={d.date}></span>
						{/each}
					</div>
				{/each}
			</div>
			<p class="muted small">{plural(stats.days.length, 'day')} with reading in the last year.</p>
		</section>

		{#if stats.perYear.length > 1}
			<section>
				<h2>By year</h2>
				<ul class="years">
					{#each stats.perYear as y (y.period)}
						<li>
							<span class="year">{y.period}</span>
							<span class="ybar" style:width="{(y.count / maxYear) * 100}%"></span>
							<span class="muted">{y.count}</span>
						</li>
					{/each}
				</ul>
			</section>
		{/if}

		<Shelf title="Recently finished" books={finished} href="/?status=finished&sort=finished" />
		{#if stats.finishedTotal === 0}
			<p class="muted">Books you finish show up here, with a running history of what you read and when.</p>
		{/if}
	{/if}
</main>

<style>
	main {
		max-width: 1100px;
		margin: 0 auto;
		padding: 1.5rem 1rem 4rem;
	}
	h1 {
		font-size: 1.6rem;
		margin-bottom: 1.25rem;
	}
	h2 {
		font-size: 1.15rem;
		margin: 0 0 0.75rem;
	}
	section {
		margin: 2.25rem 0;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
		gap: 0.75rem;
	}
	.tile {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		padding: 0.9rem 1rem;
		border-radius: var(--radius);
		background: var(--surface);
		border: 1px solid var(--border);
		text-decoration: none;
		color: var(--text);
	}
	a.tile:hover {
		border-color: var(--accent);
	}
	.tile strong {
		font-family: var(--font-serif);
		font-size: 2rem;
		line-height: 1.1;
	}
	.tile span {
		font-size: 0.85rem;
		color: var(--muted);
	}
	.bars {
		display: grid;
		grid-template-columns: repeat(12, 1fr);
		gap: 0.5rem;
		height: 180px;
		align-items: end;
	}
	.bar-col {
		display: flex;
		flex-direction: column;
		justify-content: flex-end;
		align-items: center;
		height: 100%;
		gap: 0.25rem;
	}
	.bar {
		width: 100%;
		max-width: 44px;
		min-height: 2px;
		border-radius: 4px 4px 0 0;
		background: var(--accent);
	}
	.bar-col .n {
		font-size: 0.75rem;
		color: var(--muted);
	}
	.bar-col .label {
		font-size: 0.75rem;
		color: var(--muted);
	}
	.calendar {
		display: flex;
		gap: 3px;
		overflow-x: auto;
		padding-bottom: 0.25rem;
	}
	.week {
		display: flex;
		flex-direction: column;
		gap: 3px;
	}
	.day {
		width: 12px;
		height: 12px;
		border-radius: 3px;
		background: var(--surface-2);
	}
	.day.on {
		background: var(--accent);
	}
	.day.future {
		visibility: hidden;
	}
	.small {
		font-size: 0.85rem;
		margin-top: 0.5rem;
	}
	.years {
		list-style: none;
		padding: 0;
		margin: 0;
		display: grid;
		gap: 0.4rem;
	}
	.years li {
		display: grid;
		grid-template-columns: 3.5rem 1fr 3rem;
		align-items: center;
		gap: 0.75rem;
	}
	.ybar {
		height: 12px;
		border-radius: 3px;
		background: var(--accent);
		min-width: 2px;
	}
</style>
