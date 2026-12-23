// Package vault manages the Foxmail account directory vault: scanning, archive/restore,
// rename/delete, operation events and batch collection from IMAP.
package vault

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"foxmail-archive/internal/config"
	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/logx"
)

type Service struct {
	cfg    *config.Config
	logger *logx.Logger
	mu     sync.Mutex
	tplMu  sync.Mutex

	// Emit notifies the HTTP/SSE layer that vault/collect state changed.
	Emit func(event string)

	jobMu sync.Mutex
	job   *CollectJob
	// recentJobs holds jobs newest first; running jobs are never trimmed.
	recentJobs     []*CollectJob
	collectSavedAt time.Time
}

func New(cfg *config.Config, logger *logx.Logger) *Service {
	s := &Service{cfg: cfg, logger: logger}
	s.restoreCollectJobs()
	return s
}

func (s *Service) notify(event string) {
	if s != nil && s.Emit != nil {
		s.Emit(event)
	}
}

// VaultSettings are the subset of data/vault.json the UI cares about.
type VaultSettings struct {
	BackupDir   string `json:"backup_dir"`
	FoxmailRoot string `json:"foxmail_root"`
}

func (s *Service) settings() VaultSettings {
	v := s.cfg.LoadVault()
	return VaultSettings{BackupDir: v.BackupDir, FoxmailRoot: v.FoxmailRoot}
}

func (s *Service) BackupDir() string   { return s.cfg.LoadVault().BackupDir }
func (s *Service) FoxmailRoot() string { return foxmailenv.FoxmailRoot(s.cfg.LoadVault().FoxmailRoot) }
func (s *Service) AccountsDir() string {
	root := s.FoxmailRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, foxmailenv.AccountsDirName())
}

// SaveSettings updates backup_dir / foxmail_root inside data/vault.json.
// Empty backupDir resets to the default <appDir>/backup; empty foxmailRoot clears manual config
// so the next resolution falls back to auto-detection.
func (s *Service) SaveSettings(backupDir, foxmailRoot string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.cfg.LoadVault()
	backupDir = strings.TrimSpace(backupDir)
	if backupDir == "" {
		v.BackupDir = ""
	} else {
		backupDir = config.ExpandPath(backupDir)
		if !filepath.IsAbs(backupDir) {
			return errors.New("备份库目录必须填写绝对路径")
		}
		backupDir = filepath.Clean(backupDir)
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			return fmt.Errorf("建不了备份库目录：%w", err)
		}
		v.BackupDir = backupDir
	}
	foxmailRoot = strings.TrimSpace(foxmailRoot)
	if foxmailRoot == "" {
		v.FoxmailRoot = ""
	} else {
		foxmailRoot = config.ExpandPath(foxmailRoot)
		if !filepath.IsAbs(foxmailRoot) {
			return errors.New("Foxmail 数据目录必须填写绝对路径")
		}
		v.FoxmailRoot = filepath.Clean(foxmailRoot)
	}
	if err := s.cfg.SaveVault(v); err != nil {
		return err
	}
	s.notify("vault-changed")
	return nil
}

func (s *Service) addEvent(action string, fields map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.cfg.LoadVault()
	v.AddEvent(action, fields)
	_ = s.cfg.SaveVault(v)
}

// ClearEvents removes the provided event snapshots from vault.json and returns how many were removed.
func (s *Service) ClearEvents(targets []map[string]any) (int, error) {
	if len(targets) == 0 {
		return 0, errors.New("没有要清空的操作记录")
	}
	remove := map[string]int{}
	for _, ev := range targets {
		key, err := json.Marshal(ev)
		if err != nil {
			return 0, fmt.Errorf("无法识别要清空的记录：%w", err)
		}
		remove[string(key)]++
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.cfg.LoadVault()
	kept := make([]map[string]any, 0, len(v.Events))
	cleared := 0
	for _, ev := range v.Events {
		key, err := json.Marshal(ev)
		if err == nil {
			if n := remove[string(key)]; n > 0 {
				remove[string(key)] = n - 1
				cleared++
				continue
			}
		}
		kept = append(kept, ev)
	}
	if cleared == 0 {
		return 0, errors.New("没有匹配到要清空的操作记录")
	}
	v.Events = kept
	if err := s.cfg.SaveVault(v); err != nil {
		return 0, fmt.Errorf("保存操作记录失败：%w", err)
	}
	s.notify("vault-changed")
	return cleared, nil
}

type FolderStat struct {
	Name  string `json:"name"`
	Mails int    `json:"mails"`
}

type AccountInfo struct {
	Dir         string       `json:"dir"`
	Path        string       `json:"path"`
	Source      string       `json:"source"`
	Mailbox     string       `json:"mailbox"`
	Nickname    string       `json:"nickname"`
	Mails       *int         `json:"mails"`
	Boxes       *int         `json:"boxes"`
	FolderStats []FolderStat `json:"folder_stats,omitempty"`
	Size        int64        `json:"size"`
	SizeText    string       `json:"size_text"`
	Format      string       `json:"format,omitempty"`
	Mtime       string       `json:"mtime"`
	FromTool    bool         `json:"from_tool"`
	Registered  *bool        `json:"registered,omitempty"`
	InFoxmail   bool         `json:"in_foxmail,omitempty"`
}

type GroupStats struct {
	Count    int    `json:"count"`
	Mails    int    `json:"mails"`
	Size     int64  `json:"size"`
	SizeText string `json:"size_text"`
	Unknown  int    `json:"unknown"`
}

type State struct {
	OK                bool                  `json:"ok"`
	Platform          string                `json:"platform"`
	IsWin             bool                  `json:"is_win"`
	AccountsDirName   string                `json:"accounts_dir_name"`
	FoxmailRoot       string                `json:"foxmail_root"`
	FoxmailRootDetect bool                  `json:"foxmail_root_detected"`
	FoxmailExe        string                `json:"foxmail_exe"`
	StorageList       string                `json:"storage_list"`
	ProfilesDir       string                `json:"profiles_dir"`
	ProfilesExists    bool                  `json:"profiles_exists"`
	BackupDir         string                `json:"backup_dir"`
	BackupOK          bool                  `json:"backup_ok"`
	Running           bool                  `json:"running"`
	Accounts          []AccountInfo         `json:"accounts"`
	Backups           []AccountInfo         `json:"backups"`
	Events            []map[string]any      `json:"events"`
	Stats             map[string]GroupStats `json:"stats"`
	HasTemplate       bool                  `json:"tpl"`
}

func sizeText(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v := float64(n)
	for _, u := range units {
		if v < 1024 || u == "TB" {
			if u == "B" {
				return fmt.Sprintf("%.0f %s", v, u)
			}
			return fmt.Sprintf("%.1f %s", v, u)
		}
		v /= 1024
	}
	return fmt.Sprintf("%.1f TB", v)
}

func readKV(accountDir string) map[string]string {
	out := map[string]string{}
	dbPath := filepath.Join(accountDir, "config", "key_value.db")
	if _, err := os.Stat(dbPath); err != nil {
		return out
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?mode=ro&immutable=1")
	if err != nil {
		return out
	}
	defer db.Close()
	rows, err := db.Query(`SELECT key, val FROM key_value`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v sql.NullString
		if rows.Scan(&k, &v) == nil {
			out[k.String] = v.String
		}
	}
	return out
}

func countMails(accountDir string) (mails *int, boxes *int, stats []FolderStat) {
	dbPath := filepath.Join(accountDir, "messages.db")
	if _, err := os.Stat(dbPath); err != nil {
		return nil, nil, nil
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?mode=ro&immutable=1")
	if err != nil {
		return nil, nil, nil
	}
	defer db.Close()
	rows, err := db.Query(`SELECT COALESCE(b.title,''), COALESCE(b.serverpath,''), COALESCE(c.cnt,0) FROM boxes b
		LEFT JOIN (SELECT mail_folderid, COUNT(*) AS cnt FROM mail_box_info GROUP BY mail_folderid) c
		ON c.mail_folderid = b.id ORDER BY b.serial, b.rowid`)
	if err != nil {
		return nil, nil, nil
	}
	defer rows.Close()
	total := 0
	seen := map[string]int{}
	for rows.Next() {
		var title, serverPath string
		var cnt int
		if rows.Scan(&title, &serverPath, &cnt) != nil {
			continue
		}
		total += cnt
		name := imapclient.FolderDisplayName(serverPath, title)
		if _, ok := seen[name]; ok {
			name = fmt.Sprintf("%s(#%d)", name, len(stats)+1)
		}
		seen[name] = cnt
		stats = append(stats, FolderStat{Name: name, Mails: cnt})
	}
	bcount := len(stats)
	return &total, &bcount, stats
}

// AccountInfoOf inspects one account directory.
func AccountInfoOf(path, source string) AccountInfo {
	info := AccountInfo{Path: path, Source: source, Dir: filepath.Base(filepath.Clean(path))}
	info.Format = foxmailenv.AccountFormat(path)
	info.Mailbox = info.Dir
	if kv := readKV(path); len(kv) > 0 {
		if v := strings.TrimSpace(kv["bind_account"]); v != "" {
			info.Mailbox = v
		} else if v := strings.TrimSpace(kv["nickname"]); v != "" {
			info.Mailbox = v
		}
		if v := strings.TrimSpace(kv["showname"]); v != "" {
			info.Nickname = v
		}
	}
	if info.Mailbox == "" || (!strings.Contains(info.Mailbox, "@") && !strings.HasSuffix(info.Dir, ".archive")) {
		if strings.Contains(info.Dir, "@") {
			info.Mailbox = info.Dir
		} else {
			info.Mailbox = strings.TrimSuffix(info.Dir, ".archive")
		}
	}
	info.Mails, info.Boxes, info.FolderStats = countMails(path)
	info.Size = foxmailenv.DirSize(path)
	info.SizeText = sizeText(info.Size)
	mtimePath := filepath.Join(path, "messages.db")
	if st, err := os.Stat(mtimePath); err != nil {
		if st2, err2 := os.Stat(path); err2 == nil {
			st = st2
		}
		if st != nil {
			info.Mtime = st.ModTime().Format("2006-01-02 15:04")
		}
	} else {
		info.Mtime = st.ModTime().Format("2006-01-02 15:04")
	}
	if info.Mtime == "" {
		info.Mtime = "-"
	}
	if _, err := os.Stat(filepath.Join(path, ".mail_archive.json")); err == nil {
		info.FromTool = true
	}
	return info
}

func (s *Service) scanAccounts(root, source string, accountsRoot string) []AccountInfo {
	var out []AccountInfo
	if root == "" {
		return out
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	registered := map[string]bool{}
	if foxmailenv.IsWindows {
		registered = foxmailenv.ListRegistered(s.FoxmailRoot())
	}
	isAccountsRoot := accountsRoot != "" && filepath.Clean(root) == filepath.Clean(accountsRoot)
	for _, name := range names {
		path := filepath.Join(root, name)
		if foxmailenv.IsWindows {
			sub, err := os.ReadDir(path)
			if err != nil || len(sub) == 0 {
				continue
			}
		} else if !foxmailenv.IsAccountDir(path) {
			continue
		}
		src := "backup"
		if isAccountsRoot {
			src = "foxmail"
		}
		if source != "" && !isAccountsRoot {
			src = source
		}
		info := AccountInfoOf(path, src)
		if foxmailenv.IsWindows {
			reg := registered[strings.ToLower(name)]
			info.Registered = &reg
		}
		out = append(out, info)
	}
	return out
}

func groupStats(items []AccountInfo) GroupStats {
	g := GroupStats{Count: len(items)}
	for _, a := range items {
		if a.Mails == nil {
			g.Unknown++
		} else {
			g.Mails += *a.Mails
		}
		g.Size += a.Size
	}
	g.SizeText = sizeText(g.Size)
	return g
}

// State returns the complete vault snapshot for the UI.
func (s *Service) State() State {
	vcfg := s.cfg.LoadVault()
	res := foxmailenv.ResolveRoot(vcfg.FoxmailRoot)
	root := res.Root
	accountsDir := ""
	if root != "" {
		accountsDir = filepath.Join(root, foxmailenv.AccountsDirName())
	}
	bdir := vcfg.BackupDir
	accounts := s.scanAccounts(accountsDir, "foxmail", accountsDir)
	backups := s.scanAccounts(bdir, "backup", "")
	inFox := map[string]bool{}
	for _, a := range accounts {
		inFox[a.Dir] = true
	}
	archiveTimes := map[string]string{}
	for _, ev := range vcfg.Events { // newest first
		action, _ := ev["action"].(string)
		dir, _ := ev["dir"].(string)
		if action != "archive" || dir == "" {
			continue
		}
		if _, ok := archiveTimes[dir]; ok {
			continue
		}
		if ts, ok := ev["time"].(string); ok && ts != "" {
			archiveTimes[dir] = formatEventTime(ts)
		}
	}
	for i := range backups {
		backups[i].InFoxmail = inFox[backups[i].Dir]
		if ts := archiveTimes[backups[i].Dir]; ts != "" {
			backups[i].Mtime = ts
		} else if st, err := os.Stat(backups[i].Path); err == nil {
			backups[i].Mtime = st.ModTime().Format("2006-01-02 15:04")
		}
	}
	tpl := false
	if foxmailenv.IsMac {
		tpl = s.hasTemplate(accountsDir)
	}
	return State{
		OK:                true,
		Platform:          foxmailenv.Platform(),
		IsWin:             foxmailenv.IsWindows,
		AccountsDirName:   foxmailenv.AccountsDirName(),
		FoxmailRoot:       root,
		FoxmailRootDetect: res.Source == "detected",
		FoxmailExe:        foxmailenv.FoxmailExe(root),
		StorageList:       foxmailenv.StorageListPath(root),
		ProfilesDir:       accountsDir,
		ProfilesExists:    accountsDir != "" && dirExists(accountsDir),
		BackupDir:         bdir,
		BackupOK:          bdir != "" && dirExists(bdir),
		Running:           foxmailenv.FoxmailRunning(),
		Accounts:          nonNilAccounts(accounts),
		Backups:           nonNilAccounts(backups),
		Events:            vcfg.Events,
		Stats: map[string]GroupStats{
			"foxmail": groupStats(accounts),
			"backup":  groupStats(backups),
		},
		HasTemplate: tpl,
	}
}

func formatEventTime(ts string) string {
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", ts, time.Local); err == nil {
		return t.Format("2006-01-02 15:04")
	}
	if len(ts) >= 16 {
		return ts[:16]
	}
	return ts
}

func nonNilAccounts(a []AccountInfo) []AccountInfo {
	if a == nil {
		return []AccountInfo{}
	}
	return a
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func (s *Service) hasTemplate(profilesDir string) bool {
	s.tplMu.Lock()
	defer s.tplMu.Unlock()
	return hasMessagesDB(profilesDir)
}

func hasMessagesDB(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "messages.db")); err == nil {
				return true
			}
		}
	}
	return false
}

// SaveSettings delegates to vault.json.

// ArchiveAccounts moves accounts from Foxmail's data directory into the backup dir.
func (s *Service) ArchiveAccounts(dirs []string) ([]map[string]any, error) {
	vcfg := s.cfg.LoadVault()
	bdir := strings.TrimSpace(vcfg.BackupDir)
	if bdir == "" {
		return nil, errors.New("还没有设置备份库目录，先在上面填一个文件夹")
	}
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		return nil, fmt.Errorf("建不了备份库目录：%w", err)
	}
	root := s.FoxmailRoot()
	if root == "" {
		return nil, errors.New("还没有探测到 Foxmail 数据目录，请在「设置」中手动填写 Foxmail 数据目录")
	}
	accountsDir := filepath.Join(root, foxmailenv.AccountsDirName())
	if len(dirs) == 0 {
		return nil, errors.New("没有选中账号")
	}
	type todoItem struct {
		name, src, dst string
		info           AccountInfo
	}
	var todo []todoItem
	for _, rawName := range dirs {
		name, err := foxmailenv.SafeAccountName(rawName)
		if err != nil {
			return nil, err
		}
		src := filepath.Join(accountsDir, name)
		if !foxmailenv.IsAccountDir(src) {
			return nil, fmt.Errorf("Foxmail 里没有这个账号目录：%s", name)
		}
		dst := filepath.Join(bdir, name)
		if _, err := os.Stat(dst); err == nil {
			return nil, fmt.Errorf("备份库里已经有同名目录「%s」，先把旧的改名或删掉，避免覆盖", name)
		}
		todo = append(todo, todoItem{name: name, src: src, dst: dst, info: AccountInfoOf(src, "foxmail")})
	}
	if err := foxmailenv.EnsureStopped(); err != nil {
		return nil, err
	}
	var done []map[string]any
	for _, it := range todo {
		if err := foxmailenv.MovePath(it.src, it.dst); err != nil {
			return done, fmt.Errorf("移动 %s 失败：%w（已完成的 %d 个不受影响）", it.name, err, len(done))
		}
		// Mark the backup directory's mtime as the archive time for accounts without messages.db.
		now := time.Now()
		_ = os.Chtimes(it.dst, now, now)
		unreg := false
		unregNote := ""
		if foxmailenv.IsWindows {
			unreg, unregNote = foxmailenv.UnregisterAccount(root, it.info.Mailbox)
			if it.info.Mailbox != it.name {
				if ok2, _ := foxmailenv.UnregisterAccount(root, it.name); ok2 {
					unreg = true
				}
			}
		}
		mails := 0
		if it.info.Mails != nil {
			mails = *it.info.Mails
		}
		s.addEvent("archive", map[string]any{
			"dir": it.name, "mailbox": it.info.Mailbox, "mails": mails, "size": it.info.Size,
			"unregistered": unreg, "note": unregNote,
		})
		done = append(done, map[string]any{
			"dir": it.name, "mailbox": it.info.Mailbox, "mails": it.info.Mails, "size": it.info.Size, "size_text": it.info.SizeText,
			"unregistered": unreg,
		})
	}
	s.notify("vault-changed")
	return done, nil
}

// RestoreAccounts moves backups back into Foxmail's account directory.
func (s *Service) RestoreAccounts(names []string) ([]map[string]any, error) {
	vcfg := s.cfg.LoadVault()
	bdir := strings.TrimSpace(vcfg.BackupDir)
	if bdir == "" || !dirExists(bdir) {
		return nil, errors.New("备份库目录不存在，先设置备份库目录")
	}
	root := s.FoxmailRoot()
	if root == "" {
		return nil, errors.New("还没有探测到 Foxmail 数据目录，请在「设置」中手动填写 Foxmail 数据目录")
	}
	accountsDir := filepath.Join(root, foxmailenv.AccountsDirName())
	if len(names) == 0 {
		return nil, errors.New("没有选中备份")
	}
	type todoItem struct {
		name, src, dst string
		info           AccountInfo
	}
	var todo []todoItem
	for _, rawName := range names {
		name, err := foxmailenv.SafeAccountName(rawName)
		if err != nil {
			return nil, err
		}
		src := filepath.Join(bdir, name)
		if !dirExists(src) {
			return nil, fmt.Errorf("备份库里没有这个账号目录：%s", name)
		}
		info := AccountInfoOf(src, "backup")
		if foxmailenv.IsWindows && info.Format == foxmailenv.AccountFormatMac {
			return nil, fmt.Errorf("备份「%s」是 macOS 账号格式，Windows 无法直接还原；请到「灌入 Foxmail」使用本地 IMAP 灌入", name)
		}
		if foxmailenv.IsMac && info.Format == foxmailenv.AccountFormatWindows {
			return nil, fmt.Errorf("备份「%s」是 Windows 账号格式，macOS 无法直接还原", name)
		}
		dst := filepath.Join(accountsDir, name)
		if _, err := os.Stat(dst); err == nil {
			return nil, fmt.Errorf("Foxmail 里已经有同名账号「%s」。先把它存档（或手动改名）再还原，否则会互相覆盖", name)
		}
		todo = append(todo, todoItem{name: name, src: src, dst: dst, info: info})
	}
	if err := foxmailenv.EnsureStopped(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(accountsDir, 0o755); err != nil {
		return nil, fmt.Errorf("建不了账号目录：%w", err)
	}
	var done []map[string]any
	for _, it := range todo {
		if err := foxmailenv.MovePath(it.src, it.dst); err != nil {
			return done, fmt.Errorf("移动 %s 失败：%w（已完成的 %d 个不受影响）", it.name, err, len(done))
		}
		reg := false
		regNote := ""
		if foxmailenv.IsWindows {
			reg, regNote = foxmailenv.RegisterAccount(root, it.info.Mailbox)
		}
		mails := 0
		if it.info.Mails != nil {
			mails = *it.info.Mails
		}
		s.addEvent("restore", map[string]any{
			"dir": it.name, "mailbox": it.info.Mailbox, "mails": mails, "size": it.info.Size,
			"registered": reg, "note": regNote,
		})
		done = append(done, map[string]any{
			"dir": it.name, "mailbox": it.info.Mailbox, "mails": it.info.Mails, "size": it.info.Size, "size_text": it.info.SizeText,
			"registered": reg,
		})
	}
	s.notify("vault-changed")
	return done, nil
}

func (s *Service) DeleteBackups(names []string, confirm bool) ([]string, error) {
	if !confirm {
		return nil, errors.New("删除需要二次确认")
	}
	vcfg := s.cfg.LoadVault()
	bdir := strings.TrimSpace(vcfg.BackupDir)
	if bdir == "" || !dirExists(bdir) {
		return nil, errors.New("备份库目录不存在")
	}
	var done []string
	for _, rawName := range names {
		name, err := foxmailenv.SafeAccountName(rawName)
		if err != nil {
			return done, err
		}
		path := filepath.Join(bdir, name)
		if !dirExists(path) {
			return done, fmt.Errorf("备份库里没有这个目录：%s", name)
		}
		info := AccountInfoOf(path, "backup")
		if err := os.RemoveAll(path); err != nil {
			return done, fmt.Errorf("删除 %s 失败：%w", name, err)
		}
		mails := 0
		if info.Mails != nil {
			mails = *info.Mails
		}
		s.addEvent("delete", map[string]any{"dir": name, "mailbox": info.Mailbox, "mails": mails})
		done = append(done, name)
	}
	s.notify("vault-changed")
	return done, nil
}

func (s *Service) RenameBackup(name, newName string) (string, error) {
	vcfg := s.cfg.LoadVault()
	bdir := strings.TrimSpace(vcfg.BackupDir)
	if bdir == "" || !dirExists(bdir) {
		return "", errors.New("备份库目录不存在")
	}
	oldN, err := foxmailenv.SafeAccountName(name)
	if err != nil {
		return "", err
	}
	newN, err := foxmailenv.SafeAccountName(newName)
	if err != nil {
		return "", err
	}
	if oldN == newN {
		return newN, nil
	}
	src := filepath.Join(bdir, oldN)
	dst := filepath.Join(bdir, newN)
	if !dirExists(src) {
		return "", fmt.Errorf("备份库里没有这个目录：%s", oldN)
	}
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("已经存在同名目录：%s", newN)
	}
	var dirTime time.Time
	if st, err := os.Stat(src); err == nil {
		dirTime = st.ModTime()
	}
	if err := os.Rename(src, dst); err != nil {
		return "", fmt.Errorf("改名失败：%w", err)
	}
	if !dirTime.IsZero() {
		_ = os.Chtimes(dst, dirTime, dirTime)
	}
	s.addEvent("rename", map[string]any{"dir": oldN, "new_dir": newN})
	s.notify("vault-changed")
	return newN, nil
}

func (s *Service) Reveal(path string) error {
	if path == "" {
		return errors.New("路径不存在")
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("路径不存在：%s", path)
	}
	if err := foxmailenv.Reveal(path); err != nil {
		return fmt.Errorf("打不开文件管理器：%w", err)
	}
	return nil
}

// QuitFoxmail and OpenFoxmail expose process controls to the UI.
func (s *Service) QuitFoxmail() bool { return foxmailenv.QuitFoxmail(20 * time.Second) }

func (s *Service) OpenFoxmail() error { return foxmailenv.OpenFoxmail(s.FoxmailRoot()) }
