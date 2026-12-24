<div align="center">

<h1>foxmail-archive</h1>

<p><b>离职邮箱归档与 Foxmail 备份库工具</b> — 邮箱预检 · 归档任务 · 全文检索 · 备份库采集 · 只读 IMAP 灌入</p>

<p><b>简体中文</b> · <a href="README.en.md">English</a></p>

把离职邮箱从“逐个登录 Foxmail 导出”变成 **本机浏览器里的一次批量归档与备份库管理**。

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

浏览器打开后进入左侧导航式控制台，分为「概览 / 归档 / 备份库 / 系统」四组，实时进度通过 SSE 推送，断线自动重连并降级轮询。顶部提供 Foxmail 运行控制、当前页刷新与浅色 / 深色主题切换。

- **概览**：已归档账号占比、打包体积、备份库与 Foxmail 账号统计、目录路径（含账号登记表）、四列最近操作与分平台「怎么用」引导；使用快照缓存与异步体积统计，首屏不阻塞在目录遍历。
- **归档**：邮箱预检、归档任务、批量归档、邮件浏览与统一检索。
- **备份库**：备份库采集、Foxmail 账号、备份库、灌入 Foxmail。
- **系统**：操作记录与设置。

| 总览 |
| :---: |
| <img src=".github/images/overview.png" alt="总览" width="100%" /> |

### 归档任务

展示每个任务的邮箱、状态、文件夹数与封数、按体积计算的进度条、当前文件夹与失败数；支持逐文件夹进度展开、多选已完成任务批量导入 Foxmail / 下载 Foxmail 档案包、查看继续记录、暂停 / 恢复 / 取消 / 继续 / 删除与下载各类归档包；服务停止或重启时任务保留为已中断，继续完成后才生成正式归档包。

| 归档任务 |
| :---: |
| <img src=".github/images/archive-tasks.png" alt="归档任务" width="100%" /> |

### 邮件浏览与全文检索

- 左侧为归档任务的文件夹树，右侧按文件夹分页列出邮件。
- 点击邮件即可查看正文（HTML 在沙箱 iframe 中渲染）、附件列表与原始 `.eml` 下载。
- 切换「搜索全部归档」后可按邮箱、全文关键词、主题、发件人、收件人、附件名与收发日期范围检索。
- 搜索结果支持逐封勾选与「全选」（选中当前搜索条件下的全部结果，跨页保留选择）。
- 点击「下载所选」后，Chrome / Edge 通过浏览器 File System Access API 直接弹出系统文件夹选择框并把所选 `.eml` 写入该文件夹；其他浏览器回退到本机文件夹选择框（重名自动追加序号，不覆盖已有文件）。
- 命中的关键词与正文摘要会高亮显示。

| 邮件浏览 · 文件夹树 | 邮件浏览 · 搜索全部归档 |
| :---: | :---: |
| <img src=".github/images/browse-folders.png" alt="邮件浏览 · 文件夹树" width="100%" /> | <img src=".github/images/browse-search.png" alt="邮件浏览 · 搜索全部归档" width="100%" /> |

### 备份库与灌入 Foxmail

「Foxmail 账号」与「备份库」分别列出本机与备份库中的账号目录，支持存档、还原、改名、删除、定位、复制命令与文件夹统计；「灌入 Foxmail」支持勾选/全选账号后自动批量灌入，也可启动本机只读 IMAP 服务由 Foxmail 手动新建账号收信。

| Foxmail 账号 | 备份库 | 灌入 Foxmail |
| :---: | :---: | :---: |
| <img src=".github/images/foxmail-accounts.png" alt="Foxmail 账号" width="100%" /> | <img src=".github/images/backups.png" alt="备份库" width="100%" /> | <img src=".github/images/ingest-foxmail.png" alt="灌入 Foxmail" width="100%" /> |

## 它做什么

### 核心能力

| 能力 | 说明 |
| --- | --- |
| 邮箱预检 | 只读连接 IMAP，统计每个文件夹的邮件数、体积与最早邮件日期，给出预估总大小与耗时；勾选文件夹后可一键带入归档任务 |
| 归档任务 | 单队列串行执行、单任务内部多连接并行；按体积计算进度与文件夹级进度；支持暂停、恢复、取消、继续（重新输入密码）、服务重启中断恢复、断点续传与失败 2% 容差 |
| 归档产物 | 分层 zip（`.eml` + `归档结构.json` + `邮件清单.csv` + 导入说明）、Foxmail 档案包（账号目录，可下载 zip 或保存到备份库后灌入） |
| 导入 Foxmail | macOS 可一键生成 `Profiles/` 账号并重启 Foxmail；Windows / macOS 均可下载「Foxmail 档案」保存到备份库后通过「灌入 Foxmail」导入 |
| 批量归档 | 一次粘贴一批邮箱与统一密码；支持行内单独密码、自动去重、逐行返回跳过原因；多个邮箱串行排队 |
| 邮件浏览 / 检索 | 按原文件夹树展开浏览归档邮件、预览正文与附件（图片自适应宽度并支持点击放大）；支持当前邮箱实时全文检索与跨全部已归档邮箱条件检索 |
| 备份库采集 | 直连 IMAP 把整个邮箱抓成 Foxmail 账号目录；先统计文件夹再按 `MAIL_WORKERS`（默认 4）多连接并行下载；显示账号与文件夹进度；支持多任务并发、任务内单独停止、中断后按账号或全部继续采集与耗时显示 |
| Foxmail 账号 / 备份库 | 扫描 Foxmail 数据目录与备份库目录，支持存档、还原、改名、删除、定位、复制命令；Windows 自动按字节维护 `FMStorage.list`；Windows 下 macOS 格式备份禁止直接还原并引导到灌入 Foxmail |
| 灌入 Foxmail | 内置只读 IMAP 服务（默认 `127.0.0.1:143`）与自动批量灌入：macOS 直接复制账号目录到 `Profiles/`，Windows 用内置模板生成非 SSL 本地账号并自动收取；已存在账号卡片禁用勾选；结果在页面切换/刷新后保留至服务重启或下次灌入；手动模式由 Foxmail 新建 IMAP 账号收信；只读服务不改备份库 |
| 操作记录 / 设置 | 记录采集、存档、还原、删除、改名历史，支持搜索、时间/操作筛选、详情 JSON、XLSX / XLS / CSV / TXT 导出与清空；配置归档目录、归档根（自动扫描登记外部 zip 并写入 `catalog.db`）、备份库目录与 Foxmail 数据目录 |

### 页面

| 分组 | 页面 | 作用 |
| --- | --- | --- |
| 概览 | 总览 | 归档、备份库与 Foxmail 概况，目录路径与最近操作 |
| 归档 | 邮箱预检 | 只统计不下载，挑选要归档的文件夹 |
| 归档 | 归档任务 | 提交任务、实时进度、多选批量导入/下载、继续记录、暂停/恢复/取消/继续 |
| 归档 | 批量归档 | 名单批量提交与逐行结果 |
| 归档 | 邮件浏览 | 文件夹浏览、正文预览、跨邮箱检索 |
| 备份库 | 备份库采集 | 批量采集邮箱为 Foxmail 账号目录 |
| 备份库 | Foxmail 账号 | 本机 `Profiles/` 或 `Storage/` 中的账号与存档入口 |
| 备份库 | 备份库 | 备份账号的还原、改名、删除与定位 |
| 备份库 | 灌入 Foxmail | 勾选/全选账号并自动批量灌入；只读 IMAP 服务启停、可灌账号与实时日志 |
| 系统 | 操作记录 | 采集/存档/还原/删除/改名历史 |
| 系统 | 设置 | 目录配置与归档根目录管理 |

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

1. 浏览器打开控制台，所有操作请求发送到 `127.0.0.1:8765`；前端通过 `/api/events` 的 SSE 接收 `task-updated`、`collect-updated`、`push-log`、`vault-changed`、`index-updated` 事件并刷新界面。
2. 归档任务进入单 worker 队列串行执行，单个任务内部按 `MAIL_WORKERS` 启动多条 IMAP 连接共享批次队列：
   - 规划阶段枚举文件夹、取 UID 与大小，按 8 MB / 200 封切批
   - 若工作目录已有对应 UID 前缀的 `.eml`，直接计为已完成，实现断点续传
   - 下载使用 `UID FETCH (UID BODY.PEEK[])`，不改变服务器上的已读状态
   - 共享进度按 1.5 秒节流写库，通过 SSE 推送
3. 下载结束后在工作目录写入 `归档结构.json`、`邮件清单.csv` 与导入说明，再打成 zip 并清理工作目录；成功后异步生成检索索引。
4. 手动取消任务时，已下载部分会打包成 `*_已取消.zip`；任务失败或服务停止/重启中断时保留工作目录供「继续」续传，且中断不会生成已取消包，重启后点击「继续」重新输入密码即可接着下载，完成后才生成正式归档包；对已完成但仍有少量失败的任务，继续会先解压旧 zip 再补抓缺失 UID。
5. 备份库采集相关机制：
   - 每个任务内部逐账号串行执行，可同时运行多个任务，同一邮箱不会同时在两个运行中任务里执行。
   - 写入临时目录 `.collect-<邮箱>.partial`，成功后改名为正式目录；单账号按批次队列使用 `MAIL_WORKERS`（1~8，默认 4）条 IMAP 连接并行下载，Foxmail 索引写入串行执行；每写入一封邮件即提交一次临时账号目录数据库事务，中断时保留已提交进度。
   - 任务状态保存到 `data/collect_jobs.json`（不含密码），只保留未完成/中断任务，已完成任务与失败任务不写入；服务重启后恢复未完成任务（多邮箱任务中已完成/失败邮箱保持不变，运行中/排队邮箱转为可继续），读取 `.partial` 目录的已提交进度；遗留的 `.partial` 目录仍会生成可继续的恢复任务。
   - 停止后可在账号卡片点击「继续采集」或点击「全部继续采集」，只需重新输入密码，并在原任务内继续，不新增任务。
   - 停止或服务重启恢复中断任务后，任务卡片显示「全部删除」、可继续账号卡片显示「删除」；确认后删除任务/账号记录并清理备份库下对应的 `.collect-<邮箱>.partial` 临时目录，已完成的备份账号不受影响。
   - 失败邮箱卡片右侧直接显示「删除」，点击后不弹确认框，立即删除该失败邮箱（任务无剩余账号时同时移除任务）及其 `.partial` 临时目录；这种情况下不在任务卡片右侧显示「全部删除」。
6. Foxmail for Mac 账号目录由 `foxmailprofile` 生成：`messages.db` 表结构优先读取本机模板库，否则使用内置表结构；邮件按 `Mail/(mailid>>5 &31)/(mailid &31)/<mailid>.mail` 落盘。
7. 「灌入 Foxmail」支持勾选/全选账号自动批量灌入：
   - macOS：直接复制备份目录到 Foxmail `Profiles/` 并重启 Foxmail。
   - Windows：使用内置模板在 `Storage/<原邮箱>/` 生成非 SSL 本地 IMAP 账号外壳（目录、`FMStorage.list` 与内部邮箱字段均优先使用原邮箱名；超长邮箱内部字段回退透明别名）并登记 `FMStorage.list`，再启动只读 IMAP 服务让 Foxmail 自动收取。
   - 已存在于 Foxmail 账号目录的账号卡片会显示「该账号已存在」并禁用勾选；批量灌入结果保存在后端进程内存中，切换页面/刷新保留，重启服务后清空，重新灌入会替换。
   - 手动模式：仍可启动只读 IMAP 服务，`imapserver` 按备份目录名或别名读取 `messages.db` 与 `Mail/`，不回写任何文件。
8. Windows 上的存档/还原会自动退出 Foxmail，并按字节在 `FMStorage.list` 中登记或摘除账号；macOS 上按目录内是否存在 `messages.db` 识别账号。Windows 下备份库中的 macOS 格式目录（如本工具采集账号）不能直接还原，页面禁用还原并引导到「灌入 Foxmail」。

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
3. 点击「按所选开始归档」，确认邮箱、密码与选区后点「开始归档」，在「归档任务」查看实时进度。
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

- 解压到任意可写目录（如 `D:\FoxmailArchive\`），目录结构包含 `foxmail-archive.exe` 与 `使用说明.txt`。
- 双击运行；参数示例：`foxmail-archive.exe --port 9000 --no-browser`。
- 数据目录固定为 `<程序目录>\data`，归档默认 `<程序目录>\archive`，备份库默认 `<程序目录>\backup`；移动程序时请连同这些目录一起移动。
- 端口被占用时会自动向后寻找可用端口，实际地址打印在启动窗口；启动日志还会显示操作系统、备份库目录，以及账号目录与账号登记表（未配置且未探测到时提示到界面设置）。
- 需要长期保留时，请把 `data\`、`archive\` 与 `backup\` 纳入备份；升级只需替换 exe 并保留原数据目录。

### macOS 包

- 解压后目录包含 `foxmail-archive`、`启动.command` 与 `使用说明.txt`。
- 双击 `启动.command` 会在终端运行二进制并自动打开浏览器；也可在终端执行 `./foxmail-archive --port 9000`。
- 数据目录同样固定为程序目录下 `data/`，请确保所在位置可写。
- 打开「导入 Foxmail」需要本机已安装 Foxmail for Mac 并登录过任意账号（用于复用数据库结构）；「灌入 Foxmail」跨平台可用。

### 从源码构建

```bash
# 需要 Go 1.20.14（或同一 1.20.x 补丁版）与 Node.js 20+
# Windows x64 绿色包
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-win.sh

# macOS amd64 / arm64 包
GO_BIN=/path/to/go1.20.14/bin/go VERSION=1.0.0 bash scripts/build-mac.sh
```

- 两个脚本都会先执行 `npm ci && npm run build` 生成 `internal/webui/dist/`，再以 `CGO_ENABLED=0` 交叉编译。
- 版本信息通过 `-ldflags -X` 注入 `foxmail-archive/internal/buildinfo` 的 `Version` / `Commit` / `BuildDate`：脚本自动写入 `v${VERSION}`、短 commit 与 Asia/Shanghai 构建时间，可用 `foxmail-archive version`、启动日志与 `/api/health` 查看。
- 推送 `v*` 标签后，`.github/workflows/build.yml` 会自动测试、构建 Windows 与 macOS 三个发布包、生成 `SHA256SUMS` 并创建 GitHub Release。
- 手动触发 `workflow_dispatch` 只上传构建产物 artifact，不创建 Release；版本号带 `alpha/beta/rc/pre` 时自动标记 prerelease。

### 数据目录与升级

- 运行时数据：`data/tasks.db`（任务/重试/文件夹进度）、`data/mail_search.db`（检索索引）、`data/settings.json`、`data/vault.json`、`data/collect_jobs.json`（采集任务状态，不含密码）、`data/logs/`。
- 归档与备份：`archive/<邮箱>/<邮箱>_<时间>.zip`；备份库目录默认 `<程序目录>/backup`，可在设置修改。
- 升级或迁移机器时，复制整个程序目录（含 `data/` 与 `archive/`）即可；首次启动新版本会自动备份旧数据文件到 `data/backup-v1-<时间>/` 并执行兼容迁移。

## 安全边界

- 本工具面向单机使用，**没有登录体系**；HTTP 默认只监听 `127.0.0.1`。请勿使用 `--host 0.0.0.0` 暴露到局域网或公网。
- 所有写请求要求 `X-Foxmail-Archive: 1` 请求头，并校验 `Host` / `Origin`，用于阻断其他网页对本机服务的跨站请求。
- 邮箱密码 / 授权码只在 HTTP 请求与任务运行期间存在于内存：不写入数据库、归档 zip、日志、`vault.json` 或 Foxmail 配置；任务完成、失败、取消后即丢弃。
- 备份库中如有 Windows 版 Foxmail 账号目录，`Account.rec0` 可能保存明文 / 近似明文口令；备份库请按敏感数据保管，离职账号归档后建议重置密码。
- 只读 IMAP 灌入服务不修改备份库与 Foxmail 数据目录，所有写类 IMAP 命令均被拒绝。
  - Windows「自动批量灌入」会退出 Foxmail 后新建本地 IMAP 账号目录并登记 `FMStorage.list`（只新增不覆盖已有真实账号）；旧版本别名账号自动迁移为原邮箱目录与登记；打开 Foxmail 前自动将新账号设为当前活动账号，启动后自动加载收件箱（其他文件夹由 Foxmail 按需加载）。
  - macOS 自动批量灌入会复制所选备份目录到 `Profiles/`。
- 不提供“回写 IMAP”能力：归档与备份始终不向邮箱服务器写入邮件。
- 所有日志与错误提示均不输出密码字段；点击“继续”时必须重新输入邮箱密码。

## API 摘要

所有接口位于 `/api` 下，成功返回 `{ "ok": true, "data": ... }`，失败返回 `{ "ok": false, "error": { "code", "message" } }`。非 GET/HEAD 请求必须携带请求头 `X-Foxmail-Archive: 1`。

| 分组 | 路径 |
| --- | --- |
| 系统 | `GET /api/health`（含 `version` / `commit` / `build_date`）、`GET /api/stats`（完成任务/累计封数/实际打包体积/最近归档/进行中任务）、`GET /api/overview`（含 `accounts_dir_name` / `profiles_dir` / `storage_list`）、`GET/PUT /api/settings`（未配置时 `foxmail_root_auto` 返回自动探测结果）、`GET /api/events`（SSE） |
| 预检 | `POST /api/probe` |
| 归档任务 | `GET/POST /api/archive/tasks`、`POST /api/archive/tasks/batch`、`GET /api/archive/tasks/{id}`、`POST /api/archive/tasks/{id}/{pause\|resume\|cancel\|retry\|reveal\|delete}`、`GET /api/archive/tasks/{id}/{folders\|retries}`、`GET /api/archive/tasks/{id}/download?kind=zip\|foxmail`、`GET /api/archive/foxmail-package?ids=<id1,id2>`（下载 Foxmail 档案包）、`POST /api/archive/foxmail-package/save`（把所选账号目录直接保存到备份库） |
| 归档根 | `GET/POST /api/archive/roots`、`POST /api/archive/roots/cleanup`（登记/清理后自动扫描 zip 并写入 `<归档根>/catalog.db`） |
| 导入 Foxmail | `POST /api/archive/import-foxmail`（仅 macOS 生效） |
| 浏览 | `GET /api/browse/tasks`、`GET /api/browse/tasks/{id}/{folders\|mails\|mail\|raw}`、`GET /api/browse/tasks/{id}/attachment?folder=...&name=...&index=N`、`POST /api/browse/download`（按所选搜索结果 `task_id`/`folder`/`name` 保存；传 `dest_dir` 时直接写入 `.eml` 到目标文件夹，不传时返回 zip）、`POST /api/browse/pick-folder`（不支持 File System Access API 的浏览器回退用本机文件夹选择框） |
| 检索 | `GET /api/search`（`q`、`subject`、`body`、`sender`、`recipient`、`attachment`、`mailbox` 可重复、`sent_from/to`、`received_from/to`、`page`、`size`；结果含 `snippet` 正文摘要供高亮） |
| 备份库 | `GET /api/vault/state`、`POST /api/vault/reveal`、`POST /api/vault/events/clear`、`POST /api/vault/accounts/{archive\|restore\|delete\|rename}`、`POST /api/vault/foxmail/{quit\|open}` |
| 采集 | `POST /api/vault/collect`（`emails`/`text`、`password`、`host`、`port`、`restart`，可并发提交多批）、`POST /api/vault/collect/resume`（`id`、`emails`、`password`，在原任务内继续指定邮箱）、`GET /api/vault/collect/status`（`running`、`job`、`recent`）、`POST /api/vault/collect/cancel`（`id` 停止指定任务；省略 `id` 停止最新运行中任务）、`POST /api/vault/collect/delete`（`id`，可选 `emails`；删除停止/中断任务或指定邮箱并清理 `.collect-<邮箱>.partial`） |
| 灌入 | `GET /api/push/state`、`POST /api/push/start`、`POST /api/push/stop`、`POST /api/push/ingest`（`accounts`、`port`、`password`，按平台自动批量灌入） |

完整参数与操作流程见 [docs/使用指南.md](docs/使用指南.md)。

## 数据库

| 存储 | 说明 |
| --- | --- |
| `data/tasks.db` · `tasks` | 归档任务：邮箱、IMAP 主机端口、状态（0 排队中 / 1 归档中 / 2 已完成 / 3 失败 / 4 已暂停 / 5 已取消）、封数、体积、归档路径、预估、错误信息、Foxmail 导入记录 |
| `data/tasks.db` · `retries` | 单封 / 批次 / 保存失败的重试记录 |
| `data/tasks.db` · `task_folders` | 各文件夹封数、已下封数、总大小与已下大小 |
| `data/tasks.db` · `schema_migrations` | 迁移版本记录 |
| `data/mail_search.db` · `mail_search` | 统一检索索引元数据：任务、邮箱、文件夹、文件名、日期、发件人、收件人、主题、附件、大小 |
| `data/mail_search.db` · `mail_search_fts` | FTS5 全文索引（标题 / 发件人 / 收件人 / 正文 / 附件）；查询同时使用 `LIKE` 包含匹配 |
| `data/mail_search.db` · `mail_search_meta` | 检索索引元数据（`index_version`）；附件识别等索引规则升级后，启动时自动重建一次旧索引 |
| `data/settings.json` | `archive_dir` 默认归档目录与 `archive_roots` 已登记归档根 |
| `<归档根>/catalog.db` · `archives` | 归档根下 zip 的扫描登记表：`id`、`mailbox`、`zip_path`、`zip_size`、`updated_at`；未登记到任务的外部 zip 会生成 `root_<sha1>` 合成任务用于浏览与检索 |
| `data/vault.json` | `backup_dir`、`foxmail_root` 与最多 300 条 `events` 操作记录；未知字段保留 |
| `data/collect_jobs.json` | 备份库采集任务状态（最近 20 个任务的账号、进度与错误信息，不含密码）；服务重启后恢复未完成任务，并读取备份库下 `.collect-<邮箱>.partial` 的已提交进度 |
| Foxmail 账号目录 | `messages.db`（索引与 `mail_fts`）、`Mail/<a>/<b>/<id>.mail`、`config/key_value.db`、`.mail_archive.json` |
| Windows `FMStorage.list` | Foxmail 账号登记表，按字节追加 / 摘除，保持原换行与编码 |

## 常见问题

### 登录被拒绝怎么办？

腾讯企业邮对“密码错误 / 账号停用 / 未开启 IMAP / 登录太频繁”返回同一类拒绝提示。请按以下顺序核对：

- 使用重置后的统一密码，或邮箱后台生成的客户端专用密码 / 授权码
- 确认账号未被禁用；禁用后无法登录 IMAP
- 确认邮箱后台已开启 IMAP 服务
- 稍等片刻再试，避免短时间内多次失败登录

### Win7 上浏览器要求？

Win7 能使用的最后主流浏览器是 Chrome 109、Edge 109 与 Firefox 115 ESR；IE11 无法运行现代前端（Vite 5 + React 18）。请使用上述浏览器之一访问控制台。

### Foxmail 灌入后账号没出现？

- 确认 Foxmail 账号填写的是接收服务器 `127.0.0.1`、页面显示的端口、**不勾 SSL**、账号为“可以灌进去的账号”表中的目录名、密码为页面显示的口令。
- 若 Foxmail 提示「腾讯企业邮帐号不支持非SSL登录」或无法取消 SSL：手动新建时把「邮件帐号」改为占位地址（如 `wanhoujun@local.test`）后按上表填写，只读服务会按 `@` 前名称回退匹配备份目录；也可使用「自动批量灌入」。
- Windows 自动批量灌入仅支持默认本机口令 `foxmail`，账号目录与 `FMStorage.list` 使用原始邮箱名；`Account.rec0` 内部字段优先写入原始邮箱，仅超长邮箱回退透明内部别名（不在界面与日志中展示）。
- 灌入生成的是新收取的邮件，不会合并到 Foxmail 中已有的同名账号；建议账号名使用页面列出的目录名。
- 若 143 端口被占用，可在页面改成 1143 后重启服务，并在 Foxmail 中同步修改端口。

### 为什么完成时显示“N 封没下到”？

服务器偶发报错（附件损坏、单封超时、标题编码异常）时，个别邮件重试多次仍取不到；失败量在 2% 容差内任务仍判定完成。点“继续”并重新输入密码后，已下载的会自动跳过，只补抓缺失部分。

### 归档后能否导入 Foxmail / Outlook？

- 分层 zip 解压后按文件夹目录存放 `.eml`，可在 Outlook / Foxmail 中按目录新建文件夹后手动导入。
- macOS 可直接用「导入 Foxmail」，或下载「Foxmail 档案」解压到 `Profiles/`。
- Windows 可下载「Foxmail 档案」并保存到备份库（或解压到备份库目录），再用「灌入 Foxmail」让 Foxmail 自己收信。

### 生成账号目录的 `mail_fts` 是什么？

生成 Foxmail 账号目录时依次尝试 FTS3、`fts5(docid UNINDEXED, subject, "from", "to", text)` 与普通表。当前使用的纯 Go SQLite 驱动只内置 FTS5，因此默认采用 FTS5 兼容模式；若实际 Foxmail 客户端打开或搜索异常，请反馈具体版本。

### 启动后端口是多少？

默认 `http://127.0.0.1:8765/`；端口被占用时自动向后寻找 20 个端口内可用的一个，实际地址会打印在启动窗口。也可用 `--port` 指定。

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

自动化测试覆盖：IMAP modified UTF-7、MIME / GBK 头解码与文件名、任务库与检索索引、Foxmail 账号目录生成与续采、`FMStorage.list` 字节操作、只读 IMAP 服务协议与原文一致性、基于假 IMAP 服务器的归档端到端与备份库采集端到端。

## 文档

| 文档 | 内容 |
| --- | --- |
| [docs/使用指南.md](docs/使用指南.md) | 详细使用指南：安装启动、每个页面的操作步骤、命令行、数据文件、排障与安全注意事项 |
| [README.en.md](README.en.md) | English README（与中文版章节对齐） |
| Obsidian `Projects/foxmail-archive/` | 需求分析总体方案与实施记录（个人知识库） |

## 版本历史

| 版本 | 发布日期 | 更新日志 |
| --- | --- | --- |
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

---

**如果这个项目对您有帮助，欢迎 Star 支持！**
