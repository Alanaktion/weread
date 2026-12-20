export interface Ref {
	id: number;
	name: string;
}
export interface Progress {
	fileId?: number;
	locator: string;
	percent: number;
	status: 'unread' | 'reading' | 'finished' | 'abandoned';
	startedAt?: string;
	finishedAt?: string;
	updatedAt: string;
	device?: string;
}
export interface BookFile {
	id: number;
	format: string;
	path: string;
	size: number;
	part?: number; // order within a combined book
	pages?: number; // comics
}
export interface Tag {
	id: number;
	name: string;
	origin: 'user' | 'source';
}
export interface Book {
	id: number;
	title: string;
	subtitle?: string;
	authors: Ref[];
	series?: Ref & { index?: number };
	hasCover: boolean;
	addedAt: string;
	updatedAt: string;
	missing?: boolean;
	progress?: Progress;
	favorite: boolean;
	/** Estimated length in words. */
	words?: number;
	/** Largest file, in bytes. */
	fileSize?: number;
	/** Comics: number of pages. */
	pages?: number;
	/** Library (source) id. */
	library: number;
	/** A comic whose files are its chapters, in order (detail only). */
	chapters?: boolean;
	lists?: Ref[];
	description?: string;
	language?: string;
	publisher?: string;
	publishedAt?: string;
	isbn?: string;
	tags?: Tag[];
	files?: BookFile[];
}
export interface ReadingList {
	id: number;
	name: string;
	description: string;
	count: number;
	unread: number;
	preview: number[];
	/** Smart lists: saved library filters as a URL query string. */
	query?: string;
	createdAt: string;
	updatedAt: string;
}
export interface Facet {
	id: number;
	name: string;
	sortName?: string;
	count: number;
	coverBookId?: number;
	detail?: string;
}
export interface FacetQuery {
	q?: string;
	letter?: string;
	sort?: 'name' | 'count';
	limit?: number;
	offset?: number;
}
export type FacetKind = 'authors' | 'series' | 'tags';

export interface Home {
	continue: Book[];
	upNext: { book: Book; reason: string; href?: string }[];
	recent: Book[];
	favorites: Book[];
	rediscover: Book[];
}
export interface FacetCount {
	value: string;
	label?: string;
	count: number;
}
export interface ViewFacets {
	formats: FacetCount[];
	languages: FacetCount[];
	tags: FacetCount[];
	selectedTags: FacetCount[];
	length: FacetCount[];
	size: FacetCount[];
	missing: FacetCount[];
	capped: boolean;
}
export interface PeriodCount {
	period: string;
	count: number;
}
export interface ReadingStats {
	finishedThisYear: number;
	finishedThisMonth: number;
	finishedTotal: number;
	reading: number;
	daysRead: number;
	currentStreak: number;
	longestStreak: number;
	perYear: PeriodCount[];
	perMonth: PeriodCount[];
	days: string[];
}
/** Book metadata as a file (or the user) states it. */
export interface Metadata {
	title?: string;
	subtitle?: string;
	authors?: string[];
	series?: string;
	seriesIndex?: number;
	language?: string;
	publisher?: string;
	published?: string;
	isbn?: string;
	description?: string;
}
export interface BookDetails {
	/** What the file says, after folder rules and the file-name fallback. */
	file: Metadata;
	/** The user's edits; a missing key means "use the file". */
	override: Metadata;
	effective: Metadata;
	path: string;
}
/** Edits: a value sets a field, null clears the edit. */
export type MetadataChanges = { [K in keyof Metadata]?: Metadata[K] | null };

export interface Rule {
	id: number;
	/** Limits the rule to one library; absent for every library. */
	library?: number;
	folder: string;
	pattern: string;
	mode: 'fill' | 'replace';
	set?: { author?: string; series?: string; language?: string; publisher?: string };
	tags?: string[];
	enabled: boolean;
	position: number;
}
export type RuleInput = Omit<Rule, 'id' | 'position'> & { id?: number };
export interface RebuildStatus {
	running: boolean;
	done: number;
	total: number;
	error?: string;
}
export interface CombinePart {
	bookId: number;
	fileId: number;
	title: string;
	path: string;
	words: number;
	size: number;
}
export interface CombinePlan {
	parts: CombinePart[];
	title: string;
	authors: string[];
	skipped: string[];
	combined: number;
}
export interface RulePreview {
	inFolder: number;
	matched: number;
	samples: { path: string; before: Metadata; after: Metadata }[];
	missed: string[];
}
export interface Folder {
	path: string;
	name: string;
	books: number;
	loose: number;
}

export type LibraryType = 'books' | 'comics' | 'manga';
export interface Library {
	id: number;
	name: string;
	/** Where the name comes from: the type (default), the web app, or the server configuration. */
	nameSource: 'default' | 'custom' | 'config';
	path: string;
	type: LibraryType;
	books: number;
	lastScanAt?: string;
}
export type LayoutMode = 'auto' | 'chapters' | 'books' | 'ignore';
export interface FolderLayout {
	/** Set on this folder; '' for none. */
	mode: LayoutMode | '';
	effective: LayoutMode;
	/** Folder the effective mode comes from. */
	from: string;
	/** No folder sets it: the library type decides. */
	default: boolean;
	type: LibraryType;
}
export interface ComicChapter {
	fileId: number;
	title: string;
	format: string;
	pages: number;
	start: number;
}
export interface Comic {
	bookId: number;
	pages: number;
	direction: 'ltr' | 'rtl';
	chapters: ComicChapter[];
}

export interface Jump {
	letter: string;
	offset: number;
	count: number;
}

export interface Stats {
	books: number;
	authors: number;
	series: number;
	sources: number;
	favorites: number;
	lists: number;
}
export interface ScanStatus {
	running: boolean;
	startedAt?: string;
	endedAt?: string;
	seen: number;
	added: number;
	updated: number;
	missing: number;
	error?: string;
}

export interface User {
	id: number;
	username: string;
	admin: boolean;
	/** Every library, including ones added later. */
	allLibraries: boolean;
	/** Library ids, when allLibraries is false. */
	libraries: number[];
	hasPassword: boolean;
	createdAt: string;
	lastSeenAt?: string;
}
export interface Me extends User {
	/** How this browser is signed in: a session, a reverse proxy, or sign-in turned off. */
	via: 'session' | 'proxy' | 'basic' | 'off';
}
export interface UserInput {
	username?: string;
	password?: string;
	admin?: boolean;
	allLibraries?: boolean;
	libraries?: number[];
}

export class ApiError extends Error {
	constructor(
		public status: number,
		message: string
	) {
		super(message);
	}
}

async function request<T>(method: string, url: string, body?: unknown, init?: RequestInit): Promise<T> {
	const res = await fetch(url, {
		method,
		headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
		body: body !== undefined ? JSON.stringify(body) : undefined,
		...init
	});
	if (res.status === 401 && !url.startsWith('/api/auth') && typeof location !== 'undefined' && location.pathname !== '/login') {
		// Signed out (session expired, password changed elsewhere...).
		location.assign('/login?next=' + encodeURIComponent(location.pathname + location.search));
	}
	if (!res.ok) {
		let msg = res.statusText;
		try {
			msg = (await res.json()).error ?? msg;
		} catch {
			/* not JSON */
		}
		throw new ApiError(res.status, msg);
	}
	if (res.status === 204) return undefined as T;
	return res.json();
}

export interface BulkAction {
	bookIds: number[];
	action: 'favorite' | 'unfavorite' | 'addToList' | 'tag' | 'untag' | 'status';
	listId?: number;
	tag?: string;
	status?: Progress['status'];
}

export interface ListQuery {
	q?: string;
	sort?: string;
	status?: string;
	author?: number | string;
	series?: number | string;
	tag?: number | string;
	list?: number | string;
	favorite?: 1;
	format?: string;
	lang?: string;
	/** Length range in words, e.g. "40k-100k" or ">200k". */
	words?: string;
	/** File size range, e.g. "1mb-5mb" or "<1mb". */
	size?: string;
	/** Comma-separated: author, series, tags, cover, language, metadata. */
	missing?: string;
	/** Books with a file under this folder (relative to the library root). */
	folder?: string;
	/** Books in one library. */
	library?: number | string;
	limit?: number;
	offset?: number;
	/** Ask for the total count (skipped by default; it's the slow part on huge libraries). */
	total?: 1;
}

export type ViewQuery = Omit<ListQuery, 'limit' | 'offset' | 'total'>;

export function toParams(query: Record<string, unknown>) {
	const p = new URLSearchParams();
	for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== '' && v !== null) p.set(k, String(v));
	return p;
}

export const api = {
	auth: () => request<{ user: Me | null; setup: boolean }>('GET', '/api/auth'),
	login: (username: string, password: string) => request<{ user: Me }>('POST', '/api/auth/login', { username, password }),
	setup: (username: string, password: string) => request<{ user: Me }>('POST', '/api/auth/setup', { username, password }),
	logout: () => request<{ ok: boolean }>('POST', '/api/auth/logout'),
	changePassword: (current: string, password: string) => request<Me>('PUT', '/api/me/password', { current, password }),
	signOutOthers: () => request<{ signedOut: number }>('POST', '/api/me/sign-out-others'),
	users: () => request<{ users: User[] }>('GET', '/api/users').then((r) => r.users),
	createUser: (u: UserInput) => request<User>('POST', '/api/users', u),
	updateUser: (id: number, u: UserInput) => request<User>('PATCH', `/api/users/${id}`, u),
	deleteUser: (id: number) => request<void>('DELETE', `/api/users/${id}`),
	stats: () => request<Stats>('GET', '/api/stats'),
	home: () => request<Home>('GET', '/api/home'),
	suggest: (q: string, signal?: AbortSignal) =>
		request<{ books: Book[]; authors: Facet[]; series: Facet[]; tags: Facet[] }>('GET', '/api/suggest?q=' + encodeURIComponent(q), undefined, {
			signal
		}),
	books: (query: ListQuery = {}) => request<{ books: Book[]; total: number }>('GET', '/api/books?' + toParams({ ...query })),
	book: (id: number | string) => request<Book>('GET', `/api/books/${id}`),
	similar: (id: number | string) => request<{ books: Book[] }>('GET', `/api/books/${id}/similar`).then((r) => r.books),
	jump: (query: ViewQuery) => request<{ letters: Jump[] }>('GET', '/api/books/jump?' + toParams({ ...query })).then((r) => r.letters),
	viewFacets: (query: ViewQuery) => request<ViewFacets>('GET', '/api/books/facets?' + toParams({ ...query })),
	details: (id: number | string) => request<BookDetails>('GET', `/api/books/${id}/details`),
	saveDetails: (id: number | string, changes: MetadataChanges) => request<BookDetails>('PUT', `/api/books/${id}/details`, changes),
	editBooks: (bookIds: number[], changes: MetadataChanges, numberSeries = false) =>
		request<{ changed: number }>('POST', '/api/books/edit', { bookIds, changes, numberSeries }),
	rules: () => request<{ rules: Rule[] }>('GET', '/api/rules').then((r) => r.rules),
	saveRule: (r: RuleInput) =>
		request<{ rule: Rule; rebuilt: number }>(r.id ? 'PUT' : 'POST', r.id ? `/api/rules/${r.id}` : '/api/rules', r),
	planCombine: (q: { bookIds?: number[]; folder?: string; library?: number }) => request<CombinePlan>('POST', '/api/books/combine/plan', q),
	combine: (c: { bookIds: number[]; fileIds: number[]; title: string; authors: string[] }) =>
		request<{ bookId: number }>('POST', '/api/books/combine', c),
	reorderParts: (bookId: number, fileIds: number[]) => request<{ ok: boolean }>('PUT', `/api/books/${bookId}/parts`, { fileIds }),
	splitBook: (bookId: number, fileIds: number[] = []) =>
		request<{ bookIds: number[] }>('POST', `/api/books/${bookId}/split`, { fileIds }),
	ruleStatus: () => request<RebuildStatus>('GET', '/api/rules/status'),
	deleteRule: (id: number) => request<{ rebuilt: number }>('DELETE', `/api/rules/${id}`),
	moveRule: (id: number, position: number) => request<{ rebuilt: number }>('PUT', `/api/rules/${id}/position`, { position }),
	previewRule: (r: RuleInput, signal?: AbortSignal) => request<RulePreview>('POST', '/api/rules/preview', r, { signal }),
	folders: (path = '', library = 0) =>
		request<{ path: string; folders: Folder[]; loose: number }>(
			'GET',
			'/api/folders?' + toParams({ path, library: library || undefined })
		),
	libraries: () => request<{ libraries: Library[] }>('GET', '/api/libraries').then((r) => r.libraries),
	updateLibrary: (id: number, changes: { name?: string; type?: LibraryType }) =>
		request<{ rescan: boolean }>('PATCH', `/api/libraries/${id}`, changes),
	layout: (library: number, folder: string) =>
		request<FolderLayout>('GET', `/api/libraries/${library}/layout?folder=` + encodeURIComponent(folder)),
	setLayout: (library: number, folder: string, mode: LayoutMode | '') =>
		request<FolderLayout>('PUT', `/api/libraries/${library}/layout`, { folder, mode }),
	comic: (id: number | string) => request<Comic>('GET', `/api/books/${id}/comic`),
	readingStats: () => request<ReadingStats>('GET', '/api/stats/reading'),
	saveProgress: (
		id: number | string,
		update: Partial<Pick<Progress, 'fileId' | 'locator' | 'percent' | 'status'>> & { device?: string },
		keepalive = false
	) => request<Progress>('PUT', `/api/books/${id}/progress`, update, { keepalive }),
	setFavorite: (id: number, on: boolean) =>
		request<{ favorite: boolean }>(on ? 'PUT' : 'DELETE', `/api/books/${id}/favorite`),
	lists: () => request<{ lists: ReadingList[] }>('GET', '/api/lists').then((r) => r.lists),
	list: (id: number | string) => request<ReadingList>('GET', `/api/lists/${id}`),
	createList: (name: string, description = '', query = '') =>
		request<ReadingList>('POST', '/api/lists', { name, description, query: query || undefined }),
	updateList: (id: number, changes: { name?: string; description?: string }) =>
		request<ReadingList>('PATCH', `/api/lists/${id}`, changes),
	deleteList: (id: number) => request<void>('DELETE', `/api/lists/${id}`),
	addToList: (id: number, bookId: number) => request<void>('POST', `/api/lists/${id}/books`, { bookId }),
	removeFromList: (id: number, bookId: number) => request<void>('DELETE', `/api/lists/${id}/books/${bookId}`),
	moveInList: (id: number, bookId: number, position: number) =>
		request<void>('PUT', `/api/lists/${id}/books/${bookId}/position`, { position }),
	facets(kind: FacetKind, query: FacetQuery = {}) {
		const p = new URLSearchParams();
		for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== '') p.set(k, String(v));
		return request<Record<string, unknown> & { total: number }>('GET', `/api/${kind}?` + p).then((r) => ({
			items: r[kind] as Facet[],
			total: r.total
		}));
	},
	addTag: (id: number, name: string) => request<Tag>('POST', `/api/books/${id}/tags`, { name }),
	removeTag: (id: number, tagId: number) => request<void>('DELETE', `/api/books/${id}/tags/${tagId}`),
	bulk: (action: BulkAction) => request<{ changed: number }>('POST', '/api/books/bulk', action),
	facet: (kind: FacetKind, id: number | string) => request<Facet>('GET', `/api/${kind}/${id}`),
	scanStatus: () => request<ScanStatus>('GET', '/api/scan'),
	startScan: () => request<ScanStatus>('POST', '/api/scan')
};

// Covers come in a few widths (200, 400, 800), scaled and cached by the
// server on first use; leave out w for the original.
export const coverUrl = (b: Pick<Book, 'id' | 'updatedAt'>, w = 0) =>
	`/api/books/${b.id}/cover?v=${encodeURIComponent(b.updatedAt)}${w ? `&w=${w}` : ''}`;
export const coverSrcset = (b: Pick<Book, 'id' | 'updatedAt'>) =>
	[200, 400, 800].map((w) => `${coverUrl(b, w)} ${w}w`).join(', ');
export const readUrl = (bookId: number, fileId: number) => `/api/books/${bookId}/files/${fileId}/read`;
export const downloadUrl = (bookId: number, fileId: number) =>
	`/api/books/${bookId}/files/${fileId}?download`;

export const pageUrl = (b: Pick<Book, 'id' | 'updatedAt'>, n: number) =>
	`/api/books/${b.id}/pages/${n}?v=${encodeURIComponent(b.updatedAt)}`;

/** Comics are read with the page-by-page comic reader. */
export const comicFormats = new Set(['cbz', 'cbr', 'imgdir']);
export const isComic = (b: Pick<Book, 'files'>) => comicFormats.has(b.files?.[0]?.format ?? '');

export const bookCoverUrl = (id: number, w = 200) => `/api/books/${id}/cover?w=${w}`;

/** Fetch every book matching a query (for bounded sets like one author or series). */
export async function allBooks(query: ListQuery, max = 2000): Promise<Book[]> {
	const out: Book[] = [];
	for (let offset = 0; offset < max; offset += 500) {
		const res = await api.books({ ...query, limit: 500, offset });
		out.push(...res.books);
		if (res.books.length < 500) break;
	}
	return out;
}

export const authorNames = (b: Book) => b.authors.map((a) => a.name).join(', ');

/** A stable per-browser id, stored with progress so a later sync can tell devices apart. */
export function deviceId(): string {
	try {
		let id = localStorage.getItem('weread.device');
		if (!id) {
			id = 'web-' + Math.random().toString(36).slice(2, 10);
			localStorage.setItem('weread.device', id);
		}
		return id;
	} catch {
		return 'web';
	}
}

export function formatBytes(n: number) {
	if (n < 1024) return `${n} B`;
	if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
	return `${(n / 1024 / 1024).toFixed(1)} MB`;
}
