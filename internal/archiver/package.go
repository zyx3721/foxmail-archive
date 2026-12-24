package archiver

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/foxmailprofile"
	"foxmail-archive/internal/imaputf7"
	"foxmail-archive/internal/mailparse"
	"foxmail-archive/internal/store"
)

type csvRow struct {
	Folder  string
	Date    string
	From    string
	Subject string
	File    string
}

const guideText = `邮件归档包 —— 导入说明
========================================

一、包里有什么
  每个文件夹一个子目录，里面是 .eml 文件（一封邮件一个文件）。
  邮件清单.csv：记录每封邮件的文件夹、发送时间、发件人、主题、文件名。
  归档结构.json：记录原邮箱的文件夹名与层级。
  本说明文件。

二、导入 Foxmail
  1. 推荐：在归档工具里勾选已完成的员工，点「导入 Foxmail」（macOS 本机直接生成账号）。
  2. 手动方式：在 Foxmail 对应账号下按包里目录层级新建同名文件夹，
     全选该文件夹里的 .eml 拖进去即可（「其他文件夹/公司相关」要分两级建）。
  3. Windows 版 Foxmail 建议下载「Foxmail 档案」并保存到备份库，或用「灌入 Foxmail」让 Foxmail 自己收。

三、导入 Outlook
  Outlook 的「导入/导出」向导只认 .pst / .csv，不支持 .eml 目录批量导入，
  可在 Outlook 里按目录层级新建同名文件夹后，把 .eml（可多选）拖进去。
  建议每批 200~500 封。

四、常见问题
  · 双击 .eml 变成记事本打开：重新指定用邮件客户端打开。
  · 中文文件名显示乱码：邮件客户端按 UTF-8 解析，不影响打开。
  · 邮件打不开或提示损坏：先确认文件完整（用记事本打开应能看到邮件头）。
`

func writeGuideFile(workDir string) {
	_ = os.WriteFile(filepath.Join(workDir, "如何导入到 Foxmail 和 Outlook.txt"), []byte(guideText), 0o644)
}

func writeIndexCSV(workDir string, rows []csvRow) error {
	var sb strings.Builder
	sb.WriteString("\ufeff")
	w := csv.NewWriter(&sb)
	_ = w.Write([]string{"文件夹", "发送时间", "发件人", "主题", "文件名"})
	for _, r := range rows {
		_ = w.Write([]string{r.Folder, r.Date, r.From, r.Subject, r.File})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(workDir, "邮件清单.csv"), []byte(sb.String()), 0o644)
}

type structureFolder struct {
	Raw     string `json:"raw"`
	Display string `json:"display"`
	Mails   int    `json:"mails"`
}

func writeStructureJSON(workDir, mailbox string, totals []store.FolderTotal) error {
	payload := struct {
		Mailbox string            `json:"mailbox"`
		Folders []structureFolder `json:"folders"`
	}{Mailbox: mailbox, Folders: []structureFolder{}}
	for _, t := range totals {
		raw := t.Raw
		disp := t.Display
		if disp == "" {
			disp = imaputf7.Decode(raw)
		}
		payload.Folders = append(payload.Folders, structureFolder{Raw: raw, Display: disp, Mails: t.MailTotal})
	}
	data, err := json.MarshalIndent(payload, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(workDir, "归档结构.json"), data, 0o644)
}

// PackWorkDir writes 归档结构.json/邮件清单.csv/guide, zips the work dir and returns the zip path and size.
func PackWorkDir(cfgDir string, task *store.Task, workDir string, totals []store.FolderTotal, rows []csvRow, suffix string) (string, int64, error) {
	archiveRoot := task.ArchiveDir
	if strings.TrimSpace(archiveRoot) == "" {
		archiveRoot = cfgDir
	}
	if strings.TrimSpace(archiveRoot) == "" {
		return "", 0, errors.New("未设置归档目录")
	}
	safeMailbox := mailparse.SafeFilename(task.Mailbox, 80)
	if safeMailbox == "" {
		safeMailbox = "unknown"
	}
	targetDir := filepath.Join(archiveRoot, safeMailbox)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", 0, err
	}
	writeGuideFile(workDir)
	if err := writeIndexCSV(workDir, rows); err != nil {
		return "", 0, fmt.Errorf("写邮件清单失败：%w", err)
	}
	if err := writeStructureJSON(workDir, task.Mailbox, totals); err != nil {
		return "", 0, fmt.Errorf("写归档结构失败：%w", err)
	}

	var files []string
	_ = filepath.Walk(workDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	if len(files) == 0 {
		return "", 0, errors.New("没有可打包的邮件文件")
	}
	stamp := time.Now().Format("20060102_150405")
	zipPath := filepath.Join(targetDir, safeMailbox+"_"+stamp+suffix+".zip")
	if _, err := os.Stat(zipPath); err == nil {
		zipPath = filepath.Join(targetDir, safeMailbox+"_"+stamp+"_"+randomID()[:6]+suffix+".zip")
	}
	tmp := zipPath + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return "", 0, err
	}
	zw := zip.NewWriter(out)
	for _, full := range files {
		rel, err := filepath.Rel(workDir, full)
		if err != nil {
			continue
		}
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			continue
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		if info.Size() >= 1024*1024 {
			header.Method = zip.Store
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			_ = os.Remove(tmp)
			return "", 0, err
		}
		in, err := os.Open(full)
		if err != nil {
			continue
		}
		_, _ = io.Copy(w, in)
		_ = in.Close()
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return "", 0, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	if err := os.Rename(tmp, zipPath); err != nil {
		_ = os.Remove(zipPath)
		if err2 := os.Rename(tmp, zipPath); err2 != nil {
			_ = os.Remove(tmp)
			return "", 0, err2
		}
	}
	st, err := os.Stat(zipPath)
	if err != nil {
		return zipPath, 0, nil
	}
	return zipPath, st.Size(), nil
}

// foldersFromZip obtains the raw/display folder list from 归档结构.json, task_folders or zip entries.
func (m *Manager) foldersFromZip(zipPath, taskID string) []foxmailprofile.Folder {
	if zr, err := zip.OpenReader(zipPath); err == nil {
		defer zr.Close()
		for _, f := range zr.File {
			if strings.EqualFold(filepath.Base(f.Name), "归档结构.json") {
				rc, err := f.Open()
				if err == nil {
					data, _ := io.ReadAll(io.LimitReader(rc, 4*1024*1024))
					_ = rc.Close()
					var payload struct {
						Folders []structureFolder `json:"folders"`
					}
					if json.Unmarshal(data, &payload) == nil && len(payload.Folders) > 0 {
						out := make([]foxmailprofile.Folder, 0, len(payload.Folders))
						for _, sf := range payload.Folders {
							disp := sf.Display
							if disp == "" {
								disp = imaputf7.Decode(sf.Raw)
							}
							out = append(out, foxmailprofile.Folder{Raw: sf.Raw, Display: disp})
						}
						return out
					}
				}
				break
			}
		}
	}
	if m.st != nil && taskID != "" {
		if rows, err := m.st.FolderProgress(taskID); err == nil && len(rows) > 0 {
			out := make([]foxmailprofile.Folder, 0, len(rows))
			for _, r := range rows {
				disp := r.Display
				if disp == "" {
					disp = imaputf7.Decode(r.Raw)
				}
				out = append(out, foxmailprofile.Folder{Raw: r.Raw, Display: disp})
			}
			return out
		}
	}
	// Derive from entry directories.
	seen := map[string]bool{}
	var out []foxmailprofile.Folder
	if zr, err := zip.OpenReader(zipPath); err == nil {
		defer zr.Close()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
				continue
			}
			disp := mailparse.NormalizeArchiveFolder(f.Name)
			if !seen[disp] {
				seen[disp] = true
				parts := strings.Split(disp, "/")
				enc := make([]string, 0, len(parts))
				for _, p := range parts {
					enc = append(enc, imaputf7.Encode(p))
				}
				out = append(out, foxmailprofile.Folder{Raw: strings.Join(enc, "/"), Display: disp})
			}
		}
	}
	return out
}

const foxmailImportGuide = `如何导入 Foxmail
========================================

本压缩包里的每个 <邮箱> 目录都是 Foxmail 账号目录（macOS 格式，含 messages.db、Mail/、config/key_value.db 与本工具标记 .mail_archive.json）。
归档账号不含密码、不联网同步，不影响邮箱服务器上的邮件。

一、macOS
方式 1：直接放入 Foxmail 账号目录
1. 完全退出 Foxmail（Cmd+Q，终端 pgrep -x Foxmail 应无输出）。
2. Finder 里 Cmd+Shift+G，粘贴：
   ~/Library/Containers/com.tencent.Foxmail/Data/Library/Foxmail/Profiles
3. 把本压缩包里的每个 <邮箱> 目录整个拖进去（不能只拷 Mail/ 或只拷 messages.db，两者必须配套）。
4. 重新打开 Foxmail，左侧就会出现这些账号，点开就是原文件夹结构。

方式 2：放入备份库后通过本工具灌入
1. 把 <邮箱> 目录解压到本工具「设置」中配置的备份库目录下。
2. 打开本工具「备份库」页，应识别为 macOS 格式账号（提示不能直接还原属正常）。
3. 进入「灌入 Foxmail」页启动只读 IMAP 服务，勾选该账号自动批量灌入，或按页面说明手动新建 IMAP 账号收取。

二、Windows
Windows 版 Foxmail 的 Storage 不能直接读取本格式，请通过备份库 + 灌入：
1. 把本压缩包里的 <邮箱> 目录整个解压到本工具「设置」中配置的备份库目录下。
2. 打开本工具「备份库」页，应能看到该账号并显示「macOS 格式」标签。
3. 进入「灌入 Foxmail」页，勾选该账号自动批量灌入（或按页面说明启动本机只读 IMAP 服务后手动新建账号），由 Foxmail 自己收取邮件。

三、注意
- 目标机已有同邮箱的真实账号时不要覆盖原目录：把拷进去的目录改名为 <邮箱>.archive，两个账号并存。
- 更新某员工的归档：退出 Foxmail，用新目录整体替换旧的。
- 备份库目录中的账号不会自动合并到 Foxmail 已有账号；灌入生成的是新账号。
`

const foxmailGuideFileName = "如何导入Foxmail.txt"

func (m *Manager) templateProfileForExport() string {
	if !foxmailenv.IsMac {
		return ""
	}
	if root := m.FoxmailRootDir(); root != "" {
		return foxmailprofile.FindTemplateProfile(filepath.Join(root, "Profiles"))
	}
	return ""
}

func (m *Manager) buildFoxmailProfileDir(outDir string, t *store.Task, tpl string) (int, int, error) {
	if t.ZipPath == "" || !fileExists(t.ZipPath) {
		return 0, 0, fmt.Errorf("任务 %s 的归档文件已不在磁盘上", t.Mailbox)
	}
	folders := m.foldersFromZip(t.ZipPath, t.ID)
	written, boxes, err := foxmailprofile.BuildFromZip(outDir, t.Mailbox, t.ZipPath, folders, tpl)
	if err != nil {
		return 0, 0, fmt.Errorf("生成 %s 的 Foxmail 档案失败：%w", t.Mailbox, err)
	}
	if written <= 0 {
		return 0, 0, fmt.Errorf("%s 的归档包里没有可导出的邮件", t.Mailbox)
	}
	return written, boxes, nil
}

// BuildFoxmailPackage builds a zip containing Foxmail account directories for the selected tasks.
func (m *Manager) BuildFoxmailPackage(taskIDs []string) (string, error) {
	if len(taskIDs) == 0 {
		return "", errors.New("没有选中归档任务")
	}
	pkgDir := filepath.Join(m.cfg.TmpDir, "packages")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Join(pkgDir, "foxmail-src-"+randomID())
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(base)
	tpl := m.templateProfileForExport()
	seen := map[string]bool{}
	for _, id := range taskIDs {
		t, err := m.st.GetTask(id)
		if err != nil || t == nil {
			return "", errors.New("任务不存在：" + id)
		}
		name := foxmailprofile.SafeDirName(t.Mailbox)
		key := strings.ToLower(name)
		if seen[key] {
			return "", fmt.Errorf("同一次导出里有重复邮箱：%s", t.Mailbox)
		}
		seen[key] = true
		if _, _, err := m.buildFoxmailProfileDir(filepath.Join(base, name), t, tpl); err != nil {
			return "", err
		}
	}
	_ = os.WriteFile(filepath.Join(base, foxmailGuideFileName), []byte(foxmailImportGuide), 0o644)
	outZip := filepath.Join(pkgDir, "foxmail-profile-"+randomID()+".zip")
	if err := zipDirectory(base, outZip, ""); err != nil {
		return "", err
	}
	return outZip, nil
}

// SaveFoxmailProfiles writes selected tasks' Foxmail account directories directly under destDir.
func (m *Manager) SaveFoxmailProfiles(taskIDs []string, destDir string) ([]map[string]any, error) {
	m.backupMu.Lock()
	defer m.backupMu.Unlock()
	if len(taskIDs) == 0 {
		return nil, errors.New("没有选中归档任务")
	}
	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		return nil, errors.New("还没有设置备份库目录，请先在「设置」中填写备份库目录")
	}
	destDir = filepath.Clean(destDir)
	if st, err := os.Stat(destDir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("备份库目录不存在或不是文件夹：%s", destDir)
	}
	type saveItem struct {
		task *store.Task
		name string
	}
	tpl := m.templateProfileForExport()
	seen := map[string]bool{}
	items := make([]saveItem, 0, len(taskIDs))
	for _, id := range taskIDs {
		t, err := m.st.GetTask(id)
		if err != nil || t == nil {
			return nil, errors.New("任务不存在：" + id)
		}
		if t.ZipPath == "" || !fileExists(t.ZipPath) {
			return nil, fmt.Errorf("任务 %s 的归档文件已不在磁盘上", t.Mailbox)
		}
		name := foxmailprofile.SafeDirName(t.Mailbox)
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("同一次保存里有重复邮箱：%s", t.Mailbox)
		}
		seen[key] = true
		target := filepath.Join(destDir, name)
		if _, err := os.Stat(target); err == nil {
			return nil, fmt.Errorf("备份库已存在同名目录：%s，请先改名或删除后重试", name)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("检查备份库目录失败：%w", err)
		}
		items = append(items, saveItem{task: t, name: name})
	}
	tempDir, err := os.MkdirTemp(destDir, ".foxmail-save-")
	if err != nil {
		return nil, fmt.Errorf("创建临时目录失败：%w", err)
	}
	defer os.RemoveAll(tempDir)
	results := make([]map[string]any, 0, len(items))
	for _, it := range items {
		mails, boxes, err := m.buildFoxmailProfileDir(filepath.Join(tempDir, it.name), it.task, tpl)
		if err != nil {
			return nil, err
		}
		results = append(results, map[string]any{
			"task_id": it.task.ID, "mailbox": it.task.Mailbox,
			"dir": filepath.Join(destDir, it.name), "mails": mails, "boxes": boxes,
		})
	}
	moved := make([]string, 0, len(items))
	for _, it := range items {
		src := filepath.Join(tempDir, it.name)
		dst := filepath.Join(destDir, it.name)
		if _, err := os.Stat(dst); err == nil {
			for _, p := range moved {
				_ = os.RemoveAll(p)
			}
			return nil, fmt.Errorf("备份库已存在同名目录：%s，请先改名或删除后重试", it.name)
		} else if !os.IsNotExist(err) {
			for _, p := range moved {
				_ = os.RemoveAll(p)
			}
			return nil, fmt.Errorf("检查备份库目录失败：%w", err)
		}
		if err := renameProfileDir(src, dst); err != nil {
			for _, p := range moved {
				_ = os.RemoveAll(p)
			}
			return nil, fmt.Errorf("写入备份库失败（目标目录可能被 Foxmail、杀毒软件或资源管理器占用，请稍后重试）：%w", err)
		}
		moved = append(moved, dst)
	}
	return results, nil
}

func (m *Manager) FoxmailRootDir() string {
	v := m.cfg.LoadVault()
	return foxmailenv.FoxmailRoot(v.FoxmailRoot)
}

// ImportTasksToFoxmail generates profiles directly into Foxmail for Mac's Profiles directory.
func (m *Manager) ImportTasksToFoxmail(taskIDs []string) ([]map[string]any, error) {
	if !foxmailenv.IsMac {
		return nil, errors.New("仅 macOS 支持一键导入本机 Foxmail；Windows 请下载「Foxmail 档案」保存到备份库后通过「灌入 Foxmail」导入")
	}
	if len(taskIDs) == 0 {
		return nil, errors.New("没有选中归档任务")
	}
	root := m.FoxmailRootDir()
	if root == "" {
		return nil, errors.New("还没有探测到 Foxmail 数据目录，请先在「设置」中手动填写 Foxmail 数据目录")
	}
	accountsDir := filepath.Join(root, "Profiles")
	if err := os.MkdirAll(accountsDir, 0o755); err != nil {
		return nil, err
	}
	if err := foxmailenv.EnsureStopped(); err != nil {
		return nil, err
	}
	results := []map[string]any{}
	for _, id := range taskIDs {
		t, err := m.st.GetTask(id)
		if err != nil || t == nil {
			return results, errors.New("任务不存在：" + id)
		}
		if t.ZipPath == "" || !fileExists(t.ZipPath) {
			return results, fmt.Errorf("任务 %s 的归档文件已不在磁盘上", t.Mailbox)
		}
		baseName := foxmailprofile.SafeDirName(t.Mailbox)
		target := filepath.Join(accountsDir, baseName)
		if dirExists(target) {
			if fileExists(filepath.Join(target, foxmailprofile.MarkerFile)) {
				if err := os.RemoveAll(target); err != nil {
					return results, fmt.Errorf("清理旧归档账号失败：%w", err)
				}
			} else {
				target = filepath.Join(accountsDir, baseName+".archive")
				if dirExists(target) {
					if fileExists(filepath.Join(target, foxmailprofile.MarkerFile)) {
						_ = os.RemoveAll(target)
					} else {
						return results, fmt.Errorf("本机已存在同名账号目录且不是本工具生成的：%s", target)
					}
				}
			}
		}
		tpl := foxmailprofile.FindTemplateProfile(accountsDir)
		folders := m.foldersFromZip(t.ZipPath, t.ID)
		mails, boxes, err := foxmailprofile.BuildFromZip(target, t.Mailbox, t.ZipPath, folders, tpl)
		if err != nil {
			return results, fmt.Errorf("生成 %s 的账号目录失败：%w", t.Mailbox, err)
		}
		_ = m.st.UpdateTask(t.ID, map[string]any{
			"foxmail_profile": target, "foxmail_time": store.NowStr(), "foxmail_mails": mails,
		})
		results = append(results, map[string]any{"task_id": t.ID, "mailbox": t.Mailbox, "dir": target, "mails": mails, "boxes": boxes})
	}
	_ = foxmailenv.OpenFoxmail()
	m.emitTask()
	return results, nil
}
