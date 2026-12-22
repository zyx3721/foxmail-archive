package archiver

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/logx"
)

func getenv(k string) string { return os.Getenv(k) }

func removeFile(p string) error {
	if strings.TrimSpace(p) == "" {
		return nil
	}
	err := os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func dialLogin(host string, port int, email, password string, logger *logx.Logger) (*imapclient.Client, error) {
	c, err := imapclient.Dial(host, port, 300*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetLogger(logger)
	if err := c.Login(email, password); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func friendlyLoginError(err error) string {
	if err == nil {
		return ""
	}
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "login") || strings.Contains(low, "auth") || strings.Contains(low, "password") ||
		strings.Contains(low, "invalid") || strings.Contains(low, "denied") || strings.Contains(low, "failed") {
		return "登录失败：密码错，或需要客户端专用密码 / 客户端授权码（服务器返回：" + err.Error() + "）"
	}
	return err.Error()
}

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func countFiles(root, ext string) int {
	n := 0
	_ = filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() && strings.HasSuffix(strings.ToLower(info.Name()), ext) {
			n++
		}
		return nil
	})
	return n
}

// extractZipToDir unpacks eml entries preserving relative paths (used to resume retry of a completed zip).
func extractZipToDir(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
			continue
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		clean := filepath.Clean(filepath.FromSlash(rel))
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			continue
		}
		dst := filepath.Join(dir, clean)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dst)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, cerr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

// zipDirectory writes every file under srcDir into outZip; if prefix != "", entries are placed under prefix/.
func zipDirectory(srcDir, outZip, prefix string) error {
	if err := os.MkdirAll(filepath.Dir(outZip), 0o755); err != nil {
		return err
	}
	tmp := outZip + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	walkErr := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if prefix != "" {
			name = strings.TrimSuffix(prefix, "/") + "/" + name
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = name
		header.Method = zip.Deflate
		if info.Size() >= 1024*1024 {
			header.Method = zip.Store
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(w, in)
		_ = in.Close()
		return cerr
	})
	if walkErr == nil {
		walkErr = zw.Close()
	} else {
		_ = zw.Close()
	}
	cerr := f.Close()
	if walkErr != nil {
		_ = os.Remove(tmp)
		return walkErr
	}
	if cerr != nil {
		_ = os.Remove(tmp)
		return cerr
	}
	if err := os.Rename(tmp, outZip); err != nil {
		// Windows cannot rename over existing file in some cases; remove target first.
		_ = os.Remove(outZip)
		if err2 := os.Rename(tmp, outZip); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}
