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
// Accounts use deterministic fixed-length local.test aliases and connect to 127.0.0.1:<port> without SSL.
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
	type pendingItem struct {
		idx  int
		name string
	}
	var pending []pendingItem
	var repairs []pendingItem
	for i, name := range names {
		loginEmail := foxmailenv.WindowsImapLoginEmail(name)
		item := IngestItem{Name: name, LoginEmail: loginEmail}
		if !backupProfileReady(bdir, name) {
			item.Status = "failed"
			item.Message = "备份库中没有可灌入的账号目录（缺少 messages.db 或 Mail）"
			report.Items[i] = item
			continue
		}
		target := filepath.Join(storageDir, loginEmail)
		item.Dir = target
		if _, err := os.Stat(target); err == nil {
			item.Status = "skipped"
			item.Message = "Foxmail 中已存在同名账号目录"
			report.Items[i] = item
			if _, err := os.Stat(filepath.Join(target, "Accounts", "Account.cfg")); err == nil {
				repairs = append(repairs, pendingItem{idx: i, name: name})
			}
			continue
		}
		if registered[strings.ToLower(loginEmail)] {
			item.Status = "skipped"
			item.Message = "Foxmail 登记表中已存在该账号"
			report.Items[i] = item
			continue
		}
		report.Items[i] = item
		pending = append(pending, pendingItem{idx: i, name: name})
	}
	if len(pending) > 0 || len(repairs) > 0 {
		if err := foxmailenv.EnsureStopped(); err != nil {
			return nil, fmt.Errorf("退出 Foxmail 失败：%w", err)
		}
		for _, p := range repairs {
			item := &report.Items[p.idx]
			if err := foxmailenv.UpdateWindowsAccountDisplay(root, p.name); err != nil {
				item.Message = "Foxmail 中已存在同名账号目录；更新显示名失败：" + err.Error()
			} else {
				item.Message = "Foxmail 中已存在同名账号目录（已同步原始邮箱显示名）"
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
		}
	}
	report.fillCounts()
	if report.Created > 0 {
		s.notify("vault-changed")
		if err := foxmailenv.OpenFoxmail(root); err != nil {
			report.OpenError = "账号已创建，但打开 Foxmail 失败：" + err.Error()
		} else {
			report.Opened = true
		}
	}
	return report, nil
}
