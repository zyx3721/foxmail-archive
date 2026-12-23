package foxmailenv

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	AccountFormatWindows = "windows"
	AccountFormatMac     = "mac"
)

// AccountFormat identifies the on-disk format of a Foxmail account directory.
func AccountFormat(dir string) string {
	if dir == "" {
		return ""
	}
	if st, err := os.Stat(filepath.Join(dir, "Accounts", "Account.rec0")); err == nil && !st.IsDir() {
		return AccountFormatWindows
	}
	if st, err := os.Stat(filepath.Join(dir, "messages.db")); err == nil && !st.IsDir() {
		if mail, err := os.Stat(filepath.Join(dir, "Mail")); err == nil && mail.IsDir() {
			return AccountFormatMac
		}
	}
	return ""
}

// HasAccountDir reports whether Foxmail already has a directory named accountName.
func HasAccountDir(root, accountName string) bool {
	root = strings.TrimSpace(root)
	if root == "" {
		return false
	}
	name, err := SafeAccountName(accountName)
	if err != nil || name == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(root, AccountsDirName(), name))
	return err == nil && st.IsDir()
}
