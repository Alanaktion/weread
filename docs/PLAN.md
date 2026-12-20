# WeRead — Plan

A simple self-hosted e-reader: point it at a directory of ebooks (and/or a Calibre library), then browse, search, tag, read in the browser, and keep progress, favorites and reading lists on your own server.

Status: **agreed 2026-11-20**. Decisions are recorded in section 8.

## 1. Goals and non-goals

**Goals**
- Read EPUB, MOBI/AZW3 (KF8), FB2, CBZ/CBR comics and PDF in any modern browser, including phones.
- Index a books directory on disk; optionally read an existing Calibre library (`metadata.db`) read-only.
- Search (title, author, series, tags, description), tags, favorites, reading lists, per-book reading progress that syncs across devices.
- Easy to self-host: one container or binary, SQLite, no external services.

**Non-goals (for v1)**
- Editing/converting ebook files or writing back to Calibre.
- DRM'd files. Store-style metadata scraping (maybe later).
- Being a full library manager like Calibre. We read the library; Calibre stays the editor.

## 2. Prior art (what to borrow, what to avoid)

| Project | Notes |
|---|---|
| Calibre-Web | Reads Calibre `metadata.db` directly; proves the read-only Calibre approach. Reader is old epub.js. |
| Kavita / Komga | Strong at comics/manga and series; directory-scan model with watcher. Good reference for scanning + progress UX. |
| Booklore / Grimmory | Newer self-hosted library using **foliate-js** as its reader, a good signal for the renderer choice. |
| Readest | Desktop/web reader built on foliate-js; reference for reader UI features (themes, fonts, annotations). |

We are not trying to beat these on breadth. The niche is "small, fast, personal": a directory or Calibre library in, a clean reader out.

## 3. Rendering front-ends (research summary)

| Library | Formats | Health | Verdict |
|---|---|---|---|
| **[foliate-js](https://github.com/johnfactotum/foliate-js)** (MIT) | EPUB, MOBI/AZW3, FB2, CBZ, PDF (via pdf.js) | Actively maintained; powers Foliate, Readest, Booklore | **Recommended primary renderer.** Pure ES modules, no build step, paginated + scrolled layouts, CFI locations, TOC, search, annotations overlay. Caveat: no stable/semver API, so vendor it at a pinned commit behind a thin wrapper. |
| [Readium ts-toolkit](https://github.com/readium/ts-toolkit) (`@readium/navigator-web`) | EPUB (reflow + FXL), audiobooks | Active (EDRLab), standards-driven | Best-in-class EPUB fidelity and accessibility, but EPUB only, and it expects a server-side Readium Web Publication Manifest (e.g. go-toolkit). Keep as a fallback option if foliate-js EPUB rendering disappoints. |
| [epub.js](https://github.com/futurepress/epub.js) | EPUB | Effectively unmaintained (last release years ago, many open issues) | Avoid. |
| [pdf.js](https://github.com/mozilla/pdf.js) | PDF | Very active (Mozilla) | Use directly for PDFs (foliate-js's PDF support is a thin, experimental wrapper over pdf.js). Its prebuilt viewer is a quick v1; a custom page view later if needed. |
| Comics (CBZ/CBR/CB7) | Image archives | n/a | CBZ via foliate-js or a trivial custom image pager. **Server-side page extraction** is simpler and lighter on phones: `GET /books/:id/pages/:n` streams one image out of the archive. CBR (RAR) needs server-side extraction anyway, since there is no good browser unrar. |

**Decision:** one `<Reader>` component that picks a backend by format:
- EPUB, MOBI/AZW3, FB2 → foliate-js
- PDF → pdf.js
- CBZ/CBR/CB7 → own image pager fed by the server page endpoint

All three report progress through the same interface: `{ locator, percent }`, where `locator` is an EPUB CFI, a PDF page, or a comic page.

## 4. Backend

### 4.1 Responsibilities
1. **Library sources**: one or more roots, each either `directory` or `calibre`.
2. **Scanner**: walk roots, detect formats by extension + magic bytes, extract metadata and a cover, upsert into the DB. Incremental (mtime + size; hash only on change). Optional filesystem watcher plus a periodic rescan.
3. **Metadata extraction** (directory sources): EPUB OPF (title, creators, series via `calibre:series`/`belongs-to-collection`, subjects, description, identifiers, cover); MOBI/AZW3 EXTH headers; FB2 `<title-info>`; PDF info dict; CBZ `ComicInfo.xml`, else filename. Fallback: parse `Author - Title (Series #n)` from the path.
4. **Calibre source**: open `metadata.db` **read-only** (`mode=ro`, `immutable` off so Calibre can keep writing). Map `books`, `authors`/`books_authors_link`, `series`, `tags`/`books_tags_link`, `comments`, `identifiers`, `languages`, `publishers`, `ratings`, and `data` (one row per format file at `<library>/<books.path>/<data.name>.<ext>`). Cover is `<books.path>/cover.jpg`. Re-sync when the db file's mtime changes. Calibre tags import as read-only "source tags"; WeRead's own tags live in our DB.
5. **File serving**: stream book files with HTTP Range support (pdf.js and large EPUBs benefit). Cover thumbnails generated once and cached on disk.
6. **API**: JSON over HTTP for the SPA. Also expose **OPDS 1.2** (and later OPDS 2.0) so KOReader and other apps can browse the library for little extra effort.
7. **Auth**: see open decision 2.

### 4.2 Proposed API (v1 sketch)
```
GET    /api/books?q=&tag=&author=&series=&list=&favorite=&status=&sort=&cursor=
GET    /api/books/:id                 metadata + formats + my progress
GET    /api/books/:id/file/:formatId  raw file (Range)
GET    /api/books/:id/cover?size=     cached thumbnail
GET    /api/books/:id/pages/:n        comic page image
PUT    /api/books/:id/progress        { formatId, locator, percent, device }
PUT    /api/books/:id/favorite        / DELETE
POST   /api/books/:id/tags            { name } / DELETE /api/books/:id/tags/:tagId
GET    /api/authors | /api/series | /api/tags
CRUD   /api/lists, POST /api/lists/:id/books, DELETE /api/lists/:id/books/:bookId,
       PUT /api/lists/:id/books/:bookId/position   (done)
GET    /api/books?favorite=1 | ?list=:id            (done)
POST   /api/admin/scan                trigger rescan; GET status
GET    /opds/...                      OPDS catalog
```

## 4.3 Large libraries (100K+ books)

- **Streaming scan.** The walker reads one folder at a time and hands its books to a pool of metadata workers; a single writer commits in batches (250 books or 0.5 s). New books show up in the UI while the scan runs; the library view refreshes every 2 s during a scan.
- **Cheap change detection.** Unchanged files are skipped by size + mtime against an in-memory snapshot. New or changed files get a fingerprint (size + SHA-256 of the first and last 64 KiB, at most 128 KiB read) used to follow moves/renames. No full-file hashing.
- **No cover pipeline.** The scanner only records where an embedded cover lives (zip entry, FB2 binary id, MOBI record). `GET /api/books/:id/cover` streams it straight from the book file with long-lived cache headers. Books without a cover get an SVG generated in the browser.
- **Indexed sorts and two-step paging.** Sort keys (`sort_title`, `author_sort`, `series_sort`, `added_at`) are denormalized onto `book` with partial indexes; a page query first walks the index for ids, then loads details for just that page. Totals are only counted on the first page.
- **Separate read and write connections** (WAL), so browsing never waits on a scan's write batch.
- **Virtualized grid.** The web app renders only the rows near the viewport and fetches pages by offset, so the scrollbar spans the whole library.

Measured on a synthetic 100K-book library (4 vCPU cloud VM, small files): first scan ~75 s, no-change rescan ~3 s, any page at any depth < 40 ms, ~190 MB RSS.

## 5. Data model (SQLite)

```
library_source(id, kind['directory'|'calibre'], path, name, enabled, last_scan_at)

book(id, source_id, source_key,          -- calibre book id or relative dir path
     title, sort_title, subtitle, description, language, publisher,
     published_at, isbn, page_count, cover_path,
     series_id, series_index, added_at, updated_at, missing_at)
book_file(id, book_id, format['epub'|'mobi'|'azw3'|'fb2'|'cbz'|'cbr'|'cb7'|'pdf'],
          path, size, mtime, hash)

author(id, name, sort_name)       book_author(book_id, author_id, role, position)
series(id, name, sort_name)
tag(id, name, origin['user'|'source'])   book_tag(book_id, tag_id, user_id NULL)

user(id, username, password_hash, is_admin, created_at)        -- even if single-user
progress(user_id, book_id, book_file_id, locator, percent,
         status['unread'|'reading'|'finished'|'abandoned'],
         started_at, finished_at, updated_at, device)
favorite(user_id, book_id, created_at)
reading_list(id, user_id, name, description, created_at)
reading_list_item(list_id, book_id, position, added_at)

-- later
bookmark / annotation(id, user_id, book_id, locator, text, note, color, created_at)

book_fts  -- FTS5 virtual table over title, subtitle, authors, series, tags, description
```

Notes
- `missing_at` lets books disappear softly when files move, so progress and lists survive a rename and get re-linked by hash or identifier on the next scan.
- Progress is last-write-wins per (user, book) with `updated_at`; the client sends progress debounced (~5s) and on `visibilitychange`.
- Search is SQLite FTS5 with prefix matching, plus structured filters. No external search engine needed for libraries in the tens of thousands.

## 6. Recommended stack

**Default proposal (pending decision 1):**
- **Backend: Go.** Single static binary with the SPA embedded, low memory, great concurrency for scanning, trivial Docker image. SQLite via `modernc.org/sqlite` (no cgo) with FTS5. Archive reading via stdlib `archive/zip` + a RAR reader for CBR.
- **Frontend: TypeScript + Vite + Svelte (SvelteKit in SPA mode)**, or React if preferred. Small bundle, good on phones. PWA manifest + service worker so the shell loads offline and recently opened books can be cached.
- **Reader libs:** foliate-js (vendored, pinned), pdf.js (npm).
- **Packaging:** Dockerfile + `docker-compose.yml` mounting `/books` (read-only) and `/data` (DB, cover cache).

**Alternative:** TypeScript end to end (Node 22 or Bun, Hono/Fastify, `better-sqlite3`). Shares types and the EPUB/OPF parsing code between server and client and is quicker to iterate on, at the cost of a heavier runtime than a Go binary.

## 7. Milestones

Progress: **M0 and M1 done**, plus MOBI/AZW3/FB2 reading from M2, large-library scaling (4.3), and favorites + reading lists from M3 (2026-11-20). Discovery work is planned in section 7a. Comics (CBZ, CBR, image folders) and several typed libraries shipped 2026-11-21 (section 7c).

**M0: Skeleton (small)**
Repo layout (`server/`, `web/`), config file + env vars, SQLite migrations, Dockerfile, CI (lint, test, build).

**M1: Directory library + reading EPUB**
Directory scanner with EPUB metadata + covers, library grid with search/sort, book detail page, foliate-js reader for EPUB, progress saved and restored. *First usable version.*

**M2: All formats**
MOBI/AZW3/FB2 through foliate-js, PDF through pdf.js, comics through the server page endpoint (CBZ, then CBR/CB7). Reader settings: theme (light/sepia/dark), font, size, margins, paginated vs scrolled.

**M3: Organizing**
Tags, favorites, reading lists (ordered), reading status filters (reading / finished / unread), "Continue reading" shelf, authors and series pages.

**M4: Calibre source**
Read-only `metadata.db` import, live re-sync on change, Calibre tags as source tags, mixed directory + Calibre libraries.

**M5: Users and sync** *(done 2026-12-20, section 7d)*
Auth (local accounts; optional reverse-proxy header auth), per-user progress/lists/favorites, OPDS catalog, optional KOReader progress sync endpoint (kosync-compatible).

**M6: Polish (as wanted)**
Bookmarks and highlights, offline reading via service worker, file watcher, metadata edits stored as WeRead overrides (never written to files or Calibre), stats (time read, books per year).

## 7a. Navigation and discovery plan

Goal: with 100 books or 100,000, you should always be two taps from "what do I read next?" and a few keystrokes from any specific book. Everything below is built on indexed queries and the existing virtualized grid, so it holds up at scale.

**Where things live (navigation model)**

| Place | Purpose |
|---|---|
| **Home** (Library tab, no filters) | Shelves for picking something now (see below), then the full library grid. |
| **Library grid** | The whole collection with search, sort and filter chips. Every filter is in the URL, so any view can be bookmarked or shared. |
| **Favorites** | Hearted books, newest first. *(done)* |
| **Lists** | Hand-ordered reading lists with "Read next". *(done)* |
| **Browse** *(authors, series, tags done)* | Index pages for Authors, Series, Tags/Genres, Languages, Publishers, Formats; each entry shows a count and a cover strip and opens a filtered grid. |
| **Book page** | Detail plus jumping-off points: series position, more by the author, similar books, lists it's in. |

**Home shelves** (horizontal rows, each with "See all" into a filtered grid; hidden when empty)

1. Continue reading *(done)*
2. Up next: the first unfinished book of each recently touched list, and the next unread book in any series you've started (`series_index` + progress)
3. Recently added (`added_at` index)
4. Favorites you haven't finished
5. Rediscover: a few random unread books, reshuffled daily (random pick by rowid range, cheap at any size) *(done)*
6. From your top tags/authors: unread books sharing tags or authors with what you've finished recently

**Finding a specific book (search)**

- Search-as-you-type dropdown that groups matches into Books, Authors and Series (separate small FTS/prefix queries), with keyboard navigation; Enter goes to full results.
- Field filters typed in the box: `author:le guin`, `series:dune`, `tag:fantasy`, `lang:de`, `format:epub`, `is:unread|reading|finished|favorite`. Parsed client-side into the existing query parameters.
- Facet chips above results (status, format, language, top tags), with counts computed only for the current result set and capped for speed.
- Typo tolerance later, if needed, via an FTS5 trigram index on titles/authors.

**Browsing and discovery**

- Author pages: header with book count, series grouped together and in reading order, then standalone books.
- Series pages: books in `series_index` order with read/unread state and gaps noted ("book 3 missing").
- Tag cloud / genre index from source tags (EPUB subjects, FB2 genres), plus user tags once tag editing ships. Large tag sets get an A-Z index with counts.
- "Similar books" on the book page: rank by shared tags, same author/series, then FTS similarity on description keywords. Computed on demand for one book, not precomputed.
- A-Z jump bar on the library grid when sorted by title or author (jumps the virtual scroll to the first matching offset via a `COUNT(*) WHERE sort_key < ?` query).
- Reading stats page later (books per year, finished this month, streaks), which doubles as a history browser.

**Organizing (remaining M3 work)**

- User tags: add/remove on the book page and in bulk; tags filter like source tags.
- Multi-select in the grid (long-press or checkbox mode) for bulk add-to-list, favorite, tag, mark finished.
- Smart lists later: saved searches (a query string stored as a list) that update automatically.

**Suggested order**

All six steps shipped (2026-11-21):

1. Browse pages for authors and series, plus series navigation on the book page *(done)*
2. Home shelves 2-4 *(done)*
3. Search dropdown and field filters *(done)*
4. User tags and multi-select *(done)*
5. Similar books, Rediscover, A-Z jump bar *(done)*
6. Facets, smart lists, stats *(done)*

Still open from this section: shelf 6 (from your top tags/authors), Languages/Publishers/Formats index pages under Browse, "book 3 missing" gaps on series pages, and typo-tolerant search.

## 7b. Organizing books without metadata (done 2026-11-21)

Loose files with little or no metadata are fixed up inside WeRead. Every change is stored as a layer in the database; files and Calibre are never written.

- **Layers.** A book's details are resolved as: what the file says (`book_meta`), then folder rules in order, then the file-name fallback, then your own edits (`book_override`). The book row holds the result and is rebuilt when any layer changes.
- **Edits.** Per-book "Edit details" with the file's value shown for each field and "Use file" to undo; bulk edit of authors, series (with numbering in selection order), language and publisher. "Needs attention" filters find books with no author, series, tags or cover, or a title guessed from the file name.
- **Folder rules** (Organize page). Browse the library by folder; patterns like `{author}/**` or `**/{series}/{index} - {title}` turn paths into details, or a rule sets the same author/series/language/tags for a folder. Rules fill in or replace, preview live against the folder's books, and are reapplied in the background (500-book batches) with progress shown.
- **Combined books.** Plain-text chapters saved as separate files become one book: the combined book owns the files (`book_file.part` gives the order) and the reader gets one EPUB with a chapter per file. Combine from a selection or a whole folder, reorder, split off one part, or split back entirely. Rescans keep parts with their book, update totals when a part changes and follow moved parts.

Later: combining other formats (EPUB parts). Comic folders as chapters shipped separately (section 7c).

## 7c. Comics and several libraries (done 2026-11-21)

**Libraries.** `WEREAD_LIBRARY` / `-library` takes several folders, each optionally typed: `/books:comics=/comics:manga=/manga`. A library's type is `books`, `comics` or `manga` (`library_source.type`); untyped folders are guessed from their name and can be changed under Organize. The type only sets defaults: any library can hold any format. The library grid gets a tab per library (`?library=<id>`, also usable in smart lists), and Organize browses one library at a time. Folder rules can be limited to one library (`path_rule.source_id`, NULL = every library).

**Named libraries (2026-12-20).** Each folder is its own library, so several libraries can share a type ("Books" and "Books 2", two manga collections) and stay separate. A library is named after its type by default, numbered in library order and skipping names that are taken; a default name follows type changes. Names can come from the configuration (`Light novels=/ln`, `Old scans (comics)=/scans`; a name with "manga"/"comic"/"book" in it also sets the type) or from Organize. `library_source.name_custom`: 0 default, 1 renamed in the web app, 2 configuration (re-applied on every start; dropping it from the configuration returns to the default). Rows from before this were migrated by treating names other than the old folder-based default as renamed. Names are unique among enabled libraries. A library spanning several folders is not supported yet.

**Formats.** CBZ (zip), CBR (rar, via `nwaples/rardecode/v2`, pure Go) and folders of images (`book_file.format = 'imgdir'`, the path is the folder). Pages are image entries in natural name order; `__MACOSX` and hidden files are skipped. `ComicInfo.xml` gives title, series and number, writer/penciller, summary, year, publisher, language, genres/tags, and `Manga=YesAndRightToLeft`. The first page is the cover, through the same on-demand thumbnail cache as other covers.

**Grouping (the scanner).** The walker works bottom-up: a folder of images is offered to its parent, which decides by the comic layout in effect there (`folder_layout`, nearest setting on the folder or above wins):

| Mode | Folders of images | CBZ/CBR files |
|---|---|---|
| auto, comics/manga library (default) | chapters of the folder holding them: `{title}/{chapter}/{page}` | books |
| auto, book library (default) | skipped | books |
| chapters | chapters of the folder holding them | chapters of the folder holding them |
| books | each is a book | books |
| ignore | skipped | books |

A folder that holds chapters is one book keyed by the folder (`source_key` = `path/`), and its own loose images (a cover, say) become its first chapter. Image folders directly under the library root are books. Setting `books` or `chapters` on an image folder itself always makes it a book. Changing a layout in Organize saves it and queues a rescan; regrouped books are new books, the old ones are marked missing and let go of their files, and switching back restores the old book with its progress.

**Change detection** for folders of images uses the folder's mtime plus its page count, so rescans never stat individual pages; folders are fingerprinted by their page names to follow moves. (A page replaced in place under the same name isn't noticed until the folder changes.)

**Reading.** `GET /api/books/:id/comic` returns chapters with page counts and offsets and the reading direction (manga library, or ComicInfo); `GET /api/books/:id/pages/:n` streams page *n* of the whole book out of the archive or folder, with recent page lists cached in memory. The web reader (`/comic/:id`; `/read/:id` forwards there) has pages or a scrolling strip (one chapter at a time), spreads, direction override, fit page/width, preloading of the next pages. Progress is stored as `page:N` with percent, so OPDS/KOReader sync later can map it to page numbers.

Later: CB7, a page thumbnail strip in the reader, per-book direction override stored on the server, double-page detection (wide scans shown alone in spreads), and keeping progress when a comic is regrouped.

## 7d. Users, roles and sync (M5, done 2026-12-20)

**Accounts.** `user` gains `all_libraries` and `sync_key_hash`; passwords are bcrypt. On a new (or upgraded) server nobody has a password, so the web app asks the first visitor to create the admin: that reuses user 1, which owns all progress from the single-user days. `WEREAD_AUTH=none` keeps the old no-login behaviour (every request is the first admin). Optional reverse-proxy sign-in: `WEREAD_AUTH_HEADER=Remote-User`, believed only from `WEREAD_TRUSTED_PROXIES`; unknown names are created as readers with every library.

**Sessions.** A random 32-byte token in an HttpOnly, SameSite=Lax cookie (`weread_session`); only its SHA-256 is stored (`session` table). 30 days from last use, extended at most hourly. Changing a password signs out every other session. Cookie-authenticated writes from another origin are refused (Origin / Sec-Fetch-Site). Failed sign-ins from one address back off after 5 tries (up to 5 minutes).

**Roles.** Admin: everything. Reader: read, progress, favorites, lists, own tags, stats, account. Admin-only routes are registered with `admin(mux, ...)`: book details (GET/PUT) and bulk edits, rules and folders, combine/split/parts, library rename/type/layout, starting a scan, users. The web app hides those controls (Organize, Edit details, rescan, Combine) for readers.

**Library access.** Per user: `all_libraries` (includes libraries added later) or the set in `user_library`; admins always see all. The API puts a `store.Viewer` in every request's context, and store queries add `libFilter(ctx, "b.source_id")`: `buildFilter` (library grid, search, jump bar, view facets, home shelves), `booksByID` (a safety net under every book list), facet indexes and pages (authors/series/tags 404 when nothing of theirs is visible), counts (stats, lists), libraries, rediscover. Any `/api/books/{id}/...` request checks the book is visible first and answers 404 otherwise, which covers files, covers, comic pages and progress. Library paths are hidden from readers.

**Private tags.** `book_tag.user_id` already existed; tag queries now add `tagFilter` so you see the books' own tags and yours only. Known gap: the FTS index still includes every user's tag names, so free-text search can match a book on someone else's tag (the tag itself isn't shown).

**OPDS 1.2** at `/opds` (HTTP Basic with the WeRead password, cached for 5 minutes since bcrypt is slow; sessions work too). Navigation: Continue reading, Recently added, Favorites, Reading lists, All books, each library; OpenSearch. `/opds/books` takes the same filters as `/api/books`, 50 per page with next/previous. Acquisition links download the file; TXT and combined books are offered as the converted EPUB; image folders are skipped.

**KOReader sync** (koreader-sync-server API) at `/kosync`: `users/auth`, `syncs/progress` PUT/GET, `healthcheck`; `users/create` answers 402 (accounts are made in WeRead). Auth is `x-auth-user` + `x-auth-key` (MD5 of the password), checked against `sync_key_hash` = bcrypt(md5(password)), set whenever a password is. Documents are matched by KOReader's digests, stored in `kosync_digest` (partial MD5 of 1 KiB samples at 0, 1 KiB, 4 KiB... 1 GiB, and MD5 of the file name), filled in the background after each scan for files whose size/mtime changed. KOReader's positions are kept verbatim in `kosync_progress` and returned to KOReader. A push also updates WeRead progress: percent, `page:N` for CBZ/CBR (KOReader pages are 1-based per file, mapped through chapter offsets), and an empty locator for text so the web reader opens at the percentage; 100% marks the book finished. A pull returns WeRead's position when it's newer and translatable: comics as a page, EPUB as `/body/DocFragment[n]` from the CFI's spine step (start of the chapter). Other formats only get KOReader's own positions back.

Later: CFI ↔ XPointer within a chapter (needs the EPUB's DOM on the server), per-user FTS of tags, app passwords/tokens for OPDS and KOReader, OPDS 2.0, PDF page mapping once PDFs read.

## 8. Decisions (2026-11-20)

1. **Stack:** Go backend + Svelte (SvelteKit, SPA mode) frontend, shipped as one binary.
2. **Users:** single user for now. Keep `user_id` columns in the schema so multi-user can be enabled later without migrations of existing data.
3. **Calibre:** never write to Calibre. `metadata.db` is opened read-only; WeRead's tags/edits live in WeRead's DB.
4. **Uploads:** none. The library is managed on disk only; the books directory is mounted read-only.
5. **Formats, now:** basic standard formats: EPUB, TXT (and the other foliate-js formats, MOBI/AZW3/FB2, since they come almost free), then PDF. TXT is converted server-side to a minimal EPUB on the fly (cached), so every text format goes through the same reader and locator scheme.
6. **Formats, later:** comics: CBZ/CBR and **directories of images** treated as a book (a series folder with chapter subfolders). The schema keeps `book_file.format` open-ended and allows a "file" to be a directory, so this needs no redesign. *(Shipped 2026-11-21, see 7c.)*
7. **Sync/OPDS:** not now, but keep it possible: progress stores a format-native locator + percent + `updated_at` + device, and the API stays JSON over HTTP so a kosync-compatible or OPDS endpoint can be added beside it.

Milestone changes: comics move out of M2 into a later "Comics" milestone; uploads are dropped; OPDS/KOReader become optional in M5.
