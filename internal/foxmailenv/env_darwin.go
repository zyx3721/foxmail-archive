//go:build darwin

package foxmailenv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func InitConsole() {}

func macRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Containers", "com.tencent.Foxmail", "Data", "Library", "Foxmail")
}

func detectRootUncached() string {
	p := macRoot()
	if LooksLikeRoot(p) {
		return p
	}
	return ""
}

func DefaultRoot() string { return macRoot() }

func FoxmailRunning() bool {
	cmd := exec.Command("pgrep", "-x", "Foxmail")
	return cmd.Run() == nil
}

func QuitFoxmail(timeout time.Duration) bool {
	if !FoxmailRunning() {
		return true
	}
	_ = exec.Command("osascript", "-e", `tell application "Foxmail" to quit`).Run()
	if WaitForQuit(timeout / 2) {
		return true
	}
	_ = exec.Command("pkill", "-x", "Foxmail").Run()
	return WaitForQuit(timeout / 2)
}

func FoxmailExe(_ ...string) string {
	if _, err := os.Stat("/Applications/Foxmail.app"); err == nil {
		return "/Applications/Foxmail.app"
	}
	return ""
}

func OpenFoxmail(_ ...string) error {
	out, err := exec.Command("open", "-a", "Foxmail").CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("打开 Foxmail 失败：%s", msg)
		}
		return fmt.Errorf("打开 Foxmail 失败：%w", err)
	}
	return nil
}

func Reveal(path string) error {
	return exec.Command("open", "-R", path).Start()
}

func OpenBrowser(url string) error {
	return exec.Command("open", url).Start()
}

// PickFolder opens the native macOS folder chooser and returns the selected directory.
func PickFolder(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "选择文件夹"
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(title, `\`, `\\`), `"`, `\"`)
	pickFolderMu.Lock()
	defer pickFolderMu.Unlock()
	script := `POSIX path of (choose folder with prompt "` + escaped + `")`
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		msg := strings.ToLower(err.Error())
		if ee, ok := err.(*exec.ExitError); ok {
			msg += " " + strings.ToLower(string(ee.Stderr))
		}
		if strings.Contains(msg, "-128") || strings.Contains(msg, "user canceled") || strings.Contains(msg, "用户取消") {
			return "", ErrPickFolderCancelled
		}
		return "", fmt.Errorf("选择文件夹失败：%w", err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", ErrPickFolderCancelled
	}
	if len(dir) > 1 {
		dir = strings.TrimRight(dir, "/")
	}
	return dir, nil
}
