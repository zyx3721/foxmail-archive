package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"foxmail-archive/internal/app"
	"foxmail-archive/internal/buildinfo"
	"foxmail-archive/internal/config"
	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/imapserver"
	"foxmail-archive/internal/logx"
	"foxmail-archive/internal/vault"
)

func usage() {
	fmt.Fprintf(os.Stderr, `foxmail-archive %s — 离职邮箱归档与 Foxmail 备份库

用法：
  foxmail-archive [serve] [--port 8765] [--no-browser] [--data-dir DIR]
  foxmail-archive collect --out <备份库目录> --password <统一密码> [--host imap.exmail.qq.com] [--port 993] [--restart] <邮箱...>
  foxmail-archive imapd --backup <备份库目录> [--port 143] [--password foxmail]
  foxmail-archive version
`, buildinfo.Version)
}

func main() {
	foxmailenv.InitConsole()
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "version", "--version", "-version":
			fmt.Printf("foxmail-archive %s\ncommit: %s\nbuild: %s\ngo: %s\n",
				buildinfo.Version, buildinfo.Commit, buildinfo.BuildDate, runtime.Version())
			return
		case "help", "--help", "-h":
			usage()
			return
		case "collect":
			os.Exit(runCollectCLI(args[1:]))
		case "imapd":
			os.Exit(runImapdCLI(args[1:]))
		case "serve":
			args = args[1:]
		}
	}
	runServe(args)
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func runServe(args []string) {
	fs := newFlagSet("serve")
	port := fs.Int("port", 8765, "监听端口（被占用时自动后移）")
	host := fs.String("host", "127.0.0.1", "监听地址（默认仅本机）")
	noBrowser := fs.Bool("no-browser", false, "启动后不自动打开浏览器")
	dataDir := fs.String("data-dir", "", "数据目录（默认：程序同目录/data；仅调试/迁移使用）")
	if err := fs.Parse(args); err != nil {
		usage()
		os.Exit(2)
	}
	cfg, err := config.Resolve(*port, *host, *noBrowser, *dataDir, buildinfo.Version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "启动失败：", err)
		os.Exit(1)
	}
	a, err := app.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "启动失败：", err)
		os.Exit(1)
	}
	if err := a.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败：", err)
		a.Close()
		os.Exit(1)
	}
	osLabel := foxmailenv.Platform()
	if osLabel == "macOS" {
		osLabel = "MacOS"
	}
	var startup strings.Builder
	fmt.Fprintf(&startup, "foxmail-archive %s 已启动（%s）\n", buildinfo.Version, osLabel)
	fmt.Fprintf(&startup, "  控制台：%s\n", a.URL())
	fmt.Fprintf(&startup, "  数据目录：%s\n", cfg.DataDir)
	fmt.Fprintf(&startup, "  归档目录：%s\n", cfg.LoadSettings().ArchiveDir)
	fmt.Fprintf(&startup, "  备份库目录：%s\n", a.Vault.BackupDir())
	if root := a.Vault.FoxmailRoot(); root != "" {
		fmt.Fprintf(&startup, "  账号目录：%s\n", a.Vault.AccountsDir())
		if foxmailenv.IsWindows {
			fmt.Fprintf(&startup, "  账号登记表：%s\n", foxmailenv.StorageListPath(root))
		}
	} else {
		startup.WriteString("  未探测到 Foxmail 数据目录，请在界面「设置」中手动设置 Foxmail 数据目录。\n")
	}
	startup.WriteString("  使用期间请保持本窗口开启；关闭窗口或按 Ctrl+C 停止服务。\n")
	fmt.Fprint(os.Stdout, startup.String())
	a.StartBackground()
	a.Wait()
	a.Close()
}

func runImapdCLI(args []string) int {
	fs := newFlagSet("imapd")
	backup := fs.String("backup", "", "备份库目录")
	port := fs.Int("port", 143, "监听端口")
	password := fs.String("password", "foxmail", "本机口令")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*backup) == "" {
		fmt.Fprintln(os.Stderr, "缺少 --backup <备份库目录>")
		return 2
	}
	abs, err := filepath.Abs(*backup)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	svc := imapserver.NewService(func() string { return abs })
	p, err := svc.Start(*port, *password)
	if err != nil {
		fmt.Fprintln(os.Stderr, "启动失败：", err)
		return 1
	}
	fmt.Printf("只读 IMAP 服务已启动：127.0.0.1:%d  口令：%s  备份库：%s\n", p, *password, abs)
	fmt.Println("按 Ctrl+C 停止。")
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
	_ = svc.Stop()
	return 0
}

func runCollectCLI(args []string) int {
	fs := newFlagSet("collect")
	out := fs.String("out", "", "备份库目录")
	password := fs.String("password", "", "统一密码/授权码")
	host := fs.String("host", "imap.exmail.qq.com", "IMAP 服务器")
	port := fs.Int("port", 993, "IMAP 端口")
	restart := fs.Bool("restart", false, "忽略已有中断部分，重新采集")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	emails := fs.Args()
	if strings.TrimSpace(*out) == "" || len(emails) == 0 || strings.TrimSpace(*password) == "" {
		fmt.Fprintln(os.Stderr, "用法：foxmail-archive collect --out <备份库目录> --password <统一密码> [--host ...] [--port 993] <邮箱...>")
		return 2
	}
	abs, err := filepath.Abs(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "无法创建备份库目录：", err)
		return 1
	}
	tmp, err := os.MkdirTemp("", "foxmail-archive-cli-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(tmp)
	cfg := &config.Config{
		AppDir: tmp, DataDir: tmp, VaultPath: filepath.Join(tmp, "vault.json"),
		TmpDir: tmp, DefaultArchiveDir: filepath.Join(tmp, "archive"),
		Version: buildinfo.Version, Commit: buildinfo.Commit, BuildDate: buildinfo.BuildDate,
	}
	vc := cfg.LoadVault()
	vc.BackupDir = abs
	if err := cfg.SaveVault(vc); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	svc := vault.New(cfg, logx.New(""))
	if _, err := svc.StartCollect(emails, *password, *host, *port, *restart); err != nil {
		fmt.Fprintln(os.Stderr, "启动采集失败：", err)
		return 1
	}
	fmt.Printf("开始采集 %d 个邮箱 → %s\n", len(emails), abs)
	last := ""
	for {
		status := svc.CollectStatus()
		running, _ := status["running"].(bool)
		if job, ok := status["job"].(vault.CollectJobView); ok {
			line := fmt.Sprintf("%s | %s", job.Status, job.Current)
			if line != last {
				fmt.Println("  ", line)
				last = line
			}
			if !running {
				for _, a := range job.Accounts {
					fmt.Printf("  - %s: %s 邮件=%d 失败=%d %s\n", a.Email, a.Status, a.Mails, a.Failed, a.Error)
				}
				if job.Status == "success" || job.Status == "partial" {
					return 0
				}
				return 1
			}
		} else if !running {
			return 1
		}
		time.Sleep(1 * time.Second)
	}
}
