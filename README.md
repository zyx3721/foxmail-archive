<div align="center">

<h1>foxmail-archive</h1>

<p><b>离职邮箱归档与 Foxmail 备份库工具</b> — 邮箱预检 · 归档任务 · 全文检索 · 备份库采集 · 只读 IMAP 灌入</p>

<p><b>简体中文</b> · <a href="README.en.md">English</a></p>

- 形态：单个绿色可执行文件（内嵌 React 控制台），无需 Python / Node / 外部数据库
- 数据：任务库、检索索引、配置与备份库全部落在本机程序目录，密码不落盘
- 平台：Windows 7 SP1 64 位 / Windows 10 / 11 / macOS（Intel 与 Apple Silicon）

<p>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.20.14-00ADD8?logo=go&logoColor=white&labelColor=1f2937" alt="Go 1.20.14"></a>
  <a href="https://react.dev/"><img src="https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=white&labelColor=1f2937" alt="React 18"></a>
  <a href="https://www.sqlite.org/"><img src="https://img.shields.io/badge/SQLite-single%20file-003B57?logo=sqlite&logoColor=white&labelColor=1f2937" alt="SQLite"></a>
  <img src="https://img.shields.io/badge/Windows-7%20SP1%20x64-0078D6?labelColor=1f2937" alt="Windows 7 SP1 x64">
  <img src="https://img.shields.io/badge/macOS-amd64%20%7C%20arm64-111827?labelColor=1f2937" alt="macOS amd64 | arm64">
  <img src="https://img.shields.io/badge/%E6%9C%AC%E5%9C%B0-%E7%A6%BB%E7%BA%BF%E5%B7%A5%E5%85%B7-059669?labelColor=1f2937" alt="本地离线工具">
</p>

<p>
  <b><a href="#项目预览">项目预览</a></b> ·
  <a href="#它做什么">它做什么</a> ·
  <a href="#怎么工作">怎么工作</a> ·
  <a href="#技术栈">技术栈</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#部署">部署</a> ·
  <a href="#安全边界">安全</a> ·
  <a href="#api-摘要">API</a> ·
  <a href="#数据库">数据库</a> ·
  <a href="#常见问题">常见问题</a> ·
  <a href="#项目结构">项目结构</a> ·
  <a href="#文档">文档</a>
</p>

</div>

---

`foxmail-archive` 由 Go 编写的本地服务端与内嵌的 React 单页控制台组成，SQLite 使用纯 Go 驱动，**不需要 CGO、不需要 GCC、不需要任何运行时**。启动后默认监听 `127.0.0.1:8765` 并自动打开浏览器，所有操作都在本机完成。

## 项目预览

### 控制台

左侧导航分「概览 / 归档 / 备份库 / 系统」四组，实时进度通过 SSE 推送。

| 总览 |
| :---: |
| <img src=".github/images/overview.png" alt="总览" width="100%" /> |

### 归档任务

展示任务状态、进度、文件夹与封数；支持多选批量导入 / 下载 Foxmail 档案包、继续记录、暂停 / 恢复 / 取消 / 继续 / 删除 / 恢复已删除归档；中断任务继续完成后才生成正式归档包。

| 归档任务 |
| :---: |
| <img src=".github/images/archive-tasks.png" alt="归档任务" width="100%" /> |

### 邮件浏览与全文检索

- 支持按文件夹浏览、预览正文与附件、下载原始 `.eml`。
- 支持当前选中归档实时检索与跨全部归档条件检索，命中关键词与正文摘要高亮。
- 搜索结果可逐封勾选或全选全部结果，选择本机文件夹后直接保存 `.eml`（重名自动追加序号，不覆盖已有文件）。

| 邮件浏览 · 文件夹树 | 邮件浏览 · 搜索全部归档 |
| :---: | :---: |
| <img src=".github/images/browse-folders.png" alt="邮件浏览 · 文件夹树" width="100%" /> | <img src=".github/images/browse-search.png" alt="邮件浏览 · 搜索全部归档" width="100%" /> |

### 备份库与灌入 Foxmail

支持 Foxmail 账号与备份库账号的存档、还原、改名、删除、定位；支持自动批量灌入与只读 IMAP 服务。

| Foxmail 账号 | 备份库 | 灌入 Foxmail |
| :---: | :---: | :---: |
| <img src=".github/images/foxmail-accounts.png" alt="Foxmail 账号" width="100%" /> | <img src=".github/images/backups.png" alt="备份库" width="100%" /> | <img src=".github/images/ingest-foxmail.png" alt="灌入 Foxmail" width="100%" /> |

## 它做什么

### 核心能力

| 能力 | 说明 |
| --- | --- |
| 邮箱预检 | 只读统计各文件夹封数、体积与最早日期，可勾选后直接开始归档；预检结果可删除 |
| 归档任务 | 单队列串行、任务内多连接并行；支持暂停 / 恢复 / 取消 / 继续 / 重启恢复 / 断点续传与 2% 失败容差 |
| 归档产物 | 分层 zip（`.eml` + 结构与清单 + 导入说明）与 Foxmail 档案包（账号目录，可保存到备份库后灌入） |
| 导入 Foxmail | macOS 可一键生成 `Profiles/` 账号；Windows 复用本机只读 IMAP 批量灌入模板直接导入；两平台也可保存「Foxmail 档案」到备份库后灌入 |
| 批量归档 | 粘贴邮箱名单与统一密码，支持行内密码、去重与逐行跳过原因 |
| 邮件浏览 / 检索 | 文件夹树浏览、正文与附件预览、`.eml` 下载；当前选中归档与跨全部归档检索，关键词与摘要高亮 |
| 备份库采集 | 直连 IMAP 生成 Foxmail 账号目录，`MAIL_WORKERS` 并行，支持多任务、停止、续采与按账号删除 |
| Foxmail 账号 / 备份库 | 扫描本机与备份库账号，支持存档、还原、改名、删除、定位；Windows 自动维护 `FMStorage.list` |
| 灌入 Foxmail | 只读 IMAP 服务（`127.0.0.1:143`）与自动批量灌入；macOS 复制到 `Profiles/`，Windows 生成非 SSL 本地账号并自动收信 |
| 操作记录 / 设置 | 采集 / 存档 / 还原 / 删除 / 改名历史，支持筛选与 XLSX / XLS / CSV / TXT 导出；目录与归档根配置 |

## 怎么工作

```mermaid
flowchart TB
    subgraph UI["浏览器控制台（React SPA，内嵌 Go 二进制）"]
        P1["总览 / 预检 / 归档任务 / 批量归档"]
        P2["邮件浏览 / 统一检索"]
        P3["备份库采集 / Foxmail 账号 / 备份库 / 灌入 Foxmail / 设置"]
    end

    subgraph APP["foxmail-archive 本机服务（Go 1.20.14，CGO_ENABLED=0）"]
        HTTP["httpapi<br/>REST + SSE + 静态资源"]
        JOBS["archiver<br/>任务队列 / 多连接下载 / 打包"]
        VAULT["vault<br/>账号管理 / 采集作业"]
        PROF["foxmailprofile<br/>messages.db / Mail / key_value.db"]
        ENV["foxmailenv<br/>平台探测 / FMStorage.list / 进程"]
        IMAPS["imapserver<br/>只读 IMAP4rev1 子集"]
        INDEX["store<br/>tasks.db / mail_search.db / 清单"]
    end

    IMAP["企业邮 IMAP 服务器（TLS）"]
    DISK[("data/ archive/ tmp/")]
    BACKUP[("备份库目录")]
    FOX["Foxmail 客户端"]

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
    IMAPS -->|"只读打开"| BACKUP
    IMAPS <-->|"127.0.0.1:143"| FOX
```

1. 浏览器访问 `127.0.0.1:8765`，通过 `/api/events` 的 SSE 接收 `task-updated`、`collect-updated`、`push-log`、`vault-changed`、`index-updated` 事件。
2. 归档任务单队列串行，任务内按 `MAIL_WORKERS` 并行：按 8 MB / 200 封切批，`UID FETCH BODY.PEEK[]` 只读拉取；已有 `.eml` 自动跳过实现续传，完成后生成 zip 并异步建立检索索引。
3. 手动取消生成 `*_已取消.zip`；失败或服务中断保留工作目录，点击「继续」重新输入密码后只补抓缺失邮件，完成后才生成正式归档包。
4. 备份库采集写入 `.collect-<邮箱>.partial`，成功后改名；任务状态保存在 `data/collect_jobs.json`（不含密码），重启后恢复未完成任务；支持多任务并发、停止续采与删除。
5. 「灌入 Foxmail」：macOS 复制备份目录到 `Profiles/`；Windows 用模板创建非 SSL 本地 IMAP 账号并经只读 IMAP 服务让 Foxmail 自动收信；只读服务不回写任何文件。
6. Windows 存档 / 还原会退出 Foxmail 并按字节维护 `FMStorage.list`；Windows 下备份库中的 macOS 格式目录不能直接还原，需通过「灌入 Foxmail」导入。

### IMAP 容错摘要

| 参数 | 取值 |
| --- | --- |
| 并行连接 | `MAIL_WORKERS` 1~8，默认 4，归档任务与备份库采集共用；遇 `Too many simultaneous connections` 自动退回单连接 |
| 批次规划 | 每批不超过 8 MB / 200 封（归档任务与备份库采集一致） |
| 重试与退避 | 单封最多 5 次重新拉取、整批 3 次、断线最多重连 3 次，间隔 1~8 秒 |
| 熔断 | 任一连接连续 30 封失败即停止任务并提示继续续传 |
| 完成判定 | 失败数 ≤ 总封数 2% 判定完成，并保留失败计数提示“N 封没下到” |
| 超时 | 单次 socket 操作 300 秒；单任务完成后异步生成检索索引 |

### 只读 IMAP 服务摘要

| 项目 | 说明 |
| --- | --- |
| 监听 | `127.0.0.1:143`（可改端口，默认口令 `foxmail`） |
| 账号 | 备份库中含 `messages.db` 与 `Mail/` 的目录名；大小写不敏感，支持 `@` 前前缀回退匹配 |
| 只读保证 | SQLite 使用 `mode=ro&immutable=1` 打开；`APPEND/COPY/CREATE/DELETE` 返回 `NO`；`STORE` 不落盘 |
| 支持命令 | `CAPABILITY/NOOP/LOGOUT/ID/NAMESPACE/LOGIN/AUTHENTICATE/LIST/LSUB/XLIST/STATUS/SELECT/EXAMINE/UID SEARCH/UID FETCH/IDLE/CHECK/EXPUNGE/CLOSE/UNSELECT` 等 |
| FETCH 能力 | `UID/FLAGS/INTERNALDATE/RFC822.SIZE/RFC822/BODY[]/BODY.PEEK[]/BODY[HEADER]/BODY[HEADER.FIELDS]/BODY[TEXT]/BODY[section]<offset.length>/ENVELOPE/BODYSTRUCTURE` |
| 状态与日志 | 统计登录数、取信数、传输字节与错误数；最近 300 行日志经 SSE 推送到页面 |

## 技术栈

| 层 | 选型 |
| --- | --- |
| 后端 | Go 1.20.14（Windows 7 兼容上限）、标准库 `net/http`、自研 IMAP 客户端与 IMAP 服务端子集 |
| 存储 | `modernc.org/sqlite v1.27.0`（纯 Go，无 CGO）、SQLite WAL、FTS5 检索索引 |
| 邮件解析 | 标准库 `net/mail`、`mime/multipart` + `golang.org/x/text v0.14.0`（GBK/GB18030 解码） |
| 前端 | React 18.3、TypeScript 5、Vite 5、TanStack Query 5、Tailwind CSS 3.4（Chrome 109 兼容） |
| 平台 | Windows `windows/amd64`、macOS `darwin/amd64` / `darwin/arm64`；`CGO_ENABLED=0` 交叉编译 |
| 打包发布 | 内嵌前端产物 `go:embed`；`scripts/build-win.sh`、`scripts/build-mac.sh`；GitHub Actions `v*` 标签自动发布 Release |

## 快速开始

### 1. 直接使用发布包

| 平台 | 包 | 使用方式 |
| --- | --- | --- |
| Windows 7 SP1 64 位及以上 | `foxmail-archive_<版本>_windows_amd64.zip` | 解压到可写目录，双击 `foxmail-archive.exe` |
| macOS Intel | `foxmail-archive_<版本>_darwin_amd64.tar.gz` | 解压后双击 `启动.command` |
| macOS Apple Silicon | `foxmail-archive_<版本>_darwin_arm64.tar.gz` | 解压后双击 `启动.command` |

- 程序会在同目录创建 `data/`、`archive/`、`backup/`、`tmp/`；备份库默认使用 `backup/`，可在「设置」改为其他绝对路径；**不要解压到 `C:\Program Files`** 等不可写目录。
- 启动后自动打开浏览器到 `http://127.0.0.1:8765/`；使用期间请保持终端窗口开启，关闭窗口或按 `Ctrl+C` 停止服务。
- Win7 浏览器建议使用 Chrome 109 / Edge 109 或 Firefox 115 ESR；macOS 首次打开若被 Gatekeeper 拦截，右键 `启动.command` → 打开，或执行 `xattr -dr com.apple.quarantine .`。

### 2. 首次使用流程

1. 打开「设置」，确认默认归档目录与备份库目录（默认 `<程序目录>/backup`，可改为其他绝对路径）；Foxmail 数据目录未配置时会自动探测，也可手动填写。
2. 进入「邮箱预检」，填写邮箱地址、密码 / 客户端授权码与 IMAP 服务器（腾讯企业邮默认 `imap.exmail.qq.com:993`），勾选要归档的文件夹。
3. 点击「按所选开始归档」，自动跳转到「归档任务」并直接开始归档，在「归档任务」查看实时进度。
4. 完成后下载分层 zip 或「Foxmail 档案」（可下载 zip 或直接保存到备份库后再灌入 Foxmail）；也可在「邮件浏览」直接查看、勾选保存到本地文件夹与全文检索（命中关键词高亮）。
5. 需要长期保管账号时，使用「备份库采集」生成账号目录，或到「Foxmail 账号」把已有账号存档；查看时再还原，或用「灌入 Foxmail」让 Foxmail 自己收信。

### 3. 命令行

```text
foxmail-archive [serve] [--port 8765] [--host 127.0.0.1] [--no-browser] [--data-dir DIR]
foxmail-archive collect --out <备份库目录> --password <统一密码> [--host imap.exmail.qq.com] [--port 993] [--restart] <邮箱...>
foxmail-archive imapd --backup <备份库目录> [--port 143] [--password foxmail]
foxmail-archive version
```

完整操作说明见 [docs/使用指南.md](docs/使用指南.md)。

## 部署

### Windows 绿色包

- 解压到任意可写目录，包含 `foxmail-archive.exe` 与 `使用说明.txt`；数据、归档、备份库默认位于程序目录下 `data/`、`archive/`、`backup/`。
- 端口被占用时自动向后寻找可用端口并打印实际地址；升级替换 exe 并保留原数据目录。
- 长期保留请将 `data/`、`archive/`、`backup/` 纳入备份。

### macOS 包

- 解压后包含 `foxmail-archive`、`启动.command` 与 `使用说明.txt`；双击 `启动.command` 启动。
- 若被 Gatekeeper 拦截，右键 `启动.command` → 打开，或执行 `xattr -dr com.apple.quarantine .`。
- 「导入 Foxmail」macOS 与 Windows 均可用：macOS 直接写入本机 `Profiles/`，Windows 复用本机只读 IMAP 批量灌入模板；「灌入 Foxmail」跨平台可用。

### 从源码构建

```bash
# 需要 Go 1.20.14（或同一 1.20.x 补丁版）与 Node.js 20+
# Windows x64 绿色包
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-win.sh

# macOS amd64 / arm64 包
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-mac.sh
```

- 脚本先执行 `npm ci && npm run build` 生成 `internal/webui/dist/`，再交叉编译并注入 `Version` / `Commit` / `BuildDate`。
- 推送 `v*` 标签由 `.github/workflows/build.yml` 自动测试、打包并创建 GitHub Release；手动 `workflow_dispatch` 仅上传 artifact。

### 数据目录与升级

- 运行时数据：`data/tasks.db`（任务/重试/文件夹进度）、`data/mail_search.db`（检索索引）、`data/settings.json`、`data/vault.json`、`data/collect_jobs.json`（采集任务状态，不含密码）、`data/logs/`。
- 归档与备份：`archive/<邮箱>/<邮箱>_<时间>.zip`；备份库目录默认 `<程序目录>/backup`，可在设置修改。
- 升级或迁移机器时，复制整个程序目录（含 `data/` 与 `archive/`）即可；首次启动新版本会自动备份旧数据文件到 `data/backup-v1-<时间>/` 并执行兼容迁移。

## 安全边界

- 单机离线工具，无登录体系；HTTP 默认只监听 `127.0.0.1`，请勿使用 `--host 0.0.0.0` 暴露。
- 写请求要求 `X-Foxmail-Archive: 1` 并校验 `Host` / `Origin`，防止跨站请求。
- 邮箱密码 / 授权码只在请求与任务运行期间存在于内存，不写入数据库、归档 zip、日志、`vault.json` 或 Foxmail 配置。
- 备份库中的 Windows Foxmail 账号目录可能含明文口令，请按敏感数据保管。
- 只读 IMAP 服务不修改备份库与 Foxmail 数据目录，写类命令均被拒绝；Windows 自动灌入只新增本地 IMAP 账号，不覆盖已有真实账号。
- 不提供「回写 IMAP」能力，始终不向邮箱服务器写入邮件。

## API 摘要

所有接口位于 `/api` 下，成功返回 `{ "ok": true, "data": ... }`，失败返回 `{ "ok": false, "error": { "code", "message" } }`。非 GET/HEAD 请求必须携带请求头 `X-Foxmail-Archive: 1`。

| 分组 | 路径 |
| --- | --- |
| 系统 | `GET /api/health`、`GET /api/stats`、`GET /api/overview`、`GET/PUT /api/settings`、`GET /api/events`（SSE） |
| 预检 | `GET/DELETE /api/probe/state`、`POST /api/probe` |
| 归档任务 | `GET/POST /api/archive/tasks`、`POST /api/archive/tasks/batch`、`GET /api/archive/tasks/{id}`、`POST /api/archive/tasks/{id}/{pause\|resume\|cancel\|retry\|reveal\|delete}`、`GET /api/archive/tasks/{id}/{folders\|retries}`、`GET /api/archive/tasks/{id}/download?kind=zip\|foxmail`、`GET /api/archive/foxmail-package?ids=<id1,id2>`、`POST /api/archive/foxmail-package/save` |
| 已删除归档 | `GET /api/archive/deleted`、`POST /api/archive/deleted/restore` |
| 归档根 | `GET/POST /api/archive/roots`、`POST /api/archive/roots/cleanup` |
| 导入 Foxmail | `POST /api/archive/import-foxmail`（macOS / Windows） |
| 浏览 | `GET /api/browse/tasks`、`GET /api/browse/tasks/{id}/{folders\|mails\|mail\|raw}`、`GET /api/browse/tasks/{id}/attachment?folder=...&name=...&index=N`、`POST /api/browse/pick-folder`、`POST /api/browse/download`（保存到所选目录，或省略 `dest_dir` 返回 zip） |
| 检索 | `GET /api/search`（关键词、字段、`task_id` / 邮箱、时间范围与分页；结果含 `snippet`） |
| 备份库 | `GET /api/vault/state`、`POST /api/vault/reveal`、`POST /api/vault/events/clear`、`POST /api/vault/accounts/{archive\|restore\|delete\|rename}`、`POST /api/vault/foxmail/{quit\|open}` |
| Foxmail 进程 | `GET /api/foxmail/status`（轻量查询 Foxmail 是否运行；前端每 5 秒轮询，服务端 1 秒合并缓存） |
| 采集 | `POST /api/vault/collect`、`POST /api/vault/collect/resume`、`GET /api/vault/collect/status`、`POST /api/vault/collect/cancel`、`POST /api/vault/collect/delete` |
| 灌入 | `GET /api/push/state`、`POST /api/push/start`、`POST /api/push/stop`、`POST /api/push/ingest` |

完整参数与操作流程见 [docs/使用指南.md](docs/使用指南.md)。

## 数据库

| 存储 | 说明 |
| --- | --- |
| `data/tasks.db` | `tasks` / `task_folders` / `retries` / `deleted_archives` / `schema_migrations`：任务、文件夹进度、重试、删除归档快照与迁移记录 |
| `data/mail_search.db` | `mail_search` / `mail_search_fts` / `mail_search_meta`：检索元数据、FTS5 索引与索引版本 |
| `data/settings.json` | 归档目录与归档根配置 |
| `<归档根>/catalog.db` | 归档根下 zip 扫描登记；外部 zip 生成 `root_<sha1>` 合成任务 |
| `data/vault.json` | 备份库、Foxmail 目录与最多 300 条操作记录 |
| `data/probe_state.json` | 最近一次预检状态、进度与结果（不含密码） |
| `data/collect_jobs.json` | 采集任务状态（不含密码），重启后恢复未完成任务 |
| Foxmail 账号目录 | `messages.db`、`Mail/<a>/<b>/<id>.mail`、`config/key_value.db`、`.mail_archive.json` |
| Windows `FMStorage.list` | 账号登记表，按字节追加 / 摘除，保留原换行与编码 |

## 常见问题

### 登录被拒绝怎么办？

核对统一密码或客户端授权码、账号是否停用、邮箱后台是否开启 IMAP；避免短时间内频繁失败登录。

### Win7 上浏览器要求？

使用 Chrome 109、Edge 109 或 Firefox 115 ESR；IE11 不支持。

### Foxmail 灌入后账号没出现？

确认接收服务器为 `127.0.0.1`、端口与页面一致、不勾 SSL、账号为页面列出的目录名、口令为页面显示值。自动批量灌入仅支持本机口令 `foxmail`；若 Foxmail 不支持非 SSL 登录，按页面说明使用占位地址或自动批量灌入。

### 为什么完成时显示“N 封没下到”？

个别邮件重试后仍无法获取；失败数在 2% 容差内任务仍判定完成，点击「继续」重新输入密码后只补抓缺失邮件。

### 归档后能否导入 Foxmail / Outlook？

- 分层 zip 解压后可在 Outlook / Foxmail 按目录手动导入 `.eml`。
- macOS 可用「导入 Foxmail」或把「Foxmail 档案」解压到 `Profiles/`。
- Windows 可直接用「导入 Foxmail」（自动写入备份库并复用本地只读 IMAP 灌入），也可把「Foxmail 档案」保存到备份库后通过「灌入 Foxmail」导入。

### 生成账号目录的 `mail_fts` 是什么？

按 FTS3 → `fts5(docid UNINDEXED, subject, "from", "to", text)` → 普通表回退；纯 Go SQLite 驱动只内置 FTS5，默认采用 FTS5 兼容模式。

## 项目结构

```text
foxmail-archive/
├── .github/workflows/build.yml   GitHub Actions：测试、Windows/macOS 打包、v* 标签自动 Release
├── cmd/foxmail-archive/          CLI 入口：serve / collect / imapd / version
├── internal/
│   ├── app/ config/ buildinfo/ logx/ events/  装配、路径配置、编译期版本信息、日志、SSE 事件总线
│   ├── store/                   tasks.db 迁移、检索索引、归档清单与分页
│   ├── imaputf7/ mailparse/     文件夹编码、MIME 解析与文件名清洗
│   ├── imapclient/              TLS IMAP 客户端与批量 FETCH
│   ├── archiver/                预检、任务队列、下载容错、打包与导入 Foxmail
│   ├── foxmailprofile/          Foxmail for Mac 账号目录生成与续采
│   ├── foxmailenv/              平台探测、FMStorage.list、进程、浏览器与内置 Windows 灌入模板
│   ├── vault/                   账号管理、备份库采集作业与事件
│   ├── imapserver/              只读 IMAP4rev1 子集服务
│   ├── httpapi/ webui/          REST/SSE/静态服务与内嵌前端构建产物
│   └── testsupport/imapstub/    测试用 TLS 假 IMAP 服务器
├── web/                         React 前端源码（Vite 5 + TS + Tailwind 3.4）
├── packaging/                   Windows/macOS 发布包附带的使用说明、启动脚本与 macOS 整目录备份脚本
├── docs/使用指南.md             详细使用指南
├── scripts/                     build-win.sh、build-mac.sh
├── README.md README.en.md LICENSE
└── 运行时生成：data/ archive/ tmp/ dist/；前端产物 internal/webui/dist/（已忽略）
```

## 本地验证

> 全新克隆或清理后，需先执行前端构建生成 `internal/webui/dist/`，再运行 Go 编译与测试；该目录已纳入 `.gitignore`，不随仓库提交。

```bash
# 前端：安装依赖、类型检查并生成 internal/webui/dist
cd web && npm ci && npm run build
cd ..

# 后端：格式、静态检查与全部测试
gofmt -l cmd internal
go vet ./...
go test ./...

# 发布打包（需要 Go 1.20.x；自动注入 buildinfo）
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-win.sh
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-mac.sh

# 查看编译期注入的版本 / Commit / 构建时间
dist/foxmail-archive.exe version
```

自动化测试覆盖：IMAP modified UTF-7、MIME 解码、检索索引、账号目录生成、`FMStorage.list`、只读 IMAP 协议与归档/采集端到端。

## 文档

| 文档 | 内容 |
| --- | --- |
| [docs/使用指南.md](docs/使用指南.md) | 详细使用指南：安装启动、每个页面的操作步骤、命令行、数据文件、排障与安全注意事项 |
| [README.en.md](README.en.md) | English README（与中文版章节对齐） |
| Obsidian `Projects/foxmail-archive/` | 需求分析总体方案与实施记录（个人知识库） |

## 版本历史

| 版本 | 发布日期 | 更新日志 |
| --- | --- | --- |
| [v3.0.0](verchanglog/v3.0.0.md) | 2026-12-25 | 预检持久化与预检结果管理、已删除归档恢复、Windows 归档记录导入 Foxmail、Foxmail 进程独立检测、备份库改名身份同步、账号配置块与大小缓存修复、日志统一与脱敏 |
| [v2.1.0](verchanglog/v2.1.0.md) | 2026-12-24 | 搜索结果批量保存与文件夹选择、关键词高亮、Foxmail 档案整合与备份库保存、继续记录完善、大图缩放拖动与全选性能优化 |
| [v2.0.0](verchanglog/v2.0.0.md) | 2026-12-23 | 批量灌入 Foxmail、原邮箱目录与旧别名迁移、采集并行与重启恢复、备份还原保护、总览缓存与日志界面优化 |
| [v1.0.0](verchanglog/v1.0.0.md) | 2026-12-23 | 首个正式版本：邮箱归档与预检、邮件浏览与全文检索、备份库采集与 Foxmail 账号管理、只读 IMAP 灌入、操作记录与设置 |

## 致谢

感谢以下开源项目：

- [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) — 纯 Go 实现的 SQLite 驱动
- [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) — GBK / GB18030 等字符集解码
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) — Windows 注册表等平台调用
- [React](https://react.dev/) / [Vite](https://vitejs.dev/) / [TanStack Query](https://tanstack.com/query) / [Tailwind CSS](https://tailwindcss.com/) — 前端控制台

## 许可证

本项目采用 [MIT License](LICENSE) 开源协议，可自由使用、复制、修改、合并、发布、分发、再许可与销售，只需在所有副本或重要部分中保留版权声明与许可声明。

## 联系方式

- **Email**：416685476@qq.com
- **GitHub Issues**：[zyx3721/foxmail-archive/issues](https://github.com/zyx3721/foxmail-archive/issues)
- **项目主页**：[github.com/zyx3721/foxmail-archive](https://github.com/zyx3721/foxmail-archive)

