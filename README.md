# WeRead

A small self-hosted e-reader. Point it at a folder of ebooks and read them in any browser, with your library, search and reading progress kept on your own server.

**Status:** early. Library scanning, search and the in-browser reader work. See [docs/PLAN.md](docs/PLAN.md) for the roadmap.

## Features (so far)

- Indexes one or more library folders, such as `/books`, `/comics` and `/manga` (read-only; WeRead never changes your files). Each folder is its own library with a type (books, comics or manga), a name ("Books", "Books 2", "Manga" by default, or your own) and its own tab in the library view, so collections stored in different places stay apart
- Formats: **EPUB**, **MOBI/AZW3**, **FB2** and **TXT** (converted to EPUB on the fly), and comics: **CBZ**, **CBR** and **folders of images**
- Comics: folders of images are chapters of the folder holding them by default (`{title}/{chapter}/001.jpg`), and CBZ/CBR files are books. In Organize you can make any folder's comics separate books, chapters of one book (CBZ/CBR volumes too), or skip image folders. `ComicInfo.xml` details (series, number, writer, genres, manga) are read, and the first page is the cover
- Comic reader: pages streamed one at a time from the archive or folder (nothing unpacked), two-page spreads on wide screens (wide pages stack one above the other), the next pages preloaded, right-to-left for manga (automatic for manga libraries and comics marked as manga), fit page or width, a scrolling strip for webtoons, chapter list, swipe and keyboard
- Metadata from the files, falling back to `Author - Title.ext` file names. Embedded covers are read from the book file the first time they're shown and scaled to small lossy WebP thumbnails (200, 400 or 800 px wide, picked by the browser for the screen), cached under the data folder. Nothing is rendered during scans, and books without a cover get an SVG cover drawn in the browser
- Same-named files in one folder (`Dune.epub`, `Dune.azw3`) are grouped as one book
- Full-text search over title, author, series, tags and description, with suggestions as you type and field filters: `author:"le guin"`, `series:`, `tag:`, `title:`, `lang:en`, `format:epub`, `is:unread|reading|finished|favorite`
- Home shelves (Continue reading, Up next in your series and lists, Favorites to read, Recently added, and Rediscover: a daily pick of unread books), author and series pages, series navigation and "You might also like" on each book (shared tags, rarer ones counting more, and distinctive description words)
- An A–Z jump bar on the library when sorted by title or author, and a Filters panel with counts for the current view: several tags at once, length (estimated words), file size, format and language. Also sorts by length and file size, and `words:>100k` / `size:<5mb` in the search box
- Edit details for books with missing or wrong metadata: title, authors, series and number, language and more, one at a time or in bulk (with series numbering in the order you pick). Edits are stored in WeRead, never written to the files, and "Use file" undoes them. A "Needs attention" filter finds books with no author, series, tags or cover, or a title taken from the file name
- Organize loose files with folder rules: browse the library by folder and turn folder and file names into details with patterns like `{author}/**` or `**/{series}/{index} - {title}`, or give every book in a folder the same author, series, language or tags. Each rule shows a live preview before it's saved, can fill in only what's missing or replace what the file says, and applies in the background. Like edits, rules live in WeRead and never touch the files
- Combine chapters stored as separate text files into one book, read in order with a chapter per file. Pick the files in the library or combine a whole folder from Organize, set the order, and reorder or split the book back later. Favorites, lists and tags carry over, and rescans keep the parts together even when files change or move
- Smart lists: save any filtered view as a list that keeps itself up to date
- Reading stats: finished this year/month, streaks, a reading-days calendar and your finished-books history
- Reader built on [foliate-js](https://github.com/johnfactotum/foliate-js): paginated or scrolling, two-page spreads, light/sepia/dark, font and spacing settings, table of contents
- Reading progress saved to the server and restored on any device; reading status (reading, finished, unread)
- Favorites, and reading lists you can reorder (drag, or the arrow buttons on touch screens), with a "Read next" button
- Your own tags alongside the ones from the books (stored in WeRead, never written back), a tag index under Browse, and a Select mode in the grid for bulk favorite, add to list, tag and mark finished/unread
- Moved or renamed files keep their progress (matched by content fingerprint)
- Keyboard shortcuts for everything core: press `?` on any page for the list. `/` searches, `g` then a letter goes to a section, arrow keys move through the library grid (any depth, even in a 100K-book library), and the readers turn pages, open contents and settings, and change text size, theme and layout from the keyboard
- Accounts: admins manage the library and users; readers can read, keep progress, favorites, lists and their own tags, but can't change library details. Admins choose which libraries each reader sees (or all, including future ones), and everything (search, browse, counts, covers, files) is limited to those. Progress, favorites, lists and tags are per user; tags you add are only visible to you
- OPDS catalog at `/opds` for e-reader apps (KOReader, Moon+ Reader, Thorium, Panels...): continue reading, recently added, favorites, lists, each library and search, signed in with your WeRead username and password
- KOReader progress sync: point KOReader's *Progress sync* at `https://<your server>/kosync` and log in with your WeRead account. KOReader devices sync exactly; positions also carry over to and from the web reader (by page for comics, by chapter or percentage for books)
- Single binary with the web app embedded, SQLite database
- Built for big libraries: on a synthetic 100,000-book library the first scan takes about 75 s (books appear in the UI as they're found), a rescan with no changes about 3 s, and any library page, at any depth and sort order, loads in under 40 ms

## Running

### Docker

Images for amd64 and arm64 are published to `ghcr.io/alanaktion/weread` on every
push to `main` (`:latest`) and for version tags (`:1.2.3`, `:1.2`, `:1`).

```sh
docker run -d -p 8080:8080 -v ./data:/data -v /path/to/books:/books:ro ghcr.io/alanaktion/weread
```

Or with Compose (edit `docker-compose.yml` to point at your books folder first):

```sh
docker compose up -d
```

Then open http://localhost:8080.

### From source

Needs Go 1.26+ and Node 22+.

```sh
make build
./weread -library /path/to/books -data ./data
```

### Configuration

| Flag | Environment | Default | |
|---|---|---|---|
| `-library` | `WEREAD_LIBRARY` | (none) | Library folder. Repeat the flag, or separate with `:`, for several. Each folder is a separate library. Prefix with a type (`comics=/comics`, `manga=/manga`, `books=`), a name (`Light novels=/ln`) or both (`Old scans (comics)=/scans`). Without a type, folders (or names) like "manga" or "comics" get that type, anything else is books. Libraries are named after their type unless named, numbered when there are several ("Books", "Books 2"). Type and name can also be changed under Organize; the configuration wins on restart. |
| `-data` | `WEREAD_DATA` | `./data` | Database, cover thumbnails and caches. |
| `-addr` | `WEREAD_ADDR` | `:8080` | Listen address. |
| `-scan-interval` | `WEREAD_SCAN_INTERVAL` | `1h` | How often to rescan; `0` disables. You can also rescan from the UI. |
| `-log-level` | `WEREAD_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `-auth` | `WEREAD_AUTH` | `local` | `local`: accounts with passwords. `none`: no sign-in, everyone is the admin (only for servers nobody else can reach). |
| `-auth-header` | `WEREAD_AUTH_HEADER` | (none) | A header your reverse proxy sets to the signed-in username, e.g. `Remote-User` (Authelia, Authentik, oauth2-proxy). Unknown names become readers with access to every library. Works alongside passwords. |
| `-trusted-proxies` | `WEREAD_TRUSTED_PROXIES` | `127.0.0.1/8,::1/128` | Addresses allowed to set the auth header (comma-separated IPs or CIDR ranges, e.g. your Docker network). |

**Signing in.** On first start, open the web app and create the admin account; the progress, favorites and lists you had before are kept on it. Then add people under the account menu → Users, as admins or readers, and pick which libraries readers see. Sessions last 30 days from last use. Reading apps (OPDS, KOReader) use the same username and password; see Account → Reading apps for the addresses.

## Development

```sh
go run ./cmd/weread -library /path/to/books   # API on :8080
cd web && npm install && npm run dev          # UI on :5173, proxies /api to :8080
make check                                    # Go tests + vet, svelte-check
```

Layout:

- `cmd/weread`: entry point
- `internal/store`: SQLite schema (`migrations/`) and queries
- `internal/scanner`: folder indexing
- `internal/meta`: metadata/cover extraction per format
- `internal/thumbs`: on-demand cover thumbnails and their disk cache
- `internal/txtepub`: TXT to EPUB conversion
- `internal/api`: JSON API, file serving, embedded SPA
- `tools/genlib`: writes a synthetic library for load testing (`go run ./tools/genlib -n 100000 -out /tmp/biglib`)
- `web/`: SvelteKit app (SPA mode); `web/static/vendor/foliate-js` is vendored at a pinned commit (see `VERSION` there)

## License

WeRead's own license is still to be decided. foliate-js is MIT licensed (see `web/static/vendor/foliate-js/LICENSE`).
