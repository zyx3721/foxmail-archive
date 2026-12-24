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

The left-side navigation groups pages into Overview / Archive / Vault / System. Progress is streamed over SSE with automatic reconnect and polling fallback. The top bar provides Foxmail process controls, current-page refresh and a light / dark theme toggle.

- **Overview**: archived-account ratio, archive size, vault and Foxmail account stats, directory paths (including the account registry), a four-column recent-operations table and a platform-aware how-to guide; snapshot caching and asynchronous size calculation keep the first paint from blocking on directory walks.
- **Archive**: mailbox preflight, archive tasks, batch archive, mail browsing and unified search.
- **Vault**: vault collection, Foxmail accounts, vault backups, ingest into Foxmail.
- **System**: operation log and settings.

| Overview |
| :---: |
| <img src=".github/images/overview.png" alt="Overview" width="100%" /> |

### Archive tasks

Each task shows its mailbox, status, folder and message counts, a size-based progress bar, current folder and failure count. Expand per-folder progress, multi-select completed tasks for batch import into Foxmail / Foxmail package download, inspect continue logs, pause / resume / cancel / continue / delete tasks or download packages; tasks interrupted by service stop or restart stay resumable and produce the final archive only after Continue completes.

| Archive tasks |
| :---: |
| <img src=".github/images/archive-tasks.png" alt="Archive tasks" width="100%" /> |

### Mail browsing and full-text search

- The folder tree of an archive appears on the left; paginated messages for the selected folder on the right.
- Click a message to view its body (HTML rendered in a sandboxed iframe), attachments and the original `.eml` download.
- Switch to "Search all archives" to search by mailbox, keyword, subject, sender, recipient, attachment name and sent/received date ranges.
- Results support per-message checkboxes and Select all (selects every result matching the current search, selection kept across pages); clicking Download selected opens the system folder picker (Chrome/Edge use the File System Access API directly) and writes the selected `.eml` files into that folder.
- Matched keywords and body snippets are highlighted.

| Mail browsing · Folder tree | Mail browsing · Search all archives |
| :---: | :---: |
| <img src=".github/images/browse-folders.png" alt="Mail browsing · Folder tree" width="100%" /> | <img src=".github/images/browse-search.png" alt="Mail browsing · Search all archives" width="100%" /> |

### Vault and Foxmail ingest

Foxmail Accounts and Vault Backups list local and backed-up account directories, with archive, restore, rename, delete, reveal, copy command and folder statistics. Ingest into Foxmail supports selecting/selecting all accounts for automatic batch ingest, or starting a local read-only IMAP server for manual account setup in Foxmail.

| Foxmail accounts | Vault backups | Ingest into Foxmail |
| :---: | :---: | :---: |
| <img src=".github/images/foxmail-accounts.png" alt="Foxmail accounts" width="100%" /> | <img src=".github/images/backups.png" alt="Vault backups" width="100%" /> | <img src=".github/images/ingest-foxmail.png" alt="Ingest into Foxmail" width="100%" /> |

## What it does

### Core capabilities

| Capability | Description |
| --- | --- |
| Mailbox preflight | Read-only IMAP statistics per folder: message count, total size and oldest date, plus estimated total size and duration; selected folders can be carried into a task |
| Archive tasks | Serial task queue with parallel connections inside one task; size-based and per-folder progress; pause, resume, cancel, continue (password required again), recovery after service restart, resume from downloaded files and a 2% failure tolerance |
| Archive packages | Layered zip (`.eml` files + `归档结构.json` + `邮件清单.csv` + import guide), Foxmail profile package (account directories; download zip or save to the vault for ingest) |
| Import into Foxmail | On macOS, generate accounts under `Profiles/` and restart Foxmail; on Windows or macOS download the Foxmail package, save it to the vault and import via Ingest into Foxmail |
| Batch archive | Paste a list of mailboxes with a shared password; per-line passwords, deduplication and per-line skip reasons; mailboxes run one at a time |
| Mail browsing / search | Browse archived mail in an expandable original folder tree, preview bodies and attachments (images fit the pane width and can be clicked to zoom); real-time full-text search within the current mailbox plus conditional search across all archived mailboxes |
| Vault collection | Pull a whole mailbox from IMAP into a Foxmail account directory; folder statistics first, then parallel download over `MAIL_WORKERS` (default 4) connections; per-account and per-folder progress; multi-job concurrency, per-job stop, resume after interruption, per-account or all-account resume and elapsed time |
| Foxmail accounts / Vault | Scan Foxmail data directories and the vault; archive, restore, rename, delete, reveal and copy command; Windows maintains `FMStorage.list` byte-for-byte |
| Ingest into Foxmail | Built-in read-only IMAP server (default `127.0.0.1:143`) and automatic batch ingest: macOS copies accounts directly into `Profiles/`; Windows uses the built-in template to create non-SSL local accounts and lets Foxmail receive mail automatically; manual mode lets Foxmail create an IMAP account; the read-only service never modifies the vault |
| Operation log / Settings | History of collect, archive, restore, delete and rename, with search, time/action filters, detail JSON, XLSX / XLS / CSV / TXT export and clear; configure archive directory, archive roots (auto-scan and register external zips in `catalog.db`), vault directory and Foxmail data directory |

### Pages

| Group | Page | Purpose |
| --- | --- | --- |
| Overview | Overview | Archive, vault and Foxmail summary, directory paths, recent operations |
| Archive | Preflight | Count-only inspection to pick folders |
| Archive | Archive Tasks | Submit tasks, live progress, multi-select batch import/download, continue logs, pause/resume/cancel/continue |
| Archive | Batch Archive | Submit a list of mailboxes and inspect per-line results |
| Archive | Mail Browse | Folder browsing, body preview, cross-mailbox search |
| Vault | Vault Collect | Collect mailboxes into Foxmail account directories |
| Vault | Foxmail Accounts | Accounts under local `Profiles/` or `Storage/` and archive action |
| Vault | Vault Backups | Restore, rename, delete and reveal backed-up accounts |
| Vault | Ingest into Foxmail | Select/select all accounts and batch ingest automatically; start/stop the read-only IMAP service, eligible accounts and live log |
| System | Operation Log | Collect/archive/restore/delete/rename history |
| System | Settings | Directory configuration and archive root management |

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

1. The browser talks to `127.0.0.1:8765`. The frontend listens to `/api/events` SSE events (`task-updated`, `collect-updated`, `push-log`, `vault-changed`, `index-updated`) and refreshes queries.
2. Archive tasks run one at a time on a single queue, while each task runs `MAIL_WORKERS` IMAP connections sharing a batch queue:
   - planning enumerates folders, UIDs and sizes, then splits work into batches of at most 8 MB / 200 messages
   - existing `.eml` files whose UID prefix is already present count as done for resume
   - downloads use `UID FETCH (UID BODY.PEEK[])` so server-side seen flags stay untouched
   - shared progress is flushed to SQLite every 1.5 seconds and pushed over SSE
3. After downloads finish, the work directory receives `归档结构.json`, `邮件清单.csv` and the import guide, then is zipped and removed. On success the search index is built asynchronously.
4. Manually cancelling a task packs downloaded messages into `*_已取消.zip`; failures or service stop/restart interruptions keep the work directory for Continue, and interruption never produces a cancelled zip — after restart click Continue and re-enter the password to keep downloading, and the final archive is produced only on completion; continuing a completed task with missing messages first extracts the old zip and re-fetches only missing UIDs.
5. Vault collection mechanics:
   - Each job runs its accounts one at a time while multiple jobs may run concurrently, and the same mailbox is never executed by two running jobs at once.
   - Writes into `.collect-<mailbox>.partial`, then renames on success; a single account downloads queued batches over `MAIL_WORKERS` (1–8, default 4) IMAP connections in parallel while Foxmail index writes stay serialized; each written message commits the temporary account database transaction, so interruption keeps committed progress.
   - Job state is saved to `data/collect_jobs.json` (without passwords); only unfinished/interrupted jobs are kept while completed and failed jobs are not written, so after a service restart only unfinished jobs are restored (in multi-mailbox jobs completed/failed mailboxes keep their statuses while running/queued mailboxes become resumable), committed progress is read from `.partial` directories; leftover `.partial` directories still produce recoverable jobs.
   - After stopping, click Resume on an account card or Resume All on the job to continue in the original job after re-entering the password; no new job is created.
   - After stopping or restoring an interrupted job on startup, the job card shows Delete All and resumable account cards show Delete; confirming removes the job/account record and cleans the matching `.collect-<mailbox>.partial` directory while completed backup accounts stay untouched.
   - Failed mailbox cards also show a Delete button; clicking it removes that failed mailbox (and the job if no accounts remain) and its `.partial` directory immediately without a confirmation dialog, and no Delete All button is shown on the job card for this case.
6. Foxmail for Mac account directories are produced by `foxmailprofile`: schema comes from a local template profile when available, otherwise the built-in schema; messages are stored at `Mail/(mailid>>5 &31)/(mailid &31)/<mailid>.mail`.
7. Ingest into Foxmail supports selecting/selecting all accounts for automatic batch ingest:
   - macOS: copy backup directories directly into Foxmail `Profiles/` and restart Foxmail.
   - Windows: create non-SSL local IMAP account shells under `Storage/<original email>/` from the embedded template (directory, `FMStorage.list` and internal email fields use the original address when it fits; oversized addresses fall back to a transparent internal alias), register them in `FMStorage.list`, start the read-only IMAP service and let Foxmail receive mail automatically.
   - Accounts already present in the Foxmail account directory show an “already exists” badge (界面显示「该账号已存在」) and their checkboxes are disabled; the batch ingest result is kept in backend memory across navigation/refresh, cleared on service restart and replaced by the next ingest.
   - Manual mode: still starts the read-only IMAP service; `imapserver` reads `messages.db` and `Mail/` by backup directory name or alias and never writes files.
8. Archive/restore on Windows quits Foxmail when needed and registers or removes accounts in `FMStorage.list` byte-for-byte; macOS identifies accounts by the presence of `messages.db`. On Windows, macOS-format backups in the vault (such as tool-collected accounts) cannot be restored directly; the UI disables restore and directs users to Ingest into Foxmail.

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
3. Click "Archive selected folders", confirm mailbox, password and selection, then click "Start archive" and watch progress under Archive Tasks.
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

- Extract to any writable directory (e.g. `D:\FoxmailArchive\`); it contains `foxmail-archive.exe` and `使用说明.txt`.
- Double-click to run; arguments: `foxmail-archive.exe --port 9000 --no-browser`.
- Data lives at `<program>\data`, archives at `<program>\archive` and the vault defaults to `<program>\backup`; move those directories together with the program.
- If the port is busy the program picks the next free port and prints the URL in the launch window; startup logs also show the OS, vault directory, account directory and registry (or a prompt to configure the directory when not detected).
- Back up `data\`, `archive\` and `backup\`; upgrading means replacing the exe and keeping the data directory.

### macOS package

- Extract to get `foxmail-archive`, `启动.command` and `使用说明.txt`.
- Double-click `启动.command` to run the binary in Terminal and open the browser; or run `./foxmail-archive --port 9000`.
- Data lives at `data/` next to the binary; keep the location writable.
- Import into Foxmail requires Foxmail for Mac to be installed and have signed in at least once; Ingest into Foxmail works on both platforms.

### Build from source

```bash
# Requires Go 1.20.14 (or the same 1.20.x patch line) and Node.js 20+
# Windows x64 package
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-win.sh

# macOS amd64 / arm64 packages
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-mac.sh
```

- Both scripts run `npm ci && npm run build` to generate `internal/webui/dist/`, then cross-compile with `CGO_ENABLED=0`.
- Build metadata is injected via `-ldflags -X` into `foxmail-archive/internal/buildinfo` (`Version` / `Commit` / `BuildDate`): the scripts write `v${VERSION}`, the short commit hash and an Asia/Shanghai build time, visible via `foxmail-archive version`, startup logs and `/api/health`.
- Pushing a `v*` tag runs `.github/workflows/build.yml`, which tests, builds three packages, generates `SHA256SUMS` and publishes a GitHub Release.
- A manual `workflow_dispatch` only uploads workflow artifacts without creating a Release; versions containing `alpha/beta/rc/pre` are marked as prereleases.

### Data directory and upgrades

- Runtime data: `data/tasks.db` (tasks, retries, folder progress), `data/mail_search.db` (search index), `data/settings.json`, `data/vault.json`, `data/collect_jobs.json` (collect job state without passwords), `data/logs/`.
- Archives and vault: `archive/<mailbox>/<mailbox>_<timestamp>.zip`; the vault directory defaults to `<program>/backup` and can be changed in Settings.
- To upgrade or move machines, copy the whole program directory including `data/` and `archive/`. On first start a new version backs up legacy data into `data/backup-v1-<time>/` before running additive migrations.

## Security boundary

- The tool is for local single-machine use and has **no login system**; HTTP listens on `127.0.0.1` by default. Do not expose it with `--host 0.0.0.0` to a LAN or the internet.
- All write requests require the `X-Foxmail-Archive: 1` header; `Host` and `Origin` are validated to block cross-site requests from other web pages.
- Mailbox passwords / app passwords exist only in memory during the request and task lifetime: they are never written to databases, archive zips, logs, `vault.json` or Foxmail configuration; they are dropped when tasks finish, fail or are cancelled.
- Vault directories containing Windows Foxmail accounts may include plaintext / near-plaintext credentials in `Account.rec0`; treat the vault as sensitive data and reset passwords after archiving offboarding accounts.
- The read-only IMAP ingest service neither modifies the vault nor Foxmail's data directory; every mutating IMAP command is rejected.
  - Windows automatic batch ingest quits Foxmail, creates local IMAP account directories and registers them in `FMStorage.list` under the original email (create-only, never overwrite real accounts); legacy alias accounts are migrated automatically; before opening Foxmail the new account is set as the active account so its inbox loads automatically (other folders remain on-demand).
  - macOS automatic batch ingest copies selected backup directories into `Profiles/`.
- There is no "write back to IMAP" feature: archiving and backup never write messages to a mailbox server.
- Logs and error messages never include password fields; continuing a task requires entering the mailbox password again.

## API summary

All endpoints live under `/api`. Success responses are `{ "ok": true, "data": ... }`; failures are `{ "ok": false, "error": { "code", "message" } }`. Non-GET/HEAD requests must include `X-Foxmail-Archive: 1`.

| Group | Paths |
| --- | --- |
| System | `GET /api/health` (includes `version` / `commit` / `build_date`), `GET /api/stats` (completed tasks, archived mail count, actual package size, latest archive time, running tasks), `GET /api/overview` (includes `accounts_dir_name` / `profiles_dir` / `storage_list`), `GET/PUT /api/settings` (`foxmail_root_auto` returns the auto-detected root when unset), `GET /api/events` (SSE) |
| Preflight | `POST /api/probe` |
| Archive tasks | `GET/POST /api/archive/tasks`, `POST /api/archive/tasks/batch`, `GET /api/archive/tasks/{id}`, `POST /api/archive/tasks/{id}/{pause\|resume\|cancel\|retry\|reveal\|delete}`, `GET /api/archive/tasks/{id}/{folders\|retries}`, `GET /api/archive/tasks/{id}/download?kind=zip\|foxmail`, `GET /api/archive/foxmail-package?ids=<id1,id2>` (Foxmail package download), `POST /api/archive/foxmail-package/save` (save selected account directories directly into the vault) |
| Archive roots | `GET/POST /api/archive/roots`, `POST /api/archive/roots/cleanup` (auto-scans zips into `<root>/catalog.db` after registration/cleanup) |
| Import into Foxmail | `POST /api/archive/import-foxmail` (macOS only) |
| Browse | `GET /api/browse/tasks`, `GET /api/browse/tasks/{id}/{folders\|mails\|mail\|raw}`, `GET /api/browse/tasks/{id}/attachment?folder=...&name=...&index=N`, `POST /api/browse/download` (save selected search results by `task_id`/`folder`/`name`; with `dest_dir` writes `.eml` files directly into the folder, without it returns a zip), `POST /api/browse/pick-folder` (fallback native folder picker for browsers without File System Access API) |
| Search | `GET /api/search` (`q`, `subject`, `body`, `sender`, `recipient`, `attachment`, repeatable `mailbox`, `sent_from/to`, `received_from/to`, `page`, `size`; results include `snippet` for highlighting) |
| Vault | `GET /api/vault/state`, `POST /api/vault/reveal`, `POST /api/vault/events/clear`, `POST /api/vault/accounts/{archive\|restore\|delete\|rename}`, `POST /api/vault/foxmail/{quit\|open}` |
| Collect | `POST /api/vault/collect` (`emails`/`text`, `password`, `host`, `port`, `restart`; multiple batches may run concurrently), `POST /api/vault/collect/resume` (`id`, `emails`, `password`; continue selected mailboxes in the original job), `GET /api/vault/collect/status` (`running`, `job`, `recent`), `POST /api/vault/collect/cancel` (`id` stops a specific job; omitting `id` stops the latest running job), `POST /api/vault/collect/delete` (`id`, optional `emails`; delete a stopped/interrupted job or selected mailboxes and clean `.collect-<mailbox>.partial` dirs) |
| Ingest | `GET /api/push/state`, `POST /api/push/start`, `POST /api/push/stop`, `POST /api/push/ingest` (`accounts`, `port`, `password`; automatic batch ingest by platform) |

See [docs/使用指南.md](docs/使用指南.md) for parameters and workflows.

## Database

| Storage | Description |
| --- | --- |
| `data/tasks.db` · `tasks` | Archive tasks: mailbox, IMAP host/port, status (0 queued / 1 running / 2 done / 3 failed / 4 paused / 5 cancelled), message counts, sizes, archive path, estimates, error message and Foxmail import info |
| `data/tasks.db` · `retries` | Retry records for messages, batches and saves |
| `data/tasks.db` · `task_folders` | Per-folder totals: messages, done messages, total bytes and done bytes |
| `data/tasks.db` · `schema_migrations` | Applied migration versions |
| `data/mail_search.db` · `mail_search` | Search index metadata: task, mailbox, folder, file name, dates, sender, recipients, subject, attachments, size |
| `data/mail_search.db` · `mail_search_fts` | FTS5 full-text index (subject / sender / recipients / body / attachments); queries also use `LIKE` substring matching |
| `data/mail_search.db` · `mail_search_meta` | Search index metadata (`index_version`); existing indexes are rebuilt once at startup after indexing rules such as attachment detection change |
| `data/settings.json` | `archive_dir` default archive directory and `archive_roots` registered roots |
| `<archive root>/catalog.db` · `archives` | Scan registry for zips under archive roots: `id`, `mailbox`, `zip_path`, `zip_size`, `updated_at`; external zips not yet linked to a task get a synthetic `root_<sha1>` task for browsing and search |
| `data/vault.json` | `backup_dir`, `foxmail_root` and up to 300 `events` records; unknown keys are preserved |
| `data/collect_jobs.json` | Vault collection job state (up to 20 recent jobs with accounts, progress and errors, without passwords); after restart unfinished jobs are restored and committed progress is read from `.collect-<mailbox>.partial` under the vault |
| Foxmail account dir | `messages.db` (index and `mail_fts`), `Mail/<a>/<b>/<id>.mail`, `config/key_value.db`, `.mail_archive.json` |
| Windows `FMStorage.list` | Foxmail account registry, updated byte-for-byte preserving original line endings and encoding |

## FAQ

### Login is rejected — what should I check?

Tencent Exmail returns the same kind of rejection for a wrong password, disabled account, IMAP not enabled and too many login attempts. Check in this order:

- Use the shared reset password or an app password generated in the mailbox admin console
- Make sure the account is not disabled; disabled accounts cannot log in via IMAP
- Make sure IMAP is enabled in the mailbox admin console
- Wait a moment and retry; avoid repeated failed logins in a short period

### Which browsers work on Windows 7?

The last mainstream browsers for Windows 7 are Chrome 109, Edge 109 and Firefox 115 ESR. IE11 cannot run the modern frontend (Vite 5 + React 18); use one of those browsers.

### The ingesting account does not appear in Foxmail?

- Verify the IMAP account settings: server `127.0.0.1`, the port shown in the page, **SSL unchecked**, account name equal to a directory listed under "accounts available for ingest", password equal to the displayed password.
- If Foxmail reports that Tencent Enterprise Mail accounts cannot use non-SSL login and SSL cannot be unchecked: when adding the account manually, use a placeholder address such as `wanhoujun@local.test` for the email account; the read-only service falls back to matching by the local part before `@`. Alternatively use automatic batch ingest.
- Windows automatic batch ingest requires the default local password `foxmail`; Storage directories and `FMStorage.list` use the original email address. `Account.rec0` fields also use it when it fits; only oversized addresses fall back to a transparent internal alias that is not shown in the UI or logs.
- Ingested mail arrives as a new account; it does not merge into an existing account with the same name in Foxmail. Prefer the listed directory names.
- If port 143 is taken, change it to e.g. 1143 in the page, restart the service and update the port in Foxmail.

### Why does completion say "N messages missing"?

When the server repeatedly fails on individual messages (damaged attachments, per-message timeout, malformed headers), those messages are skipped. If failures stay within the 2% tolerance the task is still marked complete. Click Continue, re-enter the password and already downloaded messages are skipped so only missing parts are fetched.

### Can archives be imported into Foxmail / Outlook?

- The layered zip keeps `.eml` files per folder; create matching folders in Outlook / Foxmail and import them manually.
- On macOS use Import into Foxmail, or download the Foxmail package and extract directories into `Profiles/`.
- On Windows download the Foxmail package and save it to the vault (or extract it into the vault), then use Ingest into Foxmail.

### What is `mail_fts` in generated account directories?

When generating a Foxmail account directory the tool tries FTS3, then `fts5(docid UNINDEXED, subject, "from", "to", text)`, then a plain table. The pure-Go SQLite driver only ships FTS5, so the FTS5 compatibility mode is used by default; please report the Foxmail version if opening or searching fails.

### Which port does the console use?

`http://127.0.0.1:8765/` by default. If it is busy the program tries the next 20 ports and prints the actual URL at startup; use `--port` to pin one.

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

---

**If this project helps you, a Star is appreciated!**
