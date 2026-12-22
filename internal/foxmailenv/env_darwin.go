//go:build darwin

package foxmailenv

import (
	"os"
	"os/exec"
	"path/filepath"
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
	return exec.Command("open", "-a", "Foxmail").Start()
}

func Reveal(path string) error {
	return exec.Command("open", "-R", path).Start()
}

func OpenBrowser(url string) error {
	return exec.Command("open", url).Start()
}
