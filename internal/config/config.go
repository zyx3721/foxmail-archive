// Package config resolves paths and reads/writes the legacy-compatible JSON config files.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/buildinfo"
)

type Config struct {
	AppDir            string
	DataDir           string
	DBPath            string
	SearchDBPath      string
	SettingsPath      string
	VaultPath         string
	TmpDir            string
	LogDir            string
	DefaultArchiveDir string
	DefaultBackupDir  string
	Port              int
	Host              string
	NoBrowser         bool
	Version           string
	Commit            string
	BuildDate         string
}

// ExpandPath expands "~" and environment variables.
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if len(p) == 1 {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	return os.ExpandEnv(p)
}

// Resolve determines the data directory. By project decision data lives in <program dir>/data.
// FOXMAIL_ARCHIVE_HOME overrides the program directory (used for development and tests).
// explicitDataDir is only a debugging escape hatch.
func Resolve(port int, host string, noBrowser bool, explicitDataDir, version string) (*Config, error) {
	appDir := strings.TrimSpace(os.Getenv("FOXMAIL_ARCHIVE_HOME"))
	if appDir != "" {
		appDir = ExpandPath(appDir)
		abs, err := filepath.Abs(appDir)
		if err != nil {
			return nil, err
		}
		appDir = abs
	} else {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("无法获取程序路径：%w", err)
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		appDir = filepath.Dir(exe)
	}
	c := &Config{
		AppDir:            appDir,
		DefaultArchiveDir: filepath.Join(appDir, "archive"),
		DefaultBackupDir:  filepath.Join(appDir, "backup"),
		TmpDir:            filepath.Join(appDir, "tmp"),
		Port:              port,
		Host:              host,
		NoBrowser:         noBrowser,
		Version:           version,
		Commit:            buildinfo.Commit,
		BuildDate:         buildinfo.BuildDate,
	}
	if strings.TrimSpace(explicitDataDir) != "" {
		p := ExpandPath(explicitDataDir)
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		c.DataDir = abs
	} else {
		c.DataDir = filepath.Join(appDir, "data")
	}
	c.DBPath = filepath.Join(c.DataDir, "tasks.db")
	c.SearchDBPath = filepath.Join(c.DataDir, "mail_search.db")
	c.SettingsPath = filepath.Join(c.DataDir, "settings.json")
	c.VaultPath = filepath.Join(c.DataDir, "vault.json")
	c.LogDir = filepath.Join(c.DataDir, "logs")
	if c.Host == "" {
		c.Host = "127.0.0.1"
	}
	if c.Port <= 0 {
		c.Port = 8765
	}
	return c, nil
}

// EnsureDirs creates runtime directories and asserts that the program directory is writable.
func (c *Config) EnsureDirs() error {
	dirs := []string{c.DataDir, c.TmpDir, c.LogDir, c.DefaultArchiveDir}
	if c.DefaultBackupDir != "" {
		dirs = append(dirs, c.DefaultBackupDir)
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("数据目录不可写：%s（请将程序移动到可写目录后再运行，不要放在 Program Files 下）：%w", d, err)
		}
	}
	probe := filepath.Join(c.DataDir, ".write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return fmt.Errorf("数据目录不可写：%s（请将程序移动到可写目录后再运行，不要放在 Program Files 下）：%w", c.DataDir, err)
	}
	_ = os.Remove(probe)
	return nil
}

type Settings struct {
	ArchiveDir   string   `json:"archive_dir"`
	ArchiveRoots []string `json:"archive_roots"`
}

func (c *Config) normalizeRoots(s *Settings) {
	current := ExpandPath(s.ArchiveDir)
	if current == "" || !filepath.IsAbs(current) {
		current = c.DefaultArchiveDir
	}
	s.ArchiveDir = filepath.Clean(current)
	seen := map[string]bool{}
	var roots []string
	for _, r := range s.ArchiveRoots {
		r = ExpandPath(r)
		if r == "" {
			continue
		}
		r = filepath.Clean(r)
		if !seen[r] {
			seen[r] = true
			roots = append(roots, r)
		}
	}
	if !seen[s.ArchiveDir] {
		roots = append([]string{s.ArchiveDir}, roots...)
	}
	s.ArchiveRoots = roots
}

// LoadSettings reads data/settings.json. A corrupt file falls back to defaults like the legacy tool.
func (c *Config) LoadSettings() Settings {
	s := Settings{ArchiveDir: c.DefaultArchiveDir}
	raw, err := os.ReadFile(c.SettingsPath)
	if err == nil && len(raw) > 0 {
		var parsed Settings
		if json.Unmarshal(raw, &parsed) == nil {
			if strings.TrimSpace(parsed.ArchiveDir) != "" {
				s.ArchiveDir = parsed.ArchiveDir
			}
			s.ArchiveRoots = parsed.ArchiveRoots
		}
	}
	c.normalizeRoots(&s)
	return s
}

func (c *Config) SaveSettings(s Settings) error {
	c.normalizeRoots(&s)
	if err := os.MkdirAll(c.DataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.SettingsPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.SettingsPath)
}

func (c *Config) SetArchiveDir(value string) (Settings, error) {
	s := c.LoadSettings()
	value = ExpandPath(value)
	if value == "" {
		value = c.DefaultArchiveDir
	}
	if !filepath.IsAbs(value) {
		return s, errors.New("归档目录必须填写绝对路径，例如 D:\\MailArchive")
	}
	value = filepath.Clean(value)
	if err := os.MkdirAll(value, 0o755); err != nil {
		return s, fmt.Errorf("无法创建或访问归档目录：%w", err)
	}
	s.ArchiveDir = value
	found := false
	for _, r := range s.ArchiveRoots {
		if r == value {
			found = true
			break
		}
	}
	if !found {
		s.ArchiveRoots = append([]string{value}, s.ArchiveRoots...)
	}
	return s, c.SaveSettings(s)
}

func (c *Config) RegisterArchiveRoot(value string) ([]string, error) {
	s := c.LoadSettings()
	value = ExpandPath(value)
	if value == "" || !filepath.IsAbs(value) {
		return s.ArchiveRoots, errors.New("归档目录必须填写绝对路径")
	}
	value = filepath.Clean(value)
	st, err := os.Stat(value)
	if err != nil || !st.IsDir() {
		return s.ArchiveRoots, errors.New("归档目录不存在或不是文件夹")
	}
	found := false
	for _, r := range s.ArchiveRoots {
		if r == value {
			found = true
			break
		}
	}
	if !found {
		s.ArchiveRoots = append(s.ArchiveRoots, value)
	}
	if err := c.SaveSettings(s); err != nil {
		return s.ArchiveRoots, err
	}
	return s.ArchiveRoots, nil
}

// CleanupArchiveRoots drops non-existing roots from settings. It never deletes files on disk.
func (c *Config) CleanupArchiveRoots() (removed, kept []string, err error) {
	s := c.LoadSettings()
	valid := make([]string, 0, len(s.ArchiveRoots))
	for _, r := range s.ArchiveRoots {
		if st, statErr := os.Stat(r); statErr == nil && st.IsDir() {
			valid = append(valid, r)
		} else {
			removed = append(removed, r)
		}
	}
	hasDefault := false
	for _, r := range valid {
		if r == c.DefaultArchiveDir {
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		valid = append([]string{c.DefaultArchiveDir}, valid...)
	}
	s.ArchiveRoots = valid
	if err = c.SaveSettings(s); err != nil {
		return removed, valid, err
	}
	return removed, valid, nil
}

// BackupLegacyData copies existing data files before migration.
func (c *Config) BackupLegacyData() (string, error) {
	flag := filepath.Join(c.DataDir, ".legacy-migrated")
	if _, err := os.Stat(flag); err == nil {
		return "", nil
	}
	files := []string{c.DBPath, c.SearchDBPath, c.SettingsPath, c.VaultPath}
	hasAny := false
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			hasAny = true
			break
		}
	}
	if !hasAny {
		_ = os.WriteFile(flag, []byte("ok\n"), 0o644)
		return "", nil
	}
	dir := filepath.Join(c.DataDir, "backup-v1-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for _, f := range files {
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			continue
		}
		if err := copyFile(f, filepath.Join(dir, filepath.Base(f))); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func (c *Config) MarkLegacyMigrated() {
	_ = os.WriteFile(filepath.Join(c.DataDir, ".legacy-migrated"), []byte("ok\n"), 0o644)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// VaultConfig is data/vault.json. Unknown keys are preserved on save.
type VaultConfig struct {
	BackupDir   string
	FoxmailRoot string
	Events      []map[string]any
	extra       map[string]json.RawMessage
}

func (c *Config) LoadVault() *VaultConfig {
	v := &VaultConfig{Events: []map[string]any{}, extra: map[string]json.RawMessage{}}
	raw, err := os.ReadFile(c.VaultPath)
	if err == nil && len(raw) > 0 {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) == nil {
			for k, val := range m {
				switch k {
				case "backup_dir":
					_ = json.Unmarshal(val, &v.BackupDir)
				case "foxmail_root":
					_ = json.Unmarshal(val, &v.FoxmailRoot)
				case "events":
					_ = json.Unmarshal(val, &v.Events)
				default:
					v.extra[k] = val
				}
			}
		}
	}
	if env := strings.TrimSpace(os.Getenv("VAULT_BACKUP_DIR")); env != "" {
		v.BackupDir = ExpandPath(env)
	} else if strings.TrimSpace(v.BackupDir) == "" {
		v.BackupDir = c.DefaultBackupDir
	} else {
		v.BackupDir = strings.TrimSpace(v.BackupDir)
	}
	if v.Events == nil {
		v.Events = []map[string]any{}
	}
	return v
}

func (c *Config) SaveVault(v *VaultConfig) error {
	if err := os.MkdirAll(c.DataDir, 0o755); err != nil {
		return err
	}
	m := map[string]any{}
	for k, val := range v.extra {
		m[k] = val
	}
	m["backup_dir"] = v.BackupDir
	m["foxmail_root"] = v.FoxmailRoot
	m["events"] = v.Events
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.VaultPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.VaultPath)
}

// AddEvent prepends an operation record (newest first) and caps the list at 300 like the old tool.
func (v *VaultConfig) AddEvent(action string, fields map[string]any) {
	ev := map[string]any{"time": time.Now().Format("2006-01-02 15:04:05"), "action": action}
	for k, val := range fields {
		ev[k] = val
	}
	v.Events = append([]map[string]any{ev}, v.Events...)
	if len(v.Events) > 300 {
		v.Events = v.Events[:300]
	}
}
