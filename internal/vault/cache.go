package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailenv"
)

const (
	vaultStateTTL = 8 * time.Second
	vaultSizeTTL  = 2 * time.Minute
)

type countCacheEntry struct {
	stamp string
	mails *int
	boxes *int
	stats []FolderStat
}

type sizeCacheEntry struct {
	size  int64
	at    time.Time
	known bool
}

// Summary is the lightweight vault snapshot used by the overview endpoint.
type Summary struct {
	Platform          string                `json:"platform"`
	IsWin             bool                  `json:"is_win"`
	AccountsDirName   string                `json:"accounts_dir_name"`
	FoxmailRoot       string                `json:"foxmail_root"`
	FoxmailRootDetect bool                  `json:"foxmail_root_detected"`
	StorageList       string                `json:"storage_list"`
	ProfilesDir       string                `json:"profiles_dir"`
	BackupDir         string                `json:"backup_dir"`
	BackupOK          bool                  `json:"backup_ok"`
	Running           bool                  `json:"running"`
	Stats             map[string]GroupStats `json:"stats"`
	Events            []map[string]any      `json:"events"`
}

func (s *Service) invalidateStateCache() {
	s.cacheMu.Lock()
	s.stateGen++
	s.stateCache = nil
	s.stateCacheAt = time.Time{}
	s.cacheMu.Unlock()
}

func (s *Service) loadState() State {
	for {
		s.cacheMu.Lock()
		if s.stateCache != nil {
			st := *s.stateCache
			if time.Since(s.stateCacheAt) >= vaultStateTTL && s.stateLoading == nil {
				s.startStateRefreshLocked(s.stateGen)
			}
			s.cacheMu.Unlock()
			return st
		}
		if ch := s.stateLoading; ch != nil {
			s.cacheMu.Unlock()
			<-ch
			continue
		}
		ch := make(chan struct{})
		s.stateLoading = ch
		gen := s.stateGen
		s.cacheMu.Unlock()

		st := s.buildState()
		s.cacheMu.Lock()
		if gen == s.stateGen {
			s.stateCache = &st
			s.stateCacheAt = time.Now()
		}
		if s.stateLoading == ch {
			s.stateLoading = nil
		}
		close(ch)
		s.cacheMu.Unlock()
		if gen != s.stateGen {
			continue
		}
		return st
	}
}

func (s *Service) startStateRefreshLocked(gen uint64) {
	ch := make(chan struct{})
	s.stateLoading = ch
	go func() {
		st := s.buildState()
		s.cacheMu.Lock()
		if gen == s.stateGen {
			s.stateCache = &st
			s.stateCacheAt = time.Now()
		}
		if s.stateLoading == ch {
			s.stateLoading = nil
		}
		close(ch)
		s.cacheMu.Unlock()
	}()
}

// Prewarm builds the first vault snapshot in the background after startup.
func (s *Service) Prewarm() {
	go func() {
		_ = s.loadState()
	}()
}

// Summary returns lightweight totals and paths without shipping full account lists.
func (s *Service) Summary() Summary {
	st := s.loadState()
	return Summary{
		Platform:          st.Platform,
		IsWin:             st.IsWin,
		AccountsDirName:   st.AccountsDirName,
		FoxmailRoot:       st.FoxmailRoot,
		FoxmailRootDetect: st.FoxmailRootDetect,
		StorageList:       st.StorageList,
		ProfilesDir:       st.ProfilesDir,
		BackupDir:         st.BackupDir,
		BackupOK:          st.BackupOK,
		Running:           st.Running,
		Stats:             st.Stats,
		Events:            st.Events,
	}
}

func (s *Service) buildState() State {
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
	for _, ev := range vcfg.Events {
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

// fastAccountInfo builds an AccountInfo shell without synchronously walking mail files.
func (s *Service) fastAccountInfo(path, source string) AccountInfo {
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
	info.Mails, info.Boxes, info.FolderStats = s.cachedCountMails(path)
	info.Size, info.SizePending = s.cachedDirSize(path)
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

func cloneIntPtr(v *int) *int {
	if v == nil {
		return nil
	}
	n := *v
	return &n
}

func cloneFolderStats(v []FolderStat) []FolderStat {
	if len(v) == 0 {
		return nil
	}
	out := make([]FolderStat, len(v))
	copy(out, v)
	return out
}

func (s *Service) cachedCountMails(path string) (*int, *int, []FolderStat) {
	dbPath := filepath.Join(path, "messages.db")
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() {
		s.metaMu.Lock()
		delete(s.countCache, path)
		s.metaMu.Unlock()
		return nil, nil, nil
	}
	stamp := fmt.Sprintf("%d:%d", st.ModTime().UnixNano(), st.Size())
	s.metaMu.Lock()
	if e, ok := s.countCache[path]; ok && e.stamp == stamp {
		mails, boxes, stats := cloneIntPtr(e.mails), cloneIntPtr(e.boxes), cloneFolderStats(e.stats)
		s.metaMu.Unlock()
		return mails, boxes, stats
	}
	s.metaMu.Unlock()

	mails, boxes, stats := countMails(path)
	s.metaMu.Lock()
	if s.countCache == nil {
		s.countCache = map[string]countCacheEntry{}
	}
	s.countCache[path] = countCacheEntry{
		stamp: stamp, mails: cloneIntPtr(mails), boxes: cloneIntPtr(boxes), stats: cloneFolderStats(stats),
	}
	s.metaMu.Unlock()
	return mails, boxes, stats
}

func (s *Service) cachedDirSize(path string) (int64, bool) {
	now := time.Now()
	s.metaMu.Lock()
	if entry, ok := s.sizeCache[path]; ok && entry.known {
		if now.Sub(entry.at) >= vaultSizeTTL {
			s.scheduleSizeLocked(path)
		}
		size := entry.size
		s.metaMu.Unlock()
		return size, false
	}
	s.scheduleSizeLocked(path)
	s.metaMu.Unlock()
	return 0, true
}

func (s *Service) scheduleSizeLocked(path string) {
	if s.sizeJobs == nil {
		s.sizeJobs = map[string]bool{}
	}
	if s.sizeJobs[path] {
		return
	}
	s.sizeJobs[path] = true
	go func() {
		size := foxmailenv.DirSize(path)
		now := time.Now()
		s.metaMu.Lock()
		old, had := s.sizeCache[path]
		if s.sizeCache == nil {
			s.sizeCache = map[string]sizeCacheEntry{}
		}
		s.sizeCache[path] = sizeCacheEntry{size: size, at: now, known: true}
		delete(s.sizeJobs, path)
		s.metaMu.Unlock()
		if !had || !old.known || old.size != size {
			s.notify("vault-changed")
		}
	}()
}
