//go:build windows

package foxmailenv

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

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

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidFileOpenDialog = comGUID{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileDialog      = comGUID{0x42F85136, 0xDB7E, 0x439C, [8]byte{0x85, 0xF1, 0xE4, 0x07, 0x5D, 0x13, 0x5F, 0xC8}}
)

const (
	coInitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1
	fosNoChangeDir          = 0x8
	fosPickFolders          = 0x20
	fosForceFileSystem      = 0x40
	fosPathMustExist        = 0x800
	sigdnFileSysPath        = 0x80058000
	hrCancelled             = int32(-2147023673) // 0x800704C7
)

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var buf []uint16
	for ptr := p; *ptr != 0; ptr = (*uint16)(unsafe.Add(unsafe.Pointer(ptr), 2)) {
		buf = append(buf, *ptr)
	}
	return syscall.UTF16ToString(buf)
}

func ptrFromUintptr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func comCall(ptr uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(ptrFromUintptr(ptr))
	fn := *(*uintptr)(unsafe.Add(ptrFromUintptr(vtbl), uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, ptr)
	callArgs = append(callArgs, args...)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	return r
}

// PickFolder opens the modern Windows IFileOpenDialog folder picker natively
// (Vista+, compatible with Windows 7 SP1) without launching PowerShell.
func PickFolder(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "选择文件夹"
	}
	pickFolderMu.Lock()
	defer pickFolderMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ole32 := syscall.NewLazyDLL("ole32.dll")
	hr, _, _ := ole32.NewProc("CoInitializeEx").Call(0, coInitApartmentThreaded)
	if int32(hr) < 0 {
		return "", fmt.Errorf("初始化 COM 失败：0x%08X", uint32(hr))
	}
	defer ole32.NewProc("CoUninitialize").Call()

	var dialog uintptr
	hr, _, _ = ole32.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileDialog)), uintptr(unsafe.Pointer(&dialog)),
	)
	if int32(hr) < 0 || dialog == 0 {
		return "", fmt.Errorf("创建文件夹选择框失败：0x%08X", uint32(hr))
	}
	defer comCall(dialog, 2) // Release

	var options uint32
	comCall(dialog, 10, uintptr(unsafe.Pointer(&options))) // GetOptions
	options |= fosPickFolders | fosForceFileSystem | fosPathMustExist | fosNoChangeDir
	comCall(dialog, 9, uintptr(options)) // SetOptions

	titlePtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return "", fmt.Errorf("文件夹选择框标题无效：%w", err)
	}
	comCall(dialog, 17, uintptr(unsafe.Pointer(titlePtr))) // SetTitle
	runtime.KeepAlive(titlePtr)

	if hres := int32(comCall(dialog, 3, 0)); hres < 0 {
		if hres == hrCancelled {
			return "", ErrPickFolderCancelled
		}
		return "", fmt.Errorf("选择文件夹失败：0x%08X", uint32(hres))
	}

	var item uintptr
	if hres := int32(comCall(dialog, 20, uintptr(unsafe.Pointer(&item)))); hres < 0 || item == 0 {
		return "", fmt.Errorf("获取所选文件夹失败：0x%08X", uint32(hres))
	}
	defer comCall(item, 2) // Release

	var namePtr uintptr
	if hres := int32(comCall(item, 5, sigdnFileSysPath, uintptr(unsafe.Pointer(&namePtr)))); hres < 0 || namePtr == 0 {
		return "", fmt.Errorf("读取所选文件夹路径失败：0x%08X", uint32(hres))
	}
	defer ole32.NewProc("CoTaskMemFree").Call(namePtr)
	dir := strings.TrimSpace(utf16PtrToString((*uint16)(ptrFromUintptr(namePtr))))
	if dir == "" {
		return "", ErrPickFolderCancelled
	}
	return dir, nil
}

var _ = strconv.Itoa
