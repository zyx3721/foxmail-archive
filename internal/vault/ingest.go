package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"foxmail-archive/internal/foxmailenv"
)

// IngestItem is the per-account result of an automatic batch ingest.
type IngestItem struct {
	Name       string `json:"name"`
	LoginEmail string `json:"login_email,omitempty"`
	Dir        string `json:"dir,omitempty"`
	Status     string `json:"status"` // created / skipped / failed
	Message    string `json:"message,omitempty"`
}

// IngestReport is returned by the automatic batch ingest API.
type IngestReport struct {
	Items     []IngestItem `json:"items"`
	Created   int          `json:"created"`
	Skipped   int          `json:"skipped"`
	Failed    int          `json:"failed"`
	Opened    bool         `json:"opened"`
	OpenError string       `json:"open_error,omitempty"`
}

func (s *Service) cleanIngestAccounts(accounts []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(accounts))
	for _, raw := range accounts {
		name, err := foxmailenv.SafeAccountName(raw)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, errors.New("请先勾选要灌入的账号")
	}
	return out, nil
}

func backupProfileReady(backupDir, name string) bool {
	if backupDir == "" {
		return false
	}
	dir := filepath.Join(backupDir, name)
	db, err := os.Stat(filepath.Join(dir, "messages.db"))
	if err != nil || db.IsDir() {
		return false
	}
	mail, err := os.Stat(filepath.Join(dir, "Mail"))
	return err == nil && mail.IsDir()
}

func (r *IngestReport) fillCounts() {
	r.Created, r.Skipped, r.Failed = 0, 0, 0
	for _, it := range r.Items {
		switch it.Status {
		case "created":
			r.Created++
		case "skipped":
			r.Skipped++
		default:
			r.Failed++
		}
	}
}

// BatchIngestMac copies selected backup profiles directly into Foxmail for Mac's Profiles directory.
func (s *Service) BatchIngestMac(accounts []string) (*IngestReport, error) {
	if !foxmailenv.IsMac {
		return nil, errors.New("仅 macOS 支持直接批量生成 Foxmail 账号目录")
	}
	names, err := s.cleanIngestAccounts(accounts)
	if err != nil {
		return nil, err
	}
	bdir := s.BackupDir()
	if bdir == "" || !dirExists(bdir) {
		return nil, errors.New("备份库目录不存在，请先设置备份库目录")
	}
	root := s.FoxmailRoot()
	if root == "" || !dirExists(root) {
		return nil, errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	profilesDir := filepath.Join(root, "Profiles")
	report := &IngestReport{Items: make([]IngestItem, len(names))}
	type copyPlan struct {
		idx      int
		src, dst string
	}
	var plans []copyPlan
	for i, name := range names {
		item := IngestItem{Name: name}
		if !backupProfileReady(bdir, name) {
			item.Status = "failed"
			item.Message = "备份库中没有可灌入的账号目录（缺少 messages.db 或 Mail）"
			report.Items[i] = item
			continue
		}
		src := filepath.Join(bdir, name)
		dst := filepath.Join(profilesDir, name)
		item.Dir = dst
		if _, err := os.Stat(dst); err == nil {
			item.Status = "skipped"
			item.Message = "Foxmail 中已存在同名账号目录"
			report.Items[i] = item
			continue
		}
		report.Items[i] = item
		plans = append(plans, copyPlan{idx: i, src: src, dst: dst})
	}
	if len(plans) > 0 {
		if err := foxmailenv.EnsureStopped(); err != nil {
			return nil, fmt.Errorf("退出 Foxmail 失败：%w", err)
		}
		if err := os.MkdirAll(profilesDir, 0o755); err != nil {
			return nil, fmt.Errorf("创建 Foxmail Profiles 目录失败：%w", err)
		}
		for _, p := range plans {
			i := p.idx
			if err := foxmailenv.CopyDir(p.src, p.dst); err != nil {
				_ = os.RemoveAll(p.dst)
				report.Items[i].Status = "failed"
				report.Items[i].Message = "复制账号目录失败：" + err.Error()
				continue
			}
			report.Items[i].Status = "created"
			report.Items[i].Message = "已复制到 Foxmail Profiles"
			s.InvalidatePaths(p.dst)
		}
	}
	report.fillCounts()
	if report.Created > 0 {
		s.notify("vault-changed")
		if err := foxmailenv.OpenFoxmail(root); err != nil {
			report.OpenError = "账号已生成，但打开 Foxmail 失败：" + err.Error()
		} else {
			report.Opened = true
		}
	}
	return report, nil
}

// BatchIngestWindows creates minimal Foxmail account shells from the embedded template and registers them.
// Storage directories and FMStorage.list use the original mailbox address; Account.rec0 uses the
// original address when it fits the fixed 2 KB config blocks, otherwise a transparent internal alias.
func (s *Service) BatchIngestWindows(accounts []string, port int) (*IngestReport, error) {
	if !foxmailenv.IsWindows {
		return nil, errors.New("仅 Windows 支持创建 Foxmail 本地 IMAP 账号")
	}
	if port <= 0 {
		port = 143
	}
	if port > 65535 {
		return nil, fmt.Errorf("端口不合法：%d", port)
	}
	names, err := s.cleanIngestAccounts(accounts)
	if err != nil {
		return nil, err
	}
	bdir := s.BackupDir()
	if bdir == "" || !dirExists(bdir) {
		return nil, errors.New("备份库目录不存在，请先设置备份库目录")
	}
	root := s.FoxmailRoot()
	if root == "" || !dirExists(root) {
		return nil, errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	storageDir := filepath.Join(root, foxmailenv.AccountsDirName())
	registered := foxmailenv.ListRegistered(root)
	report := &IngestReport{Items: make([]IngestItem, len(names))}
	type planItem struct {
		idx  int
		name string
	}
	var pending, repairs, migrations []planItem
	for i, name := range names {
		item := IngestItem{Name: name, LoginEmail: name}
		if !backupProfileReady(bdir, name) {
			item.Status = "failed"
			item.Message = "备份库中没有可灌入的账号目录（缺少 messages.db 或 Mail）"
			report.Items[i] = item
			continue
		}
		target := filepath.Join(storageDir, name)
		item.Dir = target
		if st, err := os.Stat(target); err == nil {
			item.Status = "skipped"
			report.Items[i] = item
			if st.IsDir() && foxmailenv.IsGeneratedWindowsAccount(target) {
				item.Message = "Foxmail 中已存在同名账号目录"
				repairs = append(repairs, planItem{idx: i, name: name})
			} else {
				item.Message = "Foxmail 中已存在同名账号目录（未修改）"
			}
			continue
		}
		alias := foxmailenv.WindowsImapLoginEmail(name)
		aliasDir := filepath.Join(storageDir, alias)
		if st, err := os.Stat(aliasDir); err == nil && st.IsDir() {
			item.Status = "skipped"
			report.Items[i] = item
			if registered[strings.ToLower(name)] {
				item.Message = "Foxmail 中已存在旧别名账号目录，但登记表已有原始邮箱，未自动迁移"
				continue
			}
			item.Message = "Foxmail 中已存在旧别名账号目录"
			migrations = append(migrations, planItem{idx: i, name: name})
			continue
		}
		if registered[strings.ToLower(name)] {
			item.Status = "skipped"
			item.Message = "Foxmail 登记表中已存在该账号"
			report.Items[i] = item
			continue
		}
		if registered[strings.ToLower(alias)] {
			item.Status = "skipped"
			item.Message = "Foxmail 登记表中已存在旧别名账号"
			report.Items[i] = item
			continue
		}
		report.Items[i] = item
		pending = append(pending, planItem{idx: i, name: name})
	}
	changed := false
	activeAccount := ""
	if len(pending) > 0 || len(repairs) > 0 || len(migrations) > 0 {
		if err := foxmailenv.EnsureStopped(); err != nil {
			return nil, fmt.Errorf("退出 Foxmail 失败：%w", err)
		}
		for _, p := range migrations {
			item := &report.Items[p.idx]
			loginEmail, err := foxmailenv.MigrateWindowsAliasAccount(root, p.name)
			if err != nil {
				if errors.Is(err, foxmailenv.ErrFoxmailAccountExists) {
					item.Message = "迁移跳过：目标目录或登记表已存在"
				} else {
					item.Status = "failed"
					item.Message = "迁移旧别名账号失败：" + err.Error()
				}
				continue
			}
			item.LoginEmail = loginEmail
			item.Dir = filepath.Join(storageDir, p.name)
			item.Message = "已将旧别名账号目录与登记表迁移为原始邮箱名"
			changed = true
			activeAccount = p.name
		}
		for _, p := range repairs {
			item := &report.Items[p.idx]
			loginEmail, err := foxmailenv.SyncWindowsAccount(root, p.name)
			if err != nil {
				item.Message = "Foxmail 中已存在同名账号目录；同步原始邮箱字段失败：" + err.Error()
			} else {
				item.LoginEmail = loginEmail
				item.Message = "Foxmail 中已存在同名账号目录（已同步原始邮箱字段与显示名）"
			}
		}
		for _, p := range pending {
			created, err := foxmailenv.CreateWindowsImapAccount(root, p.name, port)
			item := &report.Items[p.idx]
			if err != nil {
				if errors.Is(err, foxmailenv.ErrFoxmailAccountExists) {
					item.Status = "skipped"
					item.Message = "Foxmail 中已存在同名账号"
				} else {
					item.Status = "failed"
					item.Message = err.Error()
				}
				continue
			}
			item.Status = "created"
			item.LoginEmail = created.LoginEmail
			item.Dir = created.Dir
			item.Message = fmt.Sprintf("已创建 Foxmail 账号，将通过 127.0.0.1:%d 收取", port)
			s.InvalidatePaths(created.Dir)
			changed = true
			activeAccount = p.name
		}
	}
	report.fillCounts()
	if changed {
		s.notify("vault-changed")
		if activeAccount != "" && foxmailenv.IsWindows {
			if err := foxmailenv.ActivateFoxmailAccount(root, activeAccount); err != nil && s.logger != nil {
				s.logger.Warnf("切换 Foxmail 活动账号失败（打开后需手动选择新账号）：%v", err)
			}
		}
		if err := foxmailenv.OpenFoxmail(root); err != nil {
			report.OpenError = "账号已创建，但打开 Foxmail 失败：" + err.Error()
		} else {
			report.Opened = true
		}
	}
	return report, nil
}
