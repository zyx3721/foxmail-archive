package archiver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailprofile"
	"foxmail-archive/internal/store"
)

// renameProfileDir renames a freshly built profile into the backup dir, retrying briefly on Windows locks.
func renameProfileDir(src, dst string) error {
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if attempt < 3 {
			time.Sleep(time.Duration(100*(attempt+1)) * time.Millisecond)
		}
	}
	return err
}

func foxmailProfileReady(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "messages.db"))
	if err != nil || st.IsDir() {
		return false
	}
	st, err = os.Stat(filepath.Join(dir, "Mail"))
	return err == nil && st.IsDir()
}

// EnsureFoxmailProfiles writes selected tasks' Foxmail account directories into destDir.
// Existing complete profiles are reused; missing profiles are generated from the archive zip.
func (m *Manager) EnsureFoxmailProfiles(taskIDs []string, destDir string) ([]map[string]any, error) {
	m.backupMu.Lock()
	defer m.backupMu.Unlock()
	if len(taskIDs) == 0 {
		return nil, errors.New("没有选中归档任务")
	}
	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		return nil, errors.New("还没有设置备份库目录，请先在「设置」中填写备份库目录")
	}
	destDir = filepath.Clean(destDir)
	if st, err := os.Stat(destDir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("备份库目录不存在或不是文件夹：%s", destDir)
	}
	type profilePlan struct {
		task   *store.Task
		name   string
		target string
		reused bool
		mails  int
		boxes  int
	}
	seen := map[string]bool{}
	plans := make([]profilePlan, 0, len(taskIDs))
	for _, id := range taskIDs {
		t, err := m.st.GetTask(id)
		if err != nil || t == nil {
			return nil, errors.New("任务不存在：" + id)
		}
		if t.ZipPath == "" || !fileExists(t.ZipPath) {
			return nil, fmt.Errorf("任务 %s 的归档文件已不在磁盘上", t.Mailbox)
		}
		name := foxmailprofile.SafeDirName(t.Mailbox)
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("同一次导入里有重复邮箱：%s", t.Mailbox)
		}
		seen[key] = true
		target := filepath.Join(destDir, name)
		p := profilePlan{task: t, name: name, target: target}
		if st, err := os.Stat(target); err == nil {
			if !st.IsDir() || !foxmailProfileReady(target) {
				return nil, fmt.Errorf("备份库已存在同名目录且不是完整的 Foxmail 账号：%s", name)
			}
			p.reused = true
			p.mails = t.MailCount
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("检查备份库目录失败：%w", err)
		}
		plans = append(plans, p)
	}
	fresh := false
	for _, p := range plans {
		if !p.reused {
			fresh = true
			break
		}
	}
	if fresh {
		tempDir, err := os.MkdirTemp(destDir, ".foxmail-import-")
		if err != nil {
			return nil, fmt.Errorf("创建临时目录失败：%w", err)
		}
		defer os.RemoveAll(tempDir)
		tpl := m.templateProfileForExport()
		for i := range plans {
			p := &plans[i]
			if p.reused {
				continue
			}
			mails, boxes, err := m.buildFoxmailProfileDir(filepath.Join(tempDir, p.name), p.task, tpl)
			if err != nil {
				return nil, err
			}
			p.mails, p.boxes = mails, boxes
		}
		moved := make([]string, 0, len(plans))
		cleanupMoved := func() {
			for _, dst := range moved {
				_ = os.RemoveAll(dst)
			}
		}
		for i := range plans {
			p := &plans[i]
			if p.reused {
				continue
			}
			if st, err := os.Stat(p.target); err == nil {
				if st.IsDir() && foxmailProfileReady(p.target) {
					p.reused = true
					continue
				}
				cleanupMoved()
				return nil, fmt.Errorf("备份库已存在同名目录且不是完整的 Foxmail 账号：%s", p.name)
			} else if !os.IsNotExist(err) {
				cleanupMoved()
				return nil, fmt.Errorf("检查备份库目录失败：%w", err)
			}
			if err := renameProfileDir(filepath.Join(tempDir, p.name), p.target); err != nil {
				cleanupMoved()
				return nil, fmt.Errorf("写入备份库失败（目标目录可能被 Foxmail、杀毒软件或资源管理器占用，请稍后重试）：%w", err)
			}
			moved = append(moved, p.target)
		}
	}
	results := make([]map[string]any, 0, len(plans))
	for _, p := range plans {
		results = append(results, map[string]any{
			"task_id": p.task.ID, "mailbox": p.task.Mailbox, "account": p.name,
			"dir": p.target, "mails": p.mails, "boxes": p.boxes, "reused": p.reused,
		})
	}
	return results, nil
}
