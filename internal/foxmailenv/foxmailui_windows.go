//go:build windows

package foxmailenv

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ActivateFoxmailAccount points Foxmail's active account node at accountName before startup,
// so Foxmail opens that account and starts loading its INBOX without a manual folder click.
func ActivateFoxmailAccount(root, accountName string) error {
	root = strings.TrimSpace(root)
	if root == "" {
		return errors.New("还没有探测到 Foxmail 数据目录")
	}
	accountName, err := SafeAccountName(accountName)
	if err != nil {
		return err
	}
	gidRaw, err := os.ReadFile(filepath.Join(root, AccountsDirName(), accountName, "FMStorage.gid"))
	if err != nil {
		return fmt.Errorf("读取账号 GID 失败：%w", err)
	}
	gid := strings.ToUpper(strings.TrimSpace(string(gidRaw)))
	if len(gid) != 36 {
		return errors.New("账号 GID 格式异常")
	}
	iniPath := filepath.Join(root, "Global", "Config", "System.ini")
	raw, err := os.ReadFile(iniPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取 Foxmail 配置失败：%w", err)
	}
	marker := []byte("ActiveAccNodeId={")
	idx := bytes.Index(raw, marker)
	if idx < 0 {
		return nil
	}
	start := idx + len(marker)
	relEnd := bytes.IndexByte(raw[start:], '}')
	if relEnd != 36 {
		return errors.New("Foxmail 活动账号配置格式异常")
	}
	out := append([]byte(nil), raw...)
	copy(out[start:start+36], []byte(gid))
	if bytes.Equal(out, raw) {
		return nil
	}
	if err := os.WriteFile(iniPath, out, 0o644); err != nil {
		return fmt.Errorf("更新 Foxmail 活动账号失败：%w", err)
	}
	return nil
}
