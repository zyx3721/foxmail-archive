package foxmailenv

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

//go:embed wintemplate/account.cfg wintemplate/account.htb wintemplate/account.rec0.gz
var winTemplateFS embed.FS

const (
	// WindowsIngestPassword is the local password encoded in the embedded Windows account template.
	WindowsIngestPassword = "foxmail"
	winTemplateEmail      = "template1@local.test"
	winTemplateLocal      = "template1"
	winTemplateDomain     = "local.test"
	winTemplateRec0Size   = 2097280
	winIngestPort         = 143
	// WindowsGeneratedMarker identifies account directories created by this tool.
	WindowsGeneratedMarker = ".foxmail-archive-generated"
)

// ErrFoxmailAccountExists means the target Foxmail account directory or FMStorage.list entry already exists.
var ErrFoxmailAccountExists = errors.New("Foxmail 中已存在该账号")

// CreatedImapAccount describes a Windows Foxmail account shell generated from the embedded template.
type CreatedImapAccount struct {
	AccountName string
	LoginEmail  string
	Dir         string
}

// WindowsImapLoginEmail returns a deterministic 20-character local.test fallback alias.
// It is used only when the original mailbox address is too long for the fixed template RECF blocks;
// Storage directories and FMStorage.list still use the original mailbox address.
func WindowsImapLoginEmail(accountName string) string {
	base := strings.ToLower(strings.TrimSpace(accountName))
	localPart := base
	if i := strings.IndexByte(base, '@'); i > 0 {
		localPart = base[:i]
	}
	var prefix strings.Builder
	for i := 0; i < len(localPart) && prefix.Len() < 4; i++ {
		c := localPart[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			prefix.WriteByte(c)
		}
	}
	for prefix.Len() < 4 {
		prefix.WriteByte('x')
	}
	sum := sha256.Sum256([]byte(base))
	h := hex.EncodeToString(sum[:])
	return prefix.String() + h[:5] + "@" + winTemplateDomain
}

func utf16LEASCII(s string) []byte {
	out := make([]byte, len(s)*2)
	for i := 0; i < len(s); i++ {
		out[i*2] = s[i]
	}
	return out
}

func replaceFixedLen(data, old, next []byte, want int) ([]byte, error) {
	if len(old) != len(next) {
		return nil, fmt.Errorf("内置模板替换长度不一致：%d != %d", len(old), len(next))
	}
	if got := bytes.Count(data, old); got != want {
		return nil, fmt.Errorf("内置模板格式异常：期望匹配 %d 处，实际 %d 处", want, got)
	}
	return bytes.ReplaceAll(data, old, next), nil
}

func loadWinTemplate() (cfg, htb, rec []byte, err error) {
	cfg, err = winTemplateFS.ReadFile("wintemplate/account.cfg")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("读取内置模板 account.cfg 失败：%w", err)
	}
	htb, err = winTemplateFS.ReadFile("wintemplate/account.htb")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("读取内置模板 account.htb 失败：%w", err)
	}
	gz, err := winTemplateFS.ReadFile("wintemplate/account.rec0.gz")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("读取内置模板 account.rec0 失败：%w", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("解压内置模板失败：%w", err)
	}
	defer zr.Close()
	rec, err = io.ReadAll(zr)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("读取内置模板内容失败：%w", err)
	}
	if len(rec) != winTemplateRec0Size {
		return nil, nil, nil, fmt.Errorf("内置模板大小异常：%d", len(rec))
	}
	return cfg, htb, rec, nil
}

func patchWinTemplatePort(rec []byte, port int) error {
	if port <= 0 {
		port = winIngestPort
	}
	if port > 65535 {
		return fmt.Errorf("端口不合法：%d", port)
	}
	if port == winIngestPort {
		return nil
	}
	prefix := make([]byte, 0, 24)
	prefix = append(prefix, 12, 0, 0, 0)
	prefix = append(prefix, []byte("IncomingPort")...)
	prefix = append(prefix, 3, 0, 0, 0)
	count := 0
	off := 0
	for {
		i := bytes.Index(rec[off:], prefix)
		if i < 0 {
			break
		}
		idx := off + i + len(prefix)
		if idx+4 > len(rec) {
			return errors.New("内置模板格式异常：IncomingPort 缺少端口值")
		}
		binary.LittleEndian.PutUint32(rec[idx:idx+4], uint32(port))
		count++
		off = idx + 4
	}
	if count == 0 {
		return errors.New("内置模板格式异常：未找到 IncomingPort 字段")
	}
	return nil
}

func patchWinAccountCfgDisplay(cfg []byte, display string) ([]byte, error) {
	display = strings.TrimSpace(display)
	if display == "" {
		return nil, errors.New("账号显示名不能为空")
	}
	if len(cfg) < 512 || string(cfg[:4]) != "FXIS" {
		return nil, errors.New("内置模板 Account.cfg 格式异常")
	}
	const (
		slotStart = 256
		strOffset = 19
		maxChars  = (256 - strOffset) / 2
	)
	units := utf16.Encode([]rune(display))
	if len(units) == 0 || len(units) > maxChars {
		return nil, fmt.Errorf("账号显示名过长：%s", display)
	}
	curLen := int(binary.LittleEndian.Uint16(cfg[slotStart+17 : slotStart+19]))
	if curLen <= 0 || curLen > maxChars {
		return nil, errors.New("内置模板 Account.cfg 显示名字段异常")
	}
	out := append([]byte(nil), cfg...)
	binary.LittleEndian.PutUint16(out[slotStart+17:slotStart+19], uint16(len(units)))
	for i := slotStart + strOffset; i < slotStart+256; i++ {
		out[i] = 0
	}
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[slotStart+strOffset+i*2:], u)
	}
	return out, nil
}

func buildWinTemplateFiles(accountName string, port int) (loginEmail string, cfg, htb, rec []byte, err error) {
	accountName, err = SafeAccountName(accountName)
	if err != nil {
		return "", nil, nil, nil, err
	}
	cfg, htb, rec, err = loadWinTemplate()
	if err != nil {
		return "", nil, nil, nil, err
	}
	cfg, err = patchWinAccountCfgDisplay(cfg, accountName)
	if err != nil {
		return "", nil, nil, nil, err
	}
	rewritten, rewriteErr := rewriteWindowsRec0Email(rec, accountName)
	if rewriteErr == nil {
		rec = rewritten
		loginEmail = accountName
	} else if errors.Is(rewriteErr, ErrWindowsEmailTooLong) {
		// Very long addresses cannot fit the fixed 2 KB RECF config blocks; keep the
		// deterministic internal alias while Storage directory and FMStorage.list still
		// use the original email address.
		loginEmail = WindowsImapLoginEmail(accountName)
		aliasLocal := strings.TrimSuffix(loginEmail, "@"+winTemplateDomain)
		if len(loginEmail) != len(winTemplateEmail) || len(aliasLocal) != len(winTemplateLocal) {
			return "", nil, nil, nil, errors.New("账号别名长度异常")
		}
		rec, err = replaceFixedLen(rec, []byte(winTemplateEmail), []byte(loginEmail), 6)
		if err != nil {
			return "", nil, nil, nil, err
		}
		rec, err = replaceFixedLen(rec, utf16LEASCII(winTemplateEmail), utf16LEASCII(loginEmail), 2)
		if err != nil {
			return "", nil, nil, nil, err
		}
		rec, err = replaceFixedLen(rec, utf16LEASCII(winTemplateLocal), utf16LEASCII(aliasLocal), 4)
		if err != nil {
			return "", nil, nil, nil, err
		}
	} else {
		return "", nil, nil, nil, rewriteErr
	}
	if err := patchWinTemplatePort(rec, port); err != nil {
		return "", nil, nil, nil, err
	}
	return loginEmail, cfg, htb, rec, nil
}

func newWinGID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成账号 GID 失败：%w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := strings.ToUpper(hex.EncodeToString(b))
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32], nil
}

// CreateWindowsImapAccount creates a minimal Foxmail Windows IMAP account shell from the embedded template.
// The account points at 127.0.0.1:<port>, uses non-SSL and the default local password encoded in the template.
func CreateWindowsImapAccount(root, accountName string, port int) (CreatedImapAccount, error) {
	if !IsWindows {
		return CreatedImapAccount{}, errors.New("仅 Windows 支持创建 Foxmail 本地 IMAP 账号")
	}
	accountName, err := SafeAccountName(accountName)
	if err != nil {
		return CreatedImapAccount{}, err
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return CreatedImapAccount{}, errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	storageDir := filepath.Join(root, AccountsDirName())
	targetDir := filepath.Join(storageDir, accountName)
	res := CreatedImapAccount{AccountName: accountName, Dir: targetDir}
	if _, err := os.Stat(targetDir); err == nil {
		return res, ErrFoxmailAccountExists
	}
	if ListRegistered(root)[strings.ToLower(accountName)] {
		return res, ErrFoxmailAccountExists
	}
	loginEmail, cfg, htb, rec, err := buildWinTemplateFiles(accountName, port)
	if err != nil {
		return res, err
	}
	res.LoginEmail = loginEmail
	gid, err := newWinGID()
	if err != nil {
		return res, err
	}
	accountsPath := filepath.Join(targetDir, "Accounts")
	if err := os.MkdirAll(accountsPath, 0o755); err != nil {
		return res, fmt.Errorf("创建 Foxmail 账号目录失败：%w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(targetDir)
		}
	}()
	files := []struct {
		name string
		data []byte
	}{
		{"Account.cfg", cfg},
		{"Account.htb", htb},
		{"Account.rec0", rec},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(accountsPath, f.name), f.data, 0o644); err != nil {
			return res, fmt.Errorf("写入 %s 失败：%w", f.name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(targetDir, "FMStorage.gid"), []byte(gid), 0o644); err != nil {
		return res, fmt.Errorf("写入 FMStorage.gid 失败：%w", err)
	}
	if err := writeWindowsGeneratedMarker(targetDir, accountName); err != nil {
		return res, err
	}
	ok, note := RegisterAccount(root, accountName)
	if !ok {
		if strings.Contains(note, "已经有了") {
			return res, ErrFoxmailAccountExists
		}
		return res, fmt.Errorf("登记 FMStorage.list 失败：%s", note)
	}
	cleanup = false
	return res, nil
}

// IsGeneratedWindowsAccount reports whether dir is a Foxmail account directory created by this tool.
func IsGeneratedWindowsAccount(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, WindowsGeneratedMarker))
	return err == nil && !st.IsDir()
}

func writeWindowsGeneratedMarker(dir, accountName string) error {
	data := []byte(strings.TrimSpace(accountName) + "\n")
	if err := os.WriteFile(filepath.Join(dir, WindowsGeneratedMarker), data, 0o644); err != nil {
		return fmt.Errorf("写入账号生成标记失败：%w", err)
	}
	return nil
}

func windowsAccountDir(root, name string) string {
	return filepath.Join(root, AccountsDirName(), name)
}

func legacyWindowsAccountDir(root, name string) string {
	return filepath.Join(root, AccountsDirName(), WindowsImapLoginEmail(name))
}

// syncWindowsGeneratedAccountDir updates display name, internal email fields (when they fit)
// and the generated marker inside an existing generated account directory.
func syncWindowsGeneratedAccountDir(dir, accountName string) (string, error) {
	cfgPath := filepath.Join(dir, "Accounts", "Account.cfg")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", fmt.Errorf("读取 Foxmail 账号显示名失败：%w", err)
	}
	patchedCfg, err := patchWinAccountCfgDisplay(cfg, accountName)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(cfg, patchedCfg) {
		if err := os.WriteFile(cfgPath, patchedCfg, 0o644); err != nil {
			return "", fmt.Errorf("更新 Foxmail 账号显示名失败：%w", err)
		}
	}
	recPath := filepath.Join(dir, "Accounts", "Account.rec0")
	rec, err := os.ReadFile(recPath)
	if err != nil {
		return "", fmt.Errorf("读取 Foxmail 账号配置失败：%w", err)
	}
	loginEmail := accountEmailFromRec0(rec)
	rewritten, rewriteErr := rewriteWindowsRec0Email(rec, accountName)
	if rewriteErr == nil {
		if !bytes.Equal(rec, rewritten) {
			if err := os.WriteFile(recPath, rewritten, 0o644); err != nil {
				return "", fmt.Errorf("更新 Foxmail 账号邮箱字段失败：%w", err)
			}
		}
		loginEmail = accountName
	} else if errors.Is(rewriteErr, ErrWindowsEmailTooLong) {
		if loginEmail == "" {
			loginEmail = WindowsImapLoginEmail(accountName)
		}
	} else {
		return "", fmt.Errorf("更新 Foxmail 账号邮箱字段失败：%w", rewriteErr)
	}
	if err := writeWindowsGeneratedMarker(dir, accountName); err != nil {
		return "", err
	}
	return loginEmail, nil
}

// RenameWindowsAccountProfile updates identity fields inside a Windows Foxmail account directory
// (Accounts/Account.cfg display name and Accounts/Account.rec0 email fields). Missing account files are skipped.
func RenameWindowsAccountProfile(dir, accountName string) error {
	accountName, err := SafeAccountName(accountName)
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(dir, "Accounts", "Account.cfg")
	if _, err := os.Stat(cfgPath); err == nil {
		cfg, err := os.ReadFile(cfgPath)
		if err != nil {
			return fmt.Errorf("读取 Foxmail 账号显示名失败：%w", err)
		}
		patched, err := patchWinAccountCfgDisplay(cfg, accountName)
		if err != nil {
			return fmt.Errorf("更新 Foxmail 账号显示名失败：%w", err)
		}
		if !bytes.Equal(cfg, patched) {
			if err := os.WriteFile(cfgPath, patched, 0o644); err != nil {
				return fmt.Errorf("更新 Foxmail 账号显示名失败：%w", err)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("检查 Foxmail 账号显示名失败：%w", err)
	}
	recPath := filepath.Join(dir, "Accounts", "Account.rec0")
	if _, err := os.Stat(recPath); err == nil {
		rec, err := os.ReadFile(recPath)
		if err != nil {
			return fmt.Errorf("读取 Foxmail 账号配置失败：%w", err)
		}
		rewritten, err := rewriteWindowsRec0Email(rec, accountName)
		if err != nil {
			return fmt.Errorf("更新 Foxmail 账号邮箱字段失败：%w", err)
		}
		if !bytes.Equal(rec, rewritten) {
			if err := os.WriteFile(recPath, rewritten, 0o644); err != nil {
				return fmt.Errorf("更新 Foxmail 账号邮箱字段失败：%w", err)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("检查 Foxmail 账号配置失败：%w", err)
	}
	return nil
}

// UpdateWindowsAccountDisplay updates the Foxmail account tree display name for an existing generated account.
func UpdateWindowsAccountDisplay(root, accountName string) error {
	if !IsWindows {
		return errors.New("仅 Windows 支持更新 Foxmail 账号显示名")
	}
	accountName, err := SafeAccountName(accountName)
	if err != nil {
		return err
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	cfgPath := filepath.Join(windowsAccountDir(root, accountName), "Accounts", "Account.cfg")
	if _, err := os.Stat(cfgPath); err != nil {
		legacyCfg := filepath.Join(legacyWindowsAccountDir(root, accountName), "Accounts", "Account.cfg")
		if _, legacyErr := os.Stat(legacyCfg); legacyErr == nil {
			cfgPath = legacyCfg
		} else {
			return fmt.Errorf("读取 Foxmail 账号显示名失败：%w", err)
		}
	}
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("读取 Foxmail 账号显示名失败：%w", err)
	}
	patched, err := patchWinAccountCfgDisplay(cfg, accountName)
	if err != nil {
		return err
	}
	if bytes.Equal(cfg, patched) {
		return nil
	}
	if err := os.WriteFile(cfgPath, patched, 0o644); err != nil {
		return fmt.Errorf("更新 Foxmail 账号显示名失败：%w", err)
	}
	return nil
}

// SyncWindowsAccount synchronizes an existing generated account at Storage/<original email>.
func SyncWindowsAccount(root, accountName string) (string, error) {
	if !IsWindows {
		return "", errors.New("仅 Windows 支持更新 Foxmail 本地 IMAP 账号")
	}
	accountName, err := SafeAccountName(accountName)
	if err != nil {
		return "", err
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	dir := windowsAccountDir(root, accountName)
	if !IsGeneratedWindowsAccount(dir) {
		return "", ErrFoxmailAccountExists
	}
	return syncWindowsGeneratedAccountDir(dir, accountName)
}

// MigrateWindowsAliasAccount moves a legacy Storage/<alias> account to Storage/<original email>,
// rewrites its internal fields when possible and replaces its FMStorage.list entry.
func MigrateWindowsAliasAccount(root, accountName string) (string, error) {
	if !IsWindows {
		return "", errors.New("仅 Windows 支持迁移 Foxmail 本地 IMAP 账号")
	}
	accountName, err := SafeAccountName(accountName)
	if err != nil {
		return "", err
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	target := windowsAccountDir(root, accountName)
	legacy := legacyWindowsAccountDir(root, accountName)
	if _, err := os.Stat(target); err == nil {
		return "", ErrFoxmailAccountExists
	}
	if st, err := os.Stat(legacy); err != nil || !st.IsDir() {
		return "", errors.New("未找到旧别名账号目录")
	}
	registered := ListRegistered(root)
	if registered[strings.ToLower(accountName)] {
		return "", ErrFoxmailAccountExists
	}
	loginEmail, err := syncWindowsGeneratedAccountDir(legacy, accountName)
	if err != nil {
		return "", err
	}
	if err := os.Rename(legacy, target); err != nil {
		return "", fmt.Errorf("迁移 Foxmail 账号目录失败：%w", err)
	}
	alias := WindowsImapLoginEmail(accountName)
	if registered[strings.ToLower(alias)] {
		if ok, note := ReplaceRegisteredAccount(root, alias, accountName); !ok {
			_ = os.Rename(target, legacy)
			return "", fmt.Errorf("更新 FMStorage.list 登记失败：%s", note)
		}
	} else {
		if ok, note := RegisterAccount(root, accountName); !ok {
			_ = os.Rename(target, legacy)
			if strings.Contains(note, "已经有了") {
				return "", ErrFoxmailAccountExists
			}
			return "", fmt.Errorf("登记 FMStorage.list 失败：%s", note)
		}
	}
	return loginEmail, nil
}
