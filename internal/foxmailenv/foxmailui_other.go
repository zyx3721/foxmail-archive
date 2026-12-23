//go:build !windows

package foxmailenv

import "errors"

// ActivateFoxmailAccount is a Windows-only helper.
func ActivateFoxmailAccount(root, accountName string) error {
	return errors.New("仅 Windows 支持切换 Foxmail 活动账号")
}
