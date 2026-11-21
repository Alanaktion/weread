import type { Book } from './api.ts';

export function seriesNumber(b: Book): string {
	const i = b.series?.index;
	if (i == null) return '';
	return Number.isInteger(i) ? `#${i}` : `#${i.toFixed(1)}`;
}

/** Whole-number positions missing from a series, e.g. [3] for books 1, 2, 4. */
export function seriesGaps(books: Book[]): number[] {
	const have = new Set(books.map((b) => b.series?.index).filter((i): i is number => i != null && Number.isInteger(i)));
	if (!have.size) return [];
	const maxIdx = Math.max(...have);
	if (maxIdx > 500) return [];
	const gaps: number[] = [];
	for (let i = 1; i <= maxIdx; i++) if (!have.has(i)) gaps.push(i);
	return gaps;
}

/** First book in reading order that isn't finished. */
export const nextUnfinished = (books: Book[]) => books.find((b) => b.progress?.status !== 'finished');
