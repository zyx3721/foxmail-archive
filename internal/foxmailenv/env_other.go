//go:build !windows && !darwin

package foxmailenv

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

func InitConsole() {}

func detectRootUncached() string { return "" }

func DefaultRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents", "Foxmail")
}

func FoxmailRunning() bool { return false }

func QuitFoxmail(time.Duration) bool { return true }

func FoxmailExe(_ ...string) string { return "" }

func OpenFoxmail(_ ...string) error { return errors.New("当前平台不支持打开 Foxmail") }

func Reveal(path string) error { return errors.New("当前平台不支持定位文件") }

func OpenBrowser(url string) error { return errors.New("当前平台不支持自动打开浏览器") }
