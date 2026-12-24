// Package foxmailenv isolates platform differences between Windows (Foxmail 7.2
// Storage + FMStorage.list) and macOS (Foxmail for Mac Profiles + messages.db).
package foxmailenv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const ListName = "FMStorage.list"

// ErrPickFolderCancelled is returned when the user cancels the native folder picker.
var ErrPickFolderCancelled = errors.New("已取消选择文件夹")

var pickFolderMu sync.Mutex

var (
	IsWindows = runtime.GOOS == "windows"
	IsMac     = runtime.GOOS == "darwin"
)

func Platform() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	default:
		return runtime.GOOS
	}
}

func AccountsDirName() string {
	if IsWindows {
		return "Storage"
	}
	return "Profiles"
}

func StorageListPath(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, ListName)
}

func LooksLikeRoot(path string) bool {
	if path == "" {
		return false
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return false
	}
	for _, name := range []string{"Storage", "Profiles", ListName} {
		if _, err := os.Stat(filepath.Join(path, name)); err == nil {
			return true
		}
	}
	return false
}

var (
	detectOnce   sync.Once
	detectedRoot string
)

// DetectRoot returns the cached auto-detected Foxmail data root. Detection runs at most
// once per process and is only invoked when no explicit data root is configured.
func DetectRoot() string {
	detectOnce.Do(func() { detectedRoot = detectRootUncached() })
	return detectedRoot
}

// RootResolution describes which source supplied the effective Foxmail data root.
type RootResolution struct {
	Root   string
	Source string // env / configured / detected / none
}

// ResolveRoot picks the effective Foxmail data root. An explicit env or saved path is
// returned as-is without running detection; detection only runs when both are empty.
func ResolveRoot(configured string) RootResolution {
	return resolveRoot(configured, DetectRoot)
}

func resolveRoot(configured string, detect func() string) RootResolution {
	if override := strings.TrimSpace(os.Getenv("FOXMAIL_ROOT")); override != "" {
		return RootResolution{Root: filepath.Clean(override), Source: "env"}
	}
	if v := strings.TrimSpace(configured); v != "" {
		return RootResolution{Root: filepath.Clean(v), Source: "configured"}
	}
	if detect != nil {
		if detected := detect(); detected != "" {
			return RootResolution{Root: detected, Source: "detected"}
		}
	}
	return RootResolution{Source: "none"}
}

func FoxmailRoot(configured string) string {
	return ResolveRoot(configured).Root
}

// IsAccountDir checks whether a directory looks like a Foxmail account.
// On Windows every non-empty first-level directory under Storage counts.
func IsAccountDir(path string) bool {
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return false
	}
	if IsWindows {
		return true
	}
	if _, err := os.Stat(filepath.Join(path, "messages.db")); err == nil {
		return true
	}
	return false
}

func readRaw(path string) []byte {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

func splitRaw(raw []byte) ([][]byte, []byte) {
	eol := []byte{10}
	if bytes.Contains(raw, []byte{13, 10}) {
		eol = []byte{13, 10}
	}
	return bytes.Split(raw, eol), eol
}

var emailRe = regexp.MustCompile(`[^\\/[:space:]|;,"'()<>]+@[^\\/[:space:]|;,"'()<>]+`)

type listCodec int

const (
	listBytes listCodec = iota
	listUTF16LE
	listUTF16BE
)

type listView struct {
	codec    listCodec
	bom      []byte
	lines    [][]byte
	eol      []byte
	trailing bool
}

func detectUTF16NoBOM(b []byte) listCodec {
	if len(b) < 4 || len(b)%2 != 0 {
		return listBytes
	}
	limit := len(b)
	if limit > 256 {
		limit = 256
	}
	zerosEven, zerosOdd := 0, 0
	for i := 0; i+1 < limit; i += 2 {
		if b[i] == 0 {
			zerosEven++
		}
		if b[i+1] == 0 {
			zerosOdd++
		}
	}
	if zerosOdd > limit/8 && zerosOdd > zerosEven*2 {
		return listUTF16LE
	}
	if zerosEven > limit/8 && zerosEven > zerosOdd*2 {
		return listUTF16BE
	}
	return listBytes
}

func decodeUTF16(b []byte, bigEndian bool) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
	}
	return string(utf16.Decode(u))
}

func encodeUTF16(s string, bigEndian bool) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(u)*2)
	for _, c := range u {
		if bigEndian {
			out = append(out, byte(c>>8), byte(c))
		} else {
			out = append(out, byte(c), byte(c>>8))
		}
	}
	return out
}

func parseListView(raw []byte) listView {
	codec := listBytes
	var bom []byte
	switch {
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		codec = listUTF16LE
		bom = raw[:2]
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		codec = listUTF16BE
		bom = raw[:2]
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		bom = raw[:3]
	default:
		codec = detectUTF16NoBOM(raw)
	}
	payload := raw
	if len(bom) > 0 {
		payload = raw[len(bom):]
	}
	if codec == listBytes {
		eol := []byte{10}
		if bytes.Contains(payload, []byte{13, 10}) {
			eol = []byte{13, 10}
		}
		return listView{
			codec:    codec,
			bom:      bom,
			eol:      eol,
			lines:    bytes.Split(payload, eol),
			trailing: len(payload) > 0 && bytes.HasSuffix(payload, eol),
		}
	}
	crlf := []byte{0x0d, 0x00, 0x0a, 0x00}
	lf := []byte{0x0a, 0x00}
	if codec == listUTF16BE {
		crlf = []byte{0x00, 0x0d, 0x00, 0x0a}
		lf = []byte{0x00, 0x0a}
	}
	eol := crlf
	if !bytes.Contains(payload, crlf) && bytes.Contains(payload, lf) {
		eol = lf
	}
	return listView{
		codec:    codec,
		bom:      bom,
		eol:      eol,
		lines:    bytes.Split(payload, eol),
		trailing: len(payload) > 0 && bytes.HasSuffix(payload, eol),
	}
}

func (v listView) decodeLine(line []byte) string {
	if v.codec == listUTF16LE || v.codec == listUTF16BE {
		return decodeUTF16(line, v.codec == listUTF16BE)
	}
	return string(line)
}

func (v listView) encodeLine(s string) []byte {
	if v.codec == listUTF16LE || v.codec == listUTF16BE {
		return encodeUTF16(s, v.codec == listUTF16BE)
	}
	return []byte(s)
}

func (v listView) isBlank(line []byte) bool {
	if v.codec == listBytes {
		return len(bytes.TrimSpace(line)) == 0
	}
	return strings.TrimSpace(v.decodeLine(line)) == ""
}

func (v listView) isComment(line []byte) bool {
	if v.codec == listBytes {
		trimmed := bytes.TrimSpace(line)
		return len(trimmed) > 0 && trimmed[0] == '#'
	}
	return strings.HasPrefix(strings.TrimSpace(v.decodeLine(line)), "#")
}

func (v listView) emailOf(line []byte) string {
	if v.codec == listBytes {
		return LineEmail(line)
	}
	m := emailRe.FindString(v.decodeLine(line))
	if m == "" {
		return ""
	}
	return strings.ToLower(m)
}

func (v listView) join(lines [][]byte) []byte {
	payload := bytes.Join(lines, v.eol)
	if len(payload) == 0 && len(v.bom) == 0 {
		return nil
	}
	out := make([]byte, 0, len(v.bom)+len(payload)+len(v.eol))
	out = append(out, v.bom...)
	out = append(out, payload...)
	if v.trailing && len(payload) > 0 {
		out = append(out, v.eol...)
	}
	return out
}

// LineEmail extracts an email address from one FMStorage.list line.
func LineEmail(line []byte) string {
	if codec := detectUTF16NoBOM(line); codec != listBytes {
		if m := emailRe.FindString(decodeUTF16(line, codec == listUTF16BE)); m != "" {
			return strings.ToLower(m)
		}
	}
	m := emailRe.Find(line)
	if len(m) == 0 {
		return ""
	}
	return strings.ToLower(string(m))
}

// ListRegistered returns lowercase emails registered in FMStorage.list.
func ListRegistered(root string) map[string]bool {
	out := map[string]bool{}
	v := parseListView(readRaw(StorageListPath(root)))
	for _, line := range v.lines {
		if v.isBlank(line) || v.isComment(line) {
			continue
		}
		if e := v.emailOf(line); e != "" {
			out[e] = true
		}
	}
	return out
}

func (v listView) entryFor(email string, lines [][]byte) []byte {
	for _, line := range lines {
		if v.isBlank(line) {
			continue
		}
		if v.codec == listBytes {
			if loc := emailRe.FindIndex(line); loc != nil {
				out := make([]byte, 0, len(line)+len(email))
				out = append(out, line[:loc[0]]...)
				out = append(out, email...)
				out = append(out, line[loc[1]:]...)
				return out
			}
			continue
		}
		text := v.decodeLine(line)
		if loc := emailRe.FindStringIndex(text); loc != nil {
			return v.encodeLine(text[:loc[0]] + email + text[loc[1]:])
		}
	}
	return v.encodeLine("Storage\\" + email + "\\")
}

// RegisterAccount appends an email to FMStorage.list without re-encoding unrelated bytes.
// It mirrors the legacy byte-level behavior: original EOL style and trailing-newline semantics
// are preserved, and the first real line's prefix format is reused. UTF-16LE/BE and UTF-8 BOM
// files are handled without mixing byte encodings.
func RegisterAccount(root, email string) (bool, string) {
	if !IsWindows {
		return false, "macOS 不需要登记表"
	}
	email = strings.TrimSpace(email)
	if !strings.Contains(email, "@") {
		return false, "不是邮箱地址：" + email
	}
	path := StorageListPath(root)
	if path == "" {
		return false, "没有设置 Foxmail 数据目录"
	}
	raw := readRaw(path)
	v := parseListView(raw)
	for _, l := range v.lines {
		if strings.EqualFold(v.emailOf(l), email) {
			return false, "登记表里已经有了"
		}
	}
	lines := v.lines
	if len(lines) > 0 && v.isBlank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	lines = append(lines, v.entryFor(email, lines))
	out := v.join(lines)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, "写不了 " + path + "：" + err.Error()
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return false, "写不了 " + path + "：" + err.Error()
	}
	return true, "已登记到 FMStorage.list"
}

// UnregisterAccount removes an email line from FMStorage.list using byte-level edits.
func UnregisterAccount(root, email string) (bool, string) {
	if !IsWindows {
		return false, "macOS 不需要登记表"
	}
	email = strings.ToLower(strings.TrimSpace(email))
	path := StorageListPath(root)
	if path == "" {
		return false, "没有登记表"
	}
	raw := readRaw(path)
	if len(raw) == 0 {
		return false, "登记表是空的"
	}
	v := parseListView(raw)
	var kept [][]byte
	hit := false
	for _, l := range v.lines {
		if strings.EqualFold(v.emailOf(l), email) {
			hit = true
			continue
		}
		kept = append(kept, l)
	}
	if !hit {
		return false, "登记表里本来就没有"
	}
	for len(kept) > 0 && v.isBlank(kept[len(kept)-1]) {
		kept = kept[:len(kept)-1]
	}
	if err := os.WriteFile(path, v.join(kept), 0o644); err != nil {
		return false, "写不了 " + path + "：" + err.Error()
	}
	return true, "已从 FMStorage.list 摘掉"
}

// DirSize sums regular file sizes under path.
func DirSize(path string) int64 {
	var total int64
	_ = filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// MovePath renames src to dst, falling back to copy+delete across volumes.
func MovePath(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := CopyDir(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// CopyDir copies a directory tree.
func CopyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		sp := filepath.Join(src, e.Name())
		dp := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := CopyDir(sp, dp); err != nil {
				return err
			}
			continue
		}
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if err := copyFile(sp, dp); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// WaitForQuit polls FoxmailRunning until timeout.
func WaitForQuit(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !FoxmailRunning() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// EnsureStopped quits Foxmail if running; returns an error with a user-facing hint when it fails.
func EnsureStopped() error {
	if !FoxmailRunning() {
		return nil
	}
	if QuitFoxmail(20 * time.Second) {
		return nil
	}
	hint := "请先退出 Foxmail 再操作"
	if !IsWindows {
		hint = "请先按 Cmd+Q 退出 Foxmail 再操作"
	}
	return fmt.Errorf("Foxmail 还在运行，%s —— 开着的时候会锁住账号数据库", hint)
}

// SafeAccountName validates a backup account directory name.
func SafeAccountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("账号目录名不合法：%q", name)
	}
	return name, nil
}
