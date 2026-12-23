package foxmailenv

import (
	"os"
	"strings"
)

// ReplaceRegisteredAccount replaces oldEmail with newEmail in FMStorage.list while
// preserving the original encoding, line prefix, EOL style and trailing newline semantics.
func ReplaceRegisteredAccount(root, oldEmail, newEmail string) (bool, string) {
	if !IsWindows {
		return false, "macOS 不需要登记表"
	}
	oldEmail = strings.TrimSpace(oldEmail)
	newEmail = strings.TrimSpace(newEmail)
	if !strings.Contains(oldEmail, "@") || !strings.Contains(newEmail, "@") {
		return false, "不是有效的邮箱地址"
	}
	path := StorageListPath(root)
	if path == "" {
		return false, "没有设置 Foxmail 数据目录"
	}
	raw := readRaw(path)
	if len(raw) == 0 {
		return false, "登记表是空的"
	}
	v := parseListView(raw)
	newLower := strings.ToLower(newEmail)
	for _, l := range v.lines {
		if strings.EqualFold(v.emailOf(l), newLower) && !strings.EqualFold(newLower, oldEmail) {
			return false, "登记表里已经有目标邮箱"
		}
	}
	replaced := false
	lines := make([][]byte, 0, len(v.lines))
	for _, l := range v.lines {
		if !replaced && strings.EqualFold(v.emailOf(l), oldEmail) {
			text := string(l)
			if v.codec != listBytes {
				text = v.decodeLine(l)
			}
			loc := emailRe.FindStringIndex(text)
			if loc == nil {
				return false, "登记表里的旧账号行格式异常"
			}
			next := text[:loc[0]] + newEmail + text[loc[1]:]
			if v.codec == listBytes {
				l = []byte(next)
			} else {
				l = v.encodeLine(next)
			}
			replaced = true
		}
		lines = append(lines, l)
	}
	if !replaced {
		return false, "登记表里没有旧账号"
	}
	if err := os.WriteFile(path, v.join(lines), 0o644); err != nil {
		return false, "写不了 " + path + "：" + err.Error()
	}
	return true, "已更新 FMStorage.list 登记"
}
