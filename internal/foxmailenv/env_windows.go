//go:build windows

package foxmailenv

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

const createNoWindow = 0x08000000

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

func InitConsole() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	setOut := kernel32.NewProc("SetConsoleOutputCP")
	setIn := kernel32.NewProc("SetConsoleCP")
	if setOut.Find() == nil {
		_, _, _ = setOut.Call(65001)
	}
	if setIn.Find() == nil {
		_, _, _ = setIn.Call(65001)
	}
}

func addWinRootCandidate(out *[]string, raw string) {
	p := strings.TrimRight(strings.TrimSpace(raw), `\/`)
	if p == "" || !filepath.IsAbs(p) {
		return
	}
	*out = append(*out, p)
	parent := strings.TrimRight(filepath.Dir(p), `\/`)
	if parent != "" && parent != p {
		*out = append(*out, parent)
	}
}

func winRootsFromRegistry() []string {
	var out []string
	keys := []string{
		`Software\Tencent\Foxmail`,
		`Software\WOW6432Node\Tencent\Foxmail`,
		`Software\Tencent\Foxmail\Install`,
	}
	hives := []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE}
	for _, keyPath := range keys {
		for _, hive := range hives {
			k, err := registry.OpenKey(hive, keyPath, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
			if err != nil {
				continue
			}
			names, _ := k.ReadValueNames(-1)
			for _, n := range names {
				val, _, err := k.GetStringValue(n)
				if err != nil || strings.TrimSpace(val) == "" {
					continue
				}
				addWinRootCandidate(&out, extractWinPath(val))
			}
			_ = k.Close()
		}
	}
	return out
}

func extractWinPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		rest := s[1:]
		if i := strings.Index(rest, `"`); i >= 0 {
			s = rest[:i]
		} else {
			s = rest
		}
	}
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, ","); i > 0 {
		if _, err := strconv.Atoi(strings.TrimSpace(s[i+1:])); err == nil {
			s = s[:i]
		}
	}
	lower := strings.ToLower(s)
	if i := strings.Index(lower, ".exe"); i >= 0 {
		end := i + 4
		if end == len(s) || strings.ContainsAny(s[end:end+1], " \t,") {
			s = s[:end]
		}
	}
	if i := strings.IndexAny(s, "\t"); i >= 0 {
		s = s[:i]
	}
	for _, sep := range []string{" /", " -"} {
		if i := strings.Index(s, sep); i >= 0 {
			s = s[:i]
		}
	}
	s = strings.Trim(s, `"`)
	return strings.TrimRight(strings.TrimSpace(s), `\/`)
}

func winRootsFromUninstall() []string {
	var out []string
	locations := []struct {
		hive registry.Key
		path string
	}{
		{registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	for _, loc := range locations {
		rootKey, err := registry.OpenKey(loc.hive, loc.path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := rootKey.ReadSubKeyNames(-1)
		for _, name := range names {
			sk, err := registry.OpenKey(loc.hive, loc.path+`\`+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			disp, _, _ := sk.GetStringValue("DisplayName")
			if !strings.Contains(strings.ToLower(disp), "foxmail") &&
				!strings.Contains(strings.ToLower(name), "foxmail") {
				_ = sk.Close()
				continue
			}
			for _, valueName := range []string{"InstallLocation", "DisplayIcon", "UninstallString", "InstallSource"} {
				raw, _, err := sk.GetStringValue(valueName)
				if err != nil || strings.TrimSpace(raw) == "" {
					continue
				}
				addWinRootCandidate(&out, extractWinPath(raw))
			}
			_ = sk.Close()
		}
		_ = rootKey.Close()
	}
	return out
}

func winRootsFromCommonPaths() []string {
	var out []string
	env := os.Getenv
	home, _ := os.UserHomeDir()
	bases := []string{
		env("ProgramFiles"), env("ProgramFiles(x86)"), env("ProgramW6432"),
		env("LOCALAPPDATA"), env("APPDATA"), filepath.Join(home, "Documents"), home,
	}
	names := []string{"Foxmail 7.2", "Foxmail", "Foxmail7.2", "Foxmail 7.1",
		filepath.Join("Documents", "Foxmail"), filepath.Join("Documents", "Foxmail 7.2")}
	for _, base := range bases {
		if base == "" {
			continue
		}
		for _, name := range names {
			out = append(out, filepath.Join(base, name))
		}
	}
	for _, drive := range []string{"C", "D", "E", "F", "G", "H"} {
		for _, name := range []string{`Program Files\Foxmail 7.2`, `Program Files (x86)\Foxmail 7.2`, `Program Files\Foxmail`, `Foxmail 7.2`, `Foxmail`} {
			out = append(out, drive+`:\`+name)
		}
	}
	return out
}

func powershellPath() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("powershell.exe"); err == nil {
		return p
	}
	return ""
}

func resolveShortcutTarget(path string) string {
	exe := powershellPath()
	if exe == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	script := `$s=(New-Object -ComObject WScript.Shell).CreateShortcut('` +
		strings.ReplaceAll(path, "'", "''") + `'); [Console]::Out.Write($s.TargetPath)`
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func winRootsFromShortcuts() []string {
	var out []string
	var dirs []string
	if pd := os.Getenv("ProgramData"); pd != "" {
		dirs = append(dirs, filepath.Join(pd, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		dirs = append(dirs, filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if pub := os.Getenv("PUBLIC"); pub != "" {
		dirs = append(dirs, filepath.Join(pub, "Desktop"))
	}
	if home, _ := os.UserHomeDir(); home != "" {
		dirs = append(dirs, filepath.Join(home, "Desktop"))
	}
	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			name := strings.ToLower(d.Name())
			if !strings.HasSuffix(name, ".lnk") || !strings.Contains(name, "foxmail") {
				return nil
			}
			if target := resolveShortcutTarget(p); target != "" {
				addWinRootCandidate(&out, target)
			}
			return nil
		})
	}
	return out
}

func winRootsFromDriveScan() []string {
	var out []string
	skip := map[string]bool{
		"windows": true, "$recycle.bin": true, "system volume information": true,
		"program files": true, "program files (x86)": true, "programdata": true,
		"users": true, "perflogs": true, "recovery": true, "msocache": true,
		"documents and settings": true, "config.msi": true,
	}
	for _, drive := range []string{"C", "D", "E", "F", "G", "H"} {
		root := drive + `:\`
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			lower := strings.ToLower(name)
			if strings.HasPrefix(name, "$") || strings.HasPrefix(name, ".") || skip[lower] {
				continue
			}
			full := filepath.Join(root, name)
			if strings.Contains(lower, "foxmail") {
				out = append(out, full)
				continue
			}
			subs, err := os.ReadDir(full)
			if err != nil {
				continue
			}
			checked := 0
			for _, se := range subs {
				if !se.IsDir() {
					continue
				}
				checked++
				if checked > 200 {
					break
				}
				if strings.Contains(strings.ToLower(se.Name()), "foxmail") {
					out = append(out, filepath.Join(full, se.Name()))
				}
			}
		}
	}
	return out
}

func detectRootUncached() string {
	seen := map[string]bool{}
	try := func(paths []string) string {
		for _, p := range paths {
			p = strings.TrimRight(strings.TrimSpace(p), `\/`)
			key := strings.ToLower(p)
			if p == "" || seen[key] {
				continue
			}
			seen[key] = true
			if LooksLikeRoot(p) {
				return p
			}
		}
		return ""
	}
	groups := []func() []string{
		winRootsFromRegistry,
		winRootsFromUninstall,
		winRootsFromCommonPaths,
		winRootsFromShortcuts,
		winRootsFromDriveScan,
	}
	for _, group := range groups {
		if root := try(group()); root != "" {
			return root
		}
	}
	return ""
}

func DefaultRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents", "Foxmail 7.2")
}

func FoxmailRunning() bool {
	cmd := hiddenCmd("tasklist", "/FI", "IMAGENAME eq Foxmail.exe", "/NH")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "foxmail.exe")
}

func QuitFoxmail(timeout time.Duration) bool {
	if !FoxmailRunning() {
		return true
	}
	_ = hiddenCmd("taskkill", "/IM", "Foxmail.exe").Run()
	if WaitForQuit(timeout / 2) {
		return true
	}
	_ = hiddenCmd("taskkill", "/IM", "Foxmail.exe", "/F", "/T").Run()
	return WaitForQuit(timeout / 2)
}

var (
	exeOnce       sync.Once
	discoveredExe string
)

func foxmailExeIn(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), `\/`)
	if base == "" {
		return ""
	}
	p := base
	if !strings.HasSuffix(strings.ToLower(p), ".exe") {
		p = filepath.Join(base, "Foxmail.exe")
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

func FoxmailExe(roots ...string) string {
	var candidates []string
	addRoot := func(root string) {
		root = strings.TrimRight(strings.TrimSpace(root), `\/`)
		if root == "" {
			return
		}
		candidates = append(candidates, root)
		if parent := filepath.Dir(root); parent != "" && parent != root {
			candidates = append(candidates, parent)
		}
	}
	for _, root := range roots {
		addRoot(root)
	}
	addRoot(os.Getenv("FOXMAIL_ROOT"))
	for _, base := range candidates {
		if exe := foxmailExeIn(base); exe != "" {
			return exe
		}
	}
	exeOnce.Do(func() {
		groups := []func() []string{
			winRootsFromRegistry,
			winRootsFromUninstall,
			winRootsFromCommonPaths,
			winRootsFromShortcuts,
			winRootsFromDriveScan,
		}
		for _, group := range groups {
			for _, base := range group() {
				if exe := foxmailExeIn(base); exe != "" {
					discoveredExe = exe
					return
				}
			}
		}
	})
	return discoveredExe
}

func OpenFoxmail(roots ...string) error {
	exe := FoxmailExe(roots...)
	if exe == "" {
		return fmt.Errorf("打开 Foxmail 失败：找不到 Foxmail.exe，请在「设置」确认 Foxmail 数据目录，或手动打开 Foxmail")
	}
	// Foxmail is a GUI app; do not hide its window or use CREATE_NO_WINDOW here.
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("打开 Foxmail 失败：%w", err)
	}
	return nil
}

func Reveal(path string) error {
	clean := filepath.Clean(path)
	exe := "explorer.exe"
	if root := os.Getenv("SystemRoot"); root != "" {
		candidate := filepath.Join(root, "explorer.exe")
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			exe = candidate
		}
	}
	// Explorer parses its own command line; quote only the path after /select,
	// and do not hide the window, otherwise the folder window never appears.
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `"` + exe + `" /select,"` + strings.ReplaceAll(clean, `"`, "") + `"`,
	}
	return cmd.Start()
}

func OpenBrowser(url string) error {
	cmd := hiddenCmd("rundll32", "url.dll,FileProtocolHandler", url)
	return cmd.Start()
}

// PickFolder opens the native Windows folder picker and returns the selected directory.
func PickFolder(title string) (string, error) {
	exe := powershellPath()
	if exe == "" {
		return "", fmt.Errorf("找不到 PowerShell，无法打开文件夹选择框")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "选择文件夹"
	}
	pickFolderMu.Lock()
	defer pickFolderMu.Unlock()
	script := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`Add-Type -AssemblyName System.Windows.Forms; ` +
		`$d = New-Object System.Windows.Forms.FolderBrowserDialog; ` +
		`$d.Description = '` + strings.ReplaceAll(title, "'", "''") + `'; ` +
		`$d.ShowNewFolderButton = $true; ` +
		`if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }`
	cmd := exec.Command(exe, "-STA", "-NoProfile", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && strings.TrimSpace(string(ee.Stderr)) != "" {
			return "", fmt.Errorf("选择文件夹失败：%s", strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("选择文件夹失败：%w", err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", ErrPickFolderCancelled
	}
	return dir, nil
}

var _ = strconv.Itoa
