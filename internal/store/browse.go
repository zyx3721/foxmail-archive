package store

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"foxmail-archive/internal/mailparse"
)

// FolderDirName mirrors the archive layout: "%03d_<safe display>" (e.g. 001_收件箱).
func FolderDirName(index int, display string) string {
	name := mailparse.SafeFilename(display, 50)
	if name == "" {
		name = "folder"
	}
	return fmt.Sprintf("%03d_%s", index, name)
}

// NormalizeFolderFromEntry derives a display folder path from a zip entry name.
// It handles legacy folder directories like "001_收件箱" and "005_其他文件夹_公司相关".
func NormalizeFolderFromEntry(entryName string) string {
	return mailparse.NormalizeArchiveFolder(entryName)
}

var browseSysOrder = []string{"收件箱", "草稿箱", "已发送", "已删除", "垃圾邮件"}

func browseFolderKey(p string) (int, int, string) {
	top := strings.SplitN(p, "/", 2)[0]
	for i, s := range browseSysOrder {
		if top == s {
			return 0, i, p
		}
	}
	if top == "其他文件夹" {
		return 1, 0, p
	}
	return 2, 0, p
}

type ManifestMail struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Date    string `json:"date,omitempty"`
	From    string `json:"from,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type FolderInfo struct {
	Path  string         `json:"path"`
	Name  string         `json:"name"`
	Count int            `json:"count"`
	Mails []ManifestMail `json:"mails,omitempty"`
}

type Manifest struct {
	ZipPath string       `json:"-"`
	Total   int          `json:"total"`
	Folders []FolderInfo `json:"folders"`
}

type manifestCacheEntry struct {
	key      string
	manifest *Manifest
}

var (
	manifestMu    sync.Mutex
	manifestCache = map[string]manifestCacheEntry{}
)

func cacheKey(zipPath string) string {
	st, err := os.Stat(zipPath)
	if err != nil {
		return zipPath
	}
	return fmt.Sprintf("%s|%d|%d", zipPath, st.ModTime().UnixNano(), st.Size())
}

// GetManifest reads the archive zip and returns its folder tree (cached by path+mtime+size).
func GetManifest(zipPath string) (*Manifest, error) {
	key := cacheKey(zipPath)
	manifestMu.Lock()
	if e, ok := manifestCache[zipPath]; ok && e.key == key {
		manifestMu.Unlock()
		return e.manifest, nil
	}
	manifestMu.Unlock()

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	// 邮件清单.csv gives us folder/date/from/subject without opening every eml.
	csvMeta := map[string][4]string{}
	for _, f := range zr.File {
		if strings.EqualFold(path.Base(f.Name), "邮件清单.csv") {
			rc, err := f.Open()
			if err == nil {
				data, _ := io.ReadAll(io.LimitReader(rc, 64*1024*1024))
				_ = rc.Close()
				csvMeta = parseMailListCSV(data)
			}
			break
		}
	}

	groups := map[string][]ManifestMail{}
	var total int
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
			continue
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		folder := NormalizeFolderFromEntry(rel)
		base := path.Base(rel)
		if meta, ok := csvMeta[rel]; ok {
			if strings.TrimSpace(meta[0]) != "" {
				folder = mailparse.FolderDisplay(meta[0])
			}
			groups[folder] = append(groups[folder], ManifestMail{
				Name: base, Size: int64(f.UncompressedSize64), Date: meta[1], From: meta[2], Subject: meta[3],
			})
		} else {
			groups[folder] = append(groups[folder], ManifestMail{Name: base, Size: int64(f.UncompressedSize64)})
		}
		total++
	}
	folders := make([]FolderInfo, 0, len(groups))
	for p, mails := range groups {
		sort.SliceStable(mails, func(i, j int) bool {
			di, dj := mails[i].Date, mails[j].Date
			if di != dj {
				if di == "" {
					return false
				}
				if dj == "" {
					return true
				}
				return di > dj
			}
			return mails[i].Name > mails[j].Name
		})
		name := p
		if i := strings.LastIndex(p, "/"); i >= 0 {
			name = p[i+1:]
		}
		folders = append(folders, FolderInfo{Path: p, Name: name, Count: len(mails), Mails: mails})
	}
	sort.SliceStable(folders, func(i, j int) bool {
		ai, bi, ap := browseFolderKey(folders[i].Path)
		aj, bj, bp := browseFolderKey(folders[j].Path)
		if ai != aj {
			return ai < aj
		}
		if bi != bj {
			return bi < bj
		}
		return ap < bp
	})
	m := &Manifest{ZipPath: zipPath, Total: total, Folders: folders}

	manifestMu.Lock()
	if len(manifestCache) > 16 {
		manifestCache = map[string]manifestCacheEntry{}
	}
	manifestCache[zipPath] = manifestCacheEntry{key: key, manifest: m}
	manifestMu.Unlock()
	return m, nil
}

func parseMailListCSV(data []byte) map[string][4]string {
	out := map[string][4]string{}
	text := strings.TrimPrefix(string(data), "\ufeff")
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return out
	}
	idx := map[string]int{}
	for i, h := range rows[0] {
		idx[strings.TrimSpace(h)] = i
	}
	col := func(row []string, name string, fallback int) string {
		if i, ok := idx[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		if fallback >= 0 && fallback < len(row) {
			return strings.TrimSpace(row[fallback])
		}
		return ""
	}
	for _, row := range rows[1:] {
		rel := strings.TrimPrefix(strings.ReplaceAll(col(row, "文件名", 4), "\\", "/"), "/")
		if rel == "" {
			continue
		}
		out[rel] = [4]string{col(row, "文件夹", 0), col(row, "发送时间", 1), col(row, "发件人", 2), col(row, "主题", 3)}
	}
	return out
}

// ReadZipEntry returns the raw bytes of a mail inside the archive.
func ReadZipEntry(zipPath, folder, name string) ([]byte, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return readEntryFromZip(zr, folder, name)
}

func readEntryFromZip(zr *zip.ReadCloser, folder, name string) ([]byte, error) {
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if path.Base(rel) != name && rel != name {
			continue
		}
		if folder != "" && NormalizeFolderFromEntry(rel) != mailparse.FolderDisplay(folder) && NormalizeFolderFromEntry(rel) != folder {
			// Also accept csv-based folder names by checking exact directory suffix.
			if !strings.Contains(rel, "/") {
				continue
			}
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		return data, err
	}
	return nil, os.ErrNotExist
}

// ReadZipEntryAny reads by relative entry name inside the zip (used by browse mail view).
func ReadZipEntryAny(zipPath, rel string) ([]byte, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
	for _, f := range zr.File {
		if strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/") == rel {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(rc)
			_ = rc.Close()
			return data, err
		}
	}
	return nil, os.ErrNotExist
}

// EntryRelPath locates the zip relative path for a folder display name + file base name.
// name may also be the full in-zip relative path stored by the search index.
func EntryRelPath(zipPath, folder, name string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	_, rel, err := MatchZipEntryFile(zr.File, folder, name)
	return rel, err
}

// MatchZipEntry resolves a folder display name + file base name (or a full in-zip
// relative path) against an already-opened zip entry list.
func MatchZipEntry(files []*zip.File, folder, name string) (string, error) {
	_, rel, err := MatchZipEntryFile(files, folder, name)
	return rel, err
}

// MatchZipEntryFile resolves like MatchZipEntry and also returns the matching zip entry.
func MatchZipEntryFile(files []*zip.File, folder, name string) (*zip.File, string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if name == "" {
		return nil, "", os.ErrNotExist
	}
	relName := strings.TrimPrefix(name, "/")
	if strings.Contains(relName, "/") {
		for _, f := range files {
			if f.FileInfo().IsDir() {
				continue
			}
			rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
			if rel == relName {
				return f, rel, nil
			}
		}
	}
	baseName := path.Base(relName)
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if path.Base(rel) == baseName && NormalizeFolderFromEntry(rel) == mailparse.FolderDisplay(folder) {
			return f, rel, nil
		}
	}
	// Fallback: match by base name only when unique.
	var hit *zip.File
	var hitRel string
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		rel := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if path.Base(rel) == baseName {
			if hit != nil {
				return nil, "", fmt.Errorf("找到多个同名邮件：%s", baseName)
			}
			hit, hitRel = f, rel
		}
	}
	if hit != nil {
		return hit, hitRel, nil
	}
	return nil, "", os.ErrNotExist
}

// MailListRow is returned by browse mail listing (metadata only).
type BrowseMail struct {
	Folder  string `json:"folder"`
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	Size    int64  `json:"size"`
	Date    string `json:"date,omitempty"`
	From    string `json:"from,omitempty"`
	Subject string `json:"subject,omitempty"`
}

// ListFolderMails returns a paginated list for a folder. Selecting a parent folder
// includes all mails in its subfolders, mirroring the folder tree behavior.
func ListFolderMails(m *Manifest, folder string, page, size int) (int, []BrowseMail) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 50
	}
	if size > 200 {
		size = 200
	}
	folder = mailparse.FolderDisplay(folder)
	var all []BrowseMail
	for _, f := range m.Folders {
		if folder != "" && f.Path != folder && !strings.HasPrefix(f.Path, folder+"/") {
			continue
		}
		for _, mm := range f.Mails {
			all = append(all, BrowseMail{Folder: f.Path, Name: mm.Name, Size: mm.Size, Date: mm.Date, From: mm.From, Subject: mm.Subject})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Date != all[j].Date {
			if all[i].Date == "" {
				return false
			}
			if all[j].Date == "" {
				return true
			}
			return all[i].Date > all[j].Date
		}
		return all[i].Name > all[j].Name
	})
	total := len(all)
	start := (page - 1) * size
	if start >= total {
		return total, []BrowseMail{}
	}
	end := start + size
	if end > total {
		end = total
	}
	return total, all[start:end]
}

// NowStr for cache invalidation debug.
func cacheStamp() string { return time.Now().Format(time.RFC3339) }
