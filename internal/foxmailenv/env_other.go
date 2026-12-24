//go:build !windows && !darwin

package foxmailenv

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// PickFolder uses zenity or kdialog on Linux/other desktop platforms.
func PickFolder(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "选择文件夹"
	}
	pickFolderMu.Lock()
	defer pickFolderMu.Unlock()
	if p, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command(p, "--file-selection", "--directory", "--title="+title).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrPickFolderCancelled
			}
			return "", fmt.Errorf("选择文件夹失败：%w", err)
		}
		dir := strings.TrimSpace(string(out))
		if dir == "" {
			return "", ErrPickFolderCancelled
		}
		return dir, nil
	}
	if p, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command(p, "--getexistingdirectory", ".", "--title", title).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrPickFolderCancelled
			}
			return "", fmt.Errorf("选择文件夹失败：%w", err)
		}
		dir := strings.TrimSpace(string(out))
		if dir == "" {
			return "", ErrPickFolderCancelled
		}
		return dir, nil
	}
	return "", errors.New("当前平台不支持图形化选择文件夹，请手动输入路径")
}
