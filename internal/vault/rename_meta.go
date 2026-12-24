package vault

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailenv"
)

// updateBackupIdentity rewrites mailbox identity metadata inside a renamed backup directory.
func updateBackupIdentity(dir, mailbox string) error {
	if err := updateKeyValueIdentity(filepath.Join(dir, "config", "key_value.db"), mailbox); err != nil {
		return err
	}
	if err := updateArchiveMarker(filepath.Join(dir, ".mail_archive.json"), mailbox); err != nil {
		return err
	}
	if err := foxmailenv.RenameWindowsAccountProfile(dir, mailbox); err != nil {
		return err
	}
	return nil
}

func localPartOfMailbox(mailbox string) string {
	if i := strings.IndexByte(mailbox, '@'); i > 0 {
		return mailbox[:i]
	}
	return mailbox
}

func updateKeyValueIdentity(dbPath, mailbox string) error {
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("检查账号配置文件失败：%w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("打开账号配置文件失败：%w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, _ = db.Exec(`PRAGMA busy_timeout=5000`)
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("更新账号配置失败：%w", err)
	}
	defer tx.Rollback()
	values := map[string]string{
		"bind_account": mailbox,
		"name":         mailbox,
		"showname":     mailbox,
		"imapname":     mailbox,
		"exchangename": mailbox,
		"pop3name":     mailbox,
		"smapname":     mailbox,
		"nickname":     localPartOfMailbox(mailbox),
	}
	for key, val := range values {
		res, err := tx.Exec(`UPDATE key_value SET val=? WHERE key=?`, val, key)
		if err != nil {
			return fmt.Errorf("更新账号配置 %s 失败：%w", key, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := tx.Exec(`INSERT INTO key_value(key, val) VALUES(?, ?)`, key, val); err != nil {
				return fmt.Errorf("写入账号配置 %s 失败：%w", key, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("保存账号配置失败：%w", err)
	}
	return nil
}

func updateArchiveMarker(path, mailbox string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取归档标记失败：%w", err)
	}
	var marker map[string]any
	if err := json.Unmarshal(data, &marker); err != nil {
		return fmt.Errorf("解析归档标记失败：%w", err)
	}
	marker["mailbox"] = mailbox
	marker["renamed_at"] = time.Now().Format("2006-01-02 15:04:05")
	out, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return fmt.Errorf("生成归档标记失败：%w", err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return fmt.Errorf("写入归档标记失败：%w", err)
	}
	return nil
}

// renameBackupWarnings reports generated Foxmail shell accounts that still reference the old name.
func (s *Service) renameBackupWarnings(oldName, newName string) []string {
	if !foxmailenv.IsWindows {
		return nil
	}
	root := s.FoxmailRoot()
	if root == "" {
		return nil
	}
	oldDir := filepath.Join(root, foxmailenv.AccountsDirName(), oldName)
	if foxmailenv.IsGeneratedWindowsAccount(oldDir) {
		return []string{fmt.Sprintf("Foxmail 中仍保留旧账号「%s」，如不再使用建议在 Foxmail 中删除后重新灌入「%s」", oldName, newName)}
	}
	return nil
}
