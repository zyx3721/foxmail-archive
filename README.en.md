<div align="center">

<h1>foxmail-archive</h1>

<p><b>Offboarding mailbox archiver and Foxmail vault</b> — preflight · archive tasks · full-text search · vault collection · read-only IMAP ingest</p>

<p><a href="README.md">简体中文</a> · <b>English</b></p>

Turn "log into Foxmail one mailbox at a time and export" into **one local browser session for batch archiving and vault management**.

- Form: one portable executable with an embedded React console — no Python, Node or external database
- Data: task database, search index, settings and vault stay in the program directory; passwords are never written to disk
- Platforms: Windows 7 SP1 x64 / Windows 10 / 11 / macOS (Intel and Apple Silicon)

<p>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.20.14-00ADD8?logo=go&logoColor=white&labelColor=1f2937" alt="Go 1.20.14"></a>
  <a href="https://react.dev/"><img src="https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=white&labelColor=1f2937" alt="React 18"></a>
  <a href="https://www.sqlite.org/"><img src="https://img.shields.io/badge/SQLite-single%20file-003B57?logo=sqlite&logoColor=white&labelColor=1f2937" alt="SQLite"></a>
  <img src="https://img.shields.io/badge/Windows-7%20SP1%20x64-0078D6?labelColor=1f2937" alt="Windows 7 SP1 x64">
  <img src="https://img.shields.io/badge/macOS-amd64%20%7C%20arm64-111827?labelColor=1f2937" alt="macOS amd64 | arm64">
  <img src="https://img.shields.io/badge/Local-offline%20tool-059669?labelColor=1f2937" alt="Local offline tool">
</p>

<p>
  <b><a href="#project-preview">Preview</a></b> ·
  <a href="#what-it-does">What it does</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#stack">Stack</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#deployment">Deployment</a> ·
  <a href="#security-boundary">Security</a> ·
  <a href="#api-summary">API</a> ·
  <a href="#database">Database</a> ·
  <a href="#faq">FAQ</a> ·
  <a href="#repository-layout">Layout</a> ·
  <a href="#documentation">Docs</a>
</p>

</div>

---

`foxmail-archive` is a local Go server with an embedded React single-page console. SQLite uses a pure-Go driver — **no CGO, no GCC, no runtime dependencies**. It listens on `127.0.0.1:8765` by default and opens the browser automatically; everything happens on the local machine.

## Project preview

### Console

Left navigation groups pages into Overview / Archive / Vault / System; live progress is pushed over SSE.

| Overview |
| :---: |
| <img src=".github/images/overview.png" alt="Overview" width="100%" /> |

### Archive tasks

Shows task status, progress, folder and message counts; supports multi-select batch import / Foxmail package download, continue logs, pause / resume / cancel / continue / delete / restore deleted archives; interrupted tasks produce the final archive only after Continue completes.

| Archive tasks |
| :---: |
| <img src=".github/images/archive-tasks.png" alt="Archive tasks" width="100%" /> |

### Mail browsing and full-text search

- Browse archived mail in a folder tree, preview bodies and attachments, and download raw `.eml` files.
- Search within the selected archive or across all archives; matched keywords and body snippets are highlighted.
- Check results individually or Select all; choose a local folder and the local service saves `.eml` files directly (name collisions get a numeric suffix, existing files are not overwritten).

| Mail browsing · Folder tree | Mail browsing · Search all archives |
| :---: | :---: |
| <img src=".github/images/browse-folders.png" alt="Mail browsing · Folder tree" width="100%" /> | <img src=".github/images/browse-search.png" alt="Mail browsing · Search all archives" width="100%" /> |

### Vault and Foxmail ingest

Lists local and backed-up accounts with archive, restore, rename, delete and reveal; supports automatic batch ingest and the read-only IMAP service.

| Foxmail accounts | Vault backups | Ingest into Foxmail |
| :---: | :---: | :---: |
| <img src=".github/images/foxmail-accounts.png" alt="Foxmail accounts" width="100%" /> | <img src=".github/images/backups.png" alt="Vault backups" width="100%" /> | <img src=".github/images/ingest-foxmail.png" alt="Ingest into Foxmail" width="100%" /> |

## What it does

### Core capabilities

| Capability | Description |
| --- | --- |
| Mailbox preflight | Read-only folder counts, sizes and oldest dates; selected folders start an archive task directly; results can be deleted |
| Archive tasks | Serial queue with parallel connections per task; pause / resume / cancel / continue / restart recovery / resume / 2% failure tolerance |
| Archive packages | Layered zip (`.eml`, structure and manifest, import guide) and Foxmail profile package (account directories; save to vault for ingest) |
| Import into Foxmail | macOS can generate `Profiles/` accounts directly; Windows reuses the local read-only IMAP batch-ingest template; both can also save the Foxmail package to the vault and ingest it |
| Batch archive | Paste mailbox list with a shared password; per-line passwords, deduplication and per-line skip reasons |
| Mail browsing / search | Folder tree browsing, body and attachment preview, `.eml` download; per-mailbox and cross-archive search with keyword and snippet highlights |
| Vault collection | Pull mailboxes from IMAP into Foxmail account directories with `MAIL_WORKERS`; concurrent jobs, stop, resume and per-account delete |
| Foxmail accounts / Vault | Scan local and vault accounts; archive, restore, rename, delete and reveal; Windows maintains `FMStorage.list` automatically |
| Ingest into Foxmail | Read-only IMAP service (`127.0.0.1:143`) and automatic batch ingest; macOS copies to `Profiles/`, Windows creates non-SSL local accounts and lets Foxmail receive mail |
| Operation log / Settings | Collect / archive / restore / delete / rename history with filters and XLSX / XLS / CSV / TXT export; directory and archive root settings |

## How it works

```mermaid
flowchart TB
    subgraph UI["Browser console (React SPA embedded in the Go binary)"]
        P1["Overview / Preflight / Archive tasks / Batch archive"]
        P2["Mail browse / Unified search"]
        P3["Vault collect / Foxmail accounts / Vault / Ingest / Settings"]
    end

    subgraph APP["foxmail-archive local service (Go 1.20.14, CGO_ENABLED=0)"]
        HTTP["httpapi<br/>REST + SSE + static assets"]
        JOBS["archiver<br/>queue / parallel download / packaging"]
        VAULT["vault<br/>account management / collect jobs"]
        PROF["foxmailprofile<br/>messages.db / Mail / key_value.db"]
        ENV["foxmailenv<br/>platform detection / FMStorage.list / processes"]
        IMAPS["imapserver<br/>read-only IMAP4rev1 subset"]
        INDEX["store<br/>tasks.db / mail_search.db / manifests"]
    end

    IMAP["Enterprise IMAP server (TLS)"]
    DISK[("data/ archive/ tmp/")]
    BACKUP[("Vault directory")]
    FOX["Foxmail client"]

    P1 --> HTTP
    P2 --> HTTP
    P3 --> HTTP
    HTTP --> JOBS
    HTTP --> VAULT
    HTTP --> IMAPS
    HTTP --> INDEX
    JOBS -->|"TLS 993"| IMAP
    JOBS --> INDEX
    JOBS --> PROF
    VAULT --> PROF
    VAULT --> ENV
    VAULT -->|"TLS 993"| IMAP
    PROF --> BACKUP
    VAULT --> BACKUP
    JOBS --> DISK
    INDEX --> DISK
    IMAPS -->|"read-only"| BACKUP
    IMAPS <-->|"127.0.0.1:143"| FOX
```

1. The browser talks to `127.0.0.1:8765`; SSE `/api/events` pushes `task-updated`, `collect-updated`, `push-log`, `vault-changed` and `index-updated`.
2. Archive tasks run one at a time; within a task `MAIL_WORKERS` connections fetch batches of at most 8 MB / 200 messages via `UID FETCH BODY.PEEK[]`. Existing `.eml` files are skipped for resume; on completion a zip is written and the search index is built asynchronously.
3. Manual cancellation writes `*_已取消.zip`; failures or service interruption keep the work directory, and Continue re-fetches only missing messages before producing the final archive.
4. Vault collection writes `.collect-<mailbox>.partial` then renames on success; job state is stored in `data/collect_jobs.json` without passwords and unfinished jobs resume after restart.
5. Ingest into Foxmail: macOS copies backup directories into `Profiles/`; Windows creates non-SSL local IMAP accounts from the template and lets Foxmail receive mail via the read-only IMAP service.
6. Archive/restore on Windows quits Foxmail and maintains `FMStorage.list` byte-for-byte; macOS-format backups in the vault cannot be restored directly on Windows and should use Ingest into Foxmail.

### IMAP fault tolerance

| Parameter | Value |
| --- | --- |
| Connections | `MAIL_WORKERS` 1–8, default 4, shared by archive tasks and vault collection; on `Too many simultaneous connections` falls back to a single connection |
| Batch planning | At most 8 MB / 200 messages per batch (same for archive tasks and vault collection) |
| Retry and backoff | Single message retried up to 5 times, batch 3 times, reconnect up to 3 times with 1–8 s delays |
| Circuit breaker | 30 consecutive failed messages on a worker stops the task and suggests continuing |
| Completion | Failure ratio ≤ 2% counts as complete, while failure count is still displayed ("N messages missing") |
| Timeout | 300 s per socket operation; search index is built after completion |

### Read-only IMAP service

| Item | Detail |
| --- | --- |
| Listener | `127.0.0.1:143` (configurable port, default password `foxmail`) |
| Accounts | Vault directories containing `messages.db` and `Mail/`; case-insensitive, with a fallback match by local part before `@` |
| Read-only | SQLite opened with `mode=ro&immutable=1`; `APPEND/COPY/CREATE/DELETE` return `NO`; `STORE` is not persisted |
| Commands | `CAPABILITY/NOOP/LOGOUT/ID/NAMESPACE/LOGIN/AUTHENTICATE/LIST/LSUB/XLIST/STATUS/SELECT/EXAMINE/UID SEARCH/UID FETCH/IDLE/CHECK/EXPUNGE/CLOSE/UNSELECT` and more |
| FETCH items | `UID/FLAGS/INTERNALDATE/RFC822.SIZE/RFC822/BODY[]/BODY.PEEK[]/BODY[HEADER]/BODY[HEADER.FIELDS]/BODY[TEXT]/BODY[section]<offset.length>/ENVELOPE/BODYSTRUCTURE` |
| Status and logs | Login, fetch, byte and error counters; the latest 300 log lines are pushed to the page over SSE |

## Stack

| Layer | Choice |
| --- | --- |
| Backend | Go 1.20.14 (last version supporting Windows 7), standard `net/http`, self-contained IMAP client and read-only IMAP server subset |
| Storage | `modernc.org/sqlite v1.27.0` (pure Go, no CGO), SQLite WAL, FTS5 search index |
| Mail parsing | `net/mail`, `mime/multipart` + `golang.org/x/text v0.14.0` (GBK/GB18030 decoding) |
| Frontend | React 18.3, TypeScript 5, Vite 5, TanStack Query 5, Tailwind CSS 3.4 (Chrome 109 compatible) |
| Platforms | Windows `windows/amd64`, macOS `darwin/amd64` / `darwin/arm64`; cross-built with `CGO_ENABLED=0` |
| Packaging | Embedded frontend via `go:embed`; `scripts/build-win.sh`, `scripts/build-mac.sh`; GitHub Actions release on `v*` tags |

## Quick start

### 1. Use the release package

| Platform | Package | How to run |
| --- | --- | --- |
| Windows 7 SP1 x64 and later | `foxmail-archive_<version>_windows_amd64.zip` | Extract to a writable directory and double-click `foxmail-archive.exe` |
| macOS Intel | `foxmail-archive_<version>_darwin_amd64.tar.gz` | Extract and double-click `启动.command` |
| macOS Apple Silicon | `foxmail-archive_<version>_darwin_arm64.tar.gz` | Extract and double-click `启动.command` |

- The program creates `data/`, `archive/`, `backup/` and `tmp/` next to itself; the vault defaults to `backup/` and can be changed to another absolute path in Settings; **do not extract into `C:\Program Files`** or any read-only location.
- The browser opens `http://127.0.0.1:8765/` automatically; keep the terminal window open while using the tool, or press `Ctrl+C` to stop.
- On Windows 7 use Chrome 109 / Edge 109 or Firefox 115 ESR. On macOS, if Gatekeeper blocks `启动.command`, right-click → Open or run `xattr -dr com.apple.quarantine .`.

### 2. First run

1. Open Settings and confirm the default archive directory and vault directory (defaults to `<program>/backup`; another absolute path can be set); the Foxmail data directory is auto-detected when unset and can be entered manually.
2. Open Preflight, enter the mailbox, password / app password and IMAP server (Tencent Exmail default `imap.exmail.qq.com:993`), then pick folders.
3. Click "Archive selected folders"; it jumps to Archive Tasks and starts archiving directly, where progress is shown live.
4. Download the layered zip or Foxmail package (download zip or save directly to the vault for ingest); or browse, search, select results and save `.eml` files to a local folder in Mail Browse (with keyword highlights).
5. For long-term account retention, use Vault Collect to build an account directory, or archive an existing account under Foxmail Accounts; restore it when needed or use Ingest into Foxmail.

### 3. CLI

```text
foxmail-archive [serve] [--port 8765] [--host 127.0.0.1] [--no-browser] [--data-dir DIR]
foxmail-archive collect --out <vault-dir> --password <shared-password> [--host imap.exmail.qq.com] [--port 993] [--restart] <mailbox...>
foxmail-archive imapd --backup <vault-dir> [--port 143] [--password foxmail]
foxmail-archive version
```

See the detailed Chinese user guide at [docs/使用指南.md](docs/使用指南.md).

## Deployment

### Windows package

- Extract to a writable directory containing `foxmail-archive.exe` and `使用说明.txt`; data, archives and the vault default to `data/`, `archive/` and `backup/` under the program directory.
- If the port is taken, the next available port is used and printed at startup; to upgrade, replace the executable and keep the data directories.
- Include `data/`, `archive/` and `backup/` in backups for long-term retention.

### macOS package

- The archive contains `foxmail-archive`, `启动.command` and `使用说明.txt`; open `启动.command` to start.
- If Gatekeeper blocks it, right-click `启动.command` → Open, or run `xattr -dr com.apple.quarantine .`.
- Import into Foxmail works on both platforms: macOS writes directly into `Profiles/`, while Windows reuses the local read-only IMAP batch-ingest template; Ingest into Foxmail works on both platforms.

### Build from source

```bash
# Requires Go 1.20.14 (or the same 1.20.x patch line) and Node.js 20+
# Windows x64 package
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-win.sh

# macOS amd64 / arm64 packages
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-mac.sh
```

- Scripts run `npm ci && npm run build` into `internal/webui/dist/`, then cross-compile and inject `Version` / `Commit` / `BuildDate`.
- Pushing a `v*` tag runs `.github/workflows/build.yml` to test, package and publish a GitHub Release; `workflow_dispatch` only uploads artifacts.

### Data directory and upgrades

- Runtime data: `data/tasks.db` (tasks, retries, folder progress), `data/mail_search.db` (search index), `data/settings.json`, `data/vault.json`, `data/collect_jobs.json` (collect job state without passwords), `data/logs/`.
- Archives and vault: `archive/<mailbox>/<mailbox>_<timestamp>.zip`; the vault directory defaults to `<program>/backup` and can be changed in Settings.
- To upgrade or move machines, copy the whole program directory including `data/` and `archive/`. On first start a new version backs up legacy data into `data/backup-v1-<time>/` before running additive migrations.

## Security boundary

- Local single-machine tool with no login; HTTP listens on `127.0.0.1` only. Do not expose with `--host 0.0.0.0`.
- Write requests require `X-Foxmail-Archive: 1`, and `Host` / `Origin` are validated against cross-site requests.
- Mailbox passwords / app passwords exist only in memory during requests and tasks; they are never written to databases, archive zips, logs, `vault.json` or Foxmail configuration.
- Windows Foxmail accounts in the vault may contain plaintext credentials in `Account.rec0`; treat the vault as sensitive.
- The read-only IMAP service rejects mutating commands; Windows automatic ingest only creates local IMAP accounts and never overwrites real accounts.
- There is no write-back to IMAP; archives and backups never write messages to mailbox servers.

## API summary

All endpoints live under `/api`. Success responses are `{ "ok": true, "data": ... }`; failures are `{ "ok": false, "error": { "code", "message" } }`. Non-GET/HEAD requests must include `X-Foxmail-Archive: 1`.

| Group | Paths |
| --- | --- |
| System | `GET /api/health`, `GET /api/stats`, `GET /api/overview`, `GET/PUT /api/settings`, `GET /api/events` (SSE) |
| Preflight | `GET/DELETE /api/probe/state`, `POST /api/probe` |
| Archive tasks | `GET/POST /api/archive/tasks`, `POST /api/archive/tasks/batch`, `GET /api/archive/tasks/{id}`, `POST /api/archive/tasks/{id}/{pause\|resume\|cancel\|retry\|reveal\|delete}`, `GET /api/archive/tasks/{id}/{folders\|retries}`, `GET /api/archive/tasks/{id}/download?kind=zip\|foxmail`, `GET /api/archive/foxmail-package?ids=<id1,id2>`, `POST /api/archive/foxmail-package/save` |
| Deleted archives | `GET /api/archive/deleted`, `POST /api/archive/deleted/restore` |
| Archive roots | `GET/POST /api/archive/roots`, `POST /api/archive/roots/cleanup` |
| Import into Foxmail | `POST /api/archive/import-foxmail` (macOS / Windows) |
| Browse | `GET /api/browse/tasks`, `GET /api/browse/tasks/{id}/{folders\|mails\|mail\|raw}`, `GET /api/browse/tasks/{id}/attachment?folder=...&name=...&index=N`, `POST /api/browse/pick-folder`, `POST /api/browse/download` (save into `dest_dir`, or return zip when omitted) |
| Search | `GET /api/search` (keyword, fields, `task_id` / mailbox, date range and paging; results include `snippet`) |
| Vault | `GET /api/vault/state`, `POST /api/vault/reveal`, `POST /api/vault/events/clear`, `POST /api/vault/accounts/{archive\|restore\|delete\|rename}`, `POST /api/vault/foxmail/{quit\|open}` |
| Foxmail process | `GET /api/foxmail/status` (lightweight Foxmail running check; polled every 5s by the UI with a 1s coalescing cache on the server) |
| Collect | `POST /api/vault/collect`, `POST /api/vault/collect/resume`, `GET /api/vault/collect/status`, `POST /api/vault/collect/cancel`, `POST /api/vault/collect/delete` |
| Ingest | `GET /api/push/state`, `POST /api/push/start`, `POST /api/push/stop`, `POST /api/push/ingest` |

See [docs/使用指南.md](docs/使用指南.md) for parameters and workflows.

## Database

| Storage | Description |
| --- | --- |
| `data/tasks.db` | `tasks` / `task_folders` / `retries` / `deleted_archives` / `schema_migrations`: tasks, folder progress, retries, deleted-archive snapshots and migrations |
| `data/mail_search.db` | `mail_search` / `mail_search_fts` / `mail_search_meta`: search metadata, FTS5 index and index version |
| `data/settings.json` | Archive directory and archive root settings |
| `<archive-root>/catalog.db` | Scanned archive zip registry; external zips become `root_<sha1>` synthetic tasks |
| `data/vault.json` | Vault directory, Foxmail root and up to 300 operation events |
| `data/probe_state.json` | Latest preflight state, progress and result (no password) |
| `data/collect_jobs.json` | Collect job state without passwords; unfinished jobs resume after restart |
| Foxmail account directory | `messages.db`, `Mail/<a>/<b>/<id>.mail`, `config/key_value.db`, `.mail_archive.json` |
| Windows `FMStorage.list` | Account registry, byte-level add/remove preserving line endings and encoding |

## FAQ

### Login is rejected — what should I check?

Check the shared password or app password, whether the account is disabled, and whether IMAP is enabled in the mailbox admin; avoid repeated failed logins.

### Which browsers work on Windows 7?

Use Chrome 109, Edge 109 or Firefox 115 ESR; IE11 is unsupported.

### The ingesting account does not appear in Foxmail?

Verify server `127.0.0.1`, the port shown in the page, **SSL unchecked**, account name equal to a listed directory name and the displayed password. Automatic batch ingest only supports the local password `foxmail`; if Foxmail rejects non-SSL login, follow the placeholder-address or automatic-ingest instructions on the page.

### Why does completion say "N messages missing"?

Some messages fail after retries; if failures stay within the 2% tolerance the task still completes, and Continue only fetches missing messages after re-entering the password.

### Can archives be imported into Foxmail / Outlook?

- Extract the layered zip and manually import `.eml` files per folder in Outlook / Foxmail.
- On macOS use Import into Foxmail or extract the Foxmail package into `Profiles/`.
- On Windows use Import into Foxmail directly (it writes to the vault and reuses local read-only IMAP ingest), or save the Foxmail package to the vault and import it via Ingest into Foxmail.

### What is `mail_fts` in generated account directories?

Tries FTS3 → `fts5(docid UNINDEXED, subject, "from", "to", text)` → plain table; the pure-Go SQLite driver only ships FTS5, so FTS5 compatibility mode is used by default.

## Repository layout

```text
foxmail-archive/
├── .github/workflows/build.yml   GitHub Actions: tests, Windows/macOS packaging, release on v* tags
├── cmd/foxmail-archive/          CLI entry: serve / collect / imapd / version
├── internal/
│   ├── app/ config/ buildinfo/ logx/ events/  wiring, path config, build metadata, logging, SSE event bus
│   ├── store/                   tasks.db migrations, search index, archive manifests
│   ├── imaputf7/ mailparse/     folder encoding, MIME parsing, file name sanitizing
│   ├── imapclient/              TLS IMAP client and batched FETCH
│   ├── archiver/                preflight, task queue, download fault tolerance, packaging, Foxmail import
│   ├── foxmailprofile/          Foxmail for Mac account directory builder and resume
│   ├── foxmailenv/              platform detection, FMStorage.list, processes, browser and embedded Windows ingest template
│   ├── vault/                   account management, collect jobs and events
│   ├── imapserver/              read-only IMAP4rev1 subset server
│   ├── httpapi/ webui/          REST/SSE/static server and embedded frontend build
│   └── testsupport/imapstub/    TLS fake IMAP server for tests
├── web/                         React frontend source (Vite 5 + TS + Tailwind 3.4)
├── packaging/                   Release package guides, launcher scripts and the macOS whole-directory backup script
├── docs/使用指南.md             Detailed user guide (Chinese)
├── scripts/                     build-win.sh, build-mac.sh
├── README.md README.en.md LICENSE
└── Runtime: data/ archive/ tmp/ dist/; frontend output internal/webui/dist/ (ignored)
```

## Local verification

> After a fresh clone or cleanup, build the frontend first to generate `internal/webui/dist/` before running Go compile/tests; this directory is listed in `.gitignore` and is not committed.

```bash
# Frontend: install dependencies, type check and generate internal/webui/dist
cd web && npm ci && npm run build
cd ..

# Backend: formatting, static checks and all tests
gofmt -l cmd internal
go vet ./...
go test ./...

# Release packaging (requires Go 1.20.x; buildinfo is injected automatically)
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-win.sh
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-mac.sh

# Show injected version / commit / build time
dist/foxmail-archive.exe version
```

Automated tests cover IMAP modified UTF-7, MIME/GBK header decoding and file names, task store and search index, Foxmail account directory generation and resume, byte-level `FMStorage.list` edits, read-only IMAP protocol and byte-identical fetches, end-to-end archiving and vault collection against a fake IMAP server.

## Documentation

| Document | Content |
| --- | --- |
| [docs/使用指南.md](docs/使用指南.md) | Detailed user guide: install/start, page-by-page workflows, CLI, data files, troubleshooting and security (Chinese) |
| [README.md](README.md) | Chinese README aligned with this document |
| Obsidian `Projects/foxmail-archive/` | Requirements/design and implementation records (personal knowledge base) |

## Release history

| Version | Release date | Notes |
| --- | --- | --- |
| [v3.0.0](verchanglog/v3.0.0.md) | 2026-12-25 | Persistent preflight and result management, deleted archive recovery, Windows archive-to-Foxmail import, standalone Foxmail process status check, full identity sync on vault rename, account config-block and size-cache fixes, unified IMAP logs and data scrubbing |
| [v2.1.0](verchanglog/v2.1.0.md) | 2026-12-24 | Search-result batch save with native folder picker, keyword highlights, unified Foxmail package and vault save, continue-log UX, image zoom/pan and select-all performance |
| [v2.0.0](verchanglog/v2.0.0.md) | 2026-12-23 | Batch ingest into Foxmail, original-email account directories and legacy alias migration, parallel vault collection and restart recovery, cross-platform restore protection, overview cache and UI/log improvements |
| [v1.0.0](verchanglog/v1.0.0.md) | 2026-12-23 | First stable release: mailbox preflight and archiving, mail browsing and full-text search, vault collection and Foxmail account management, read-only IMAP ingest, operation log and settings |

## Acknowledgements

Thanks to these open-source projects:

- [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) — pure-Go SQLite driver
- [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) — GBK / GB18030 and other charsets
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) — Windows registry and platform calls
- [React](https://react.dev/) / [Vite](https://vitejs.dev/) / [TanStack Query](https://tanstack.com/query) / [Tailwind CSS](https://tailwindcss.com/) — frontend console

## License

Released under the [MIT License](LICENSE). You may use, copy, modify, merge, publish, distribute, sublicense and sell copies, provided the copyright and permission notice are retained.

## Contact

- **Email**: 416685476@qq.com
- **GitHub Issues**: [zyx3721/foxmail-archive/issues](https://github.com/zyx3721/foxmail-archive/issues)
- **Repository**: [github.com/zyx3721/foxmail-archive](https://github.com/zyx3721/foxmail-archive)

