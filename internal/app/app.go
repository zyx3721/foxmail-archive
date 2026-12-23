// Package app wires configuration, storage, services, HTTP server and lifecycle.
package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"foxmail-archive/internal/archiver"
	"foxmail-archive/internal/config"
	"foxmail-archive/internal/events"
	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/httpapi"
	"foxmail-archive/internal/imapserver"
	"foxmail-archive/internal/logx"
	"foxmail-archive/internal/store"
	"foxmail-archive/internal/vault"
)

type App struct {
	Cfg      *config.Config
	Logger   *logx.Logger
	Store    *store.Store
	Search   *store.SearchIndex
	Vault    *vault.Service
	Archiver *archiver.Manager
	Push     *imapserver.Service
	Bus      *events.Bus

	handler http.Handler
	srv     *http.Server
	ln      net.Listener
}

// New initializes directories, migrates legacy data and constructs all services.
func New(cfg *config.Config) (*App, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	logger := logx.New(cfg.LogDir)

	backedUp, err := cfg.BackupLegacyData()
	if err != nil {
		logger.Warnf("备份旧数据失败（继续启动）：%v", err)
	} else if backedUp != "" {
		logger.Infof("已备份旧版数据到：%s", backedUp)
	}

	st, err := store.Open(cfg.DBPath, logger)
	if err != nil {
		logger.Close()
		return nil, fmt.Errorf("打开任务库失败：%w", err)
	}
	if n, err := st.MarkInterruptedFailed(); err == nil && n > 0 {
		logger.Infof("已将 %d 个上次未结束的任务标记为失败", n)
	}
	idx, err := store.OpenSearch(cfg.SearchDBPath, logger)
	if err != nil {
		st.Close()
		logger.Close()
		return nil, fmt.Errorf("打开检索库失败：%w", err)
	}
	cfg.MarkLegacyMigrated()
	if set := cfg.LoadSettings(); len(set.ArchiveRoots) > 0 {
		if n, err := st.SyncArchiveRoots(set.ArchiveRoots); err != nil {
			logger.Warnf("同步归档根失败：%v", err)
		} else if n > 0 {
			logger.Infof("已从归档根登记 %d 个归档包", n)
		}
	}

	bus := events.New()
	vaultSvc := vault.New(cfg, logger)
	vaultSvc.Emit = bus.Publish
	archMgr := archiver.NewManager(cfg, st, idx, logger)
	archMgr.Emit = bus.Publish
	pushSvc := imapserver.NewService(func() string { return vaultSvc.BackupDir() })
	pushSvc.Emit = bus.Publish
	pushSvc.SetAccountExists(func(name string) bool {
		return foxmailenv.HasAccountDir(vaultSvc.FoxmailRoot(), name)
	})

	handler := httpapi.New(httpapi.Deps{
		Cfg: cfg, Store: st, Search: idx, Vault: vaultSvc, Archiver: archMgr, Push: pushSvc, Bus: bus,
	})
	a := &App{
		Cfg: cfg, Logger: logger, Store: st, Search: idx, Vault: vaultSvc,
		Archiver: archMgr, Push: pushSvc, Bus: bus, handler: handler,
	}
	return a, nil
}

// StartBackground launches non-blocking startup tasks after the startup summary is printed.
func (a *App) StartBackground() {
	a.Vault.Prewarm()
	go a.backfillSearchIndex()
}

func fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func (a *App) backfillSearchIndex() {
	tasks, err := a.Store.TasksWithZip()
	if err != nil {
		return
	}
	forceReindex := a.Search.NeedsReindex()
	checked := 0
	failed := false
	for _, t := range tasks {
		if t.ZipPath == "" || !fileExists(t.ZipPath) {
			continue
		}
		checked++
		if !forceReindex && a.Search.HasTaskIndex(t.ID) {
			continue
		}
		if err := a.Search.IndexArchive(t.ID, t.Mailbox, t.ZipPath); err != nil {
			failed = true
			a.Logger.Warnf("[检索索引] %s 建立失败：%v", t.Mailbox, err)
		} else {
			a.Bus.Publish("index-updated")
		}
	}
	if forceReindex {
		if failed {
			a.Logger.Warnf("[检索索引] 索引版本升级未完成，部分归档包重建失败，下次启动将继续重试")
		} else if err := a.Search.MarkIndexCurrent(); err != nil {
			a.Logger.Warnf("[检索索引] 保存索引版本失败：%v", err)
		} else if checked > 0 {
			a.Logger.Infof("[检索索引] 索引版本升级完成，已重建 %d 个归档包", checked)
		}
	}
	if checked > 0 {
		a.Logger.Infof("[检索索引] 已检查 %d 个归档包", checked)
	}
}

func listenWithFallback(host string, startPort int) (net.Listener, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	var lastErr error
	for i := 0; i < 20; i++ {
		port := startPort + i
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
		if err == nil {
			return ln, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("找不到可用端口（%d~%d）：%w", startPort, startPort+19, lastErr)
}

// URL returns the browser URL for the running console.
func (a *App) URL() string {
	host := a.Cfg.Host
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s:%d/", host, a.Cfg.Port)
}

// Start listens, serves HTTP and opens the browser unless --no-browser.
func (a *App) Start() error {
	ln, err := listenWithFallback(a.Cfg.Host, a.Cfg.Port)
	if err != nil {
		return err
	}
	a.ln = ln
	a.Cfg.Port = ln.Addr().(*net.TCPAddr).Port
	a.srv = &http.Server{
		Handler:           a.handler,
		ReadHeaderTimeout: 15 * time.Second,
	}
	go func() {
		if err := a.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			a.Logger.Errorf("HTTP 服务异常退出：%v", err)
		}
	}()
	if !a.Cfg.NoBrowser {
		url := a.URL()
		go func() {
			time.Sleep(350 * time.Millisecond)
			if err := foxmailenv.OpenBrowser(url); err != nil {
				a.Logger.Warnf("自动打开浏览器失败：%v，请手动访问 %s", err, url)
			}
		}()
	}
	return nil
}

// Wait blocks until Ctrl+C / SIGTERM.
func (a *App) Wait() {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
}

// Close shuts down servers and storage gracefully.
func (a *App) Close() {
	if a.Push != nil {
		_ = a.Push.Stop()
	}
	if a.Archiver != nil {
		a.Archiver.Shutdown()
	}
	if a.Vault != nil {
		a.Vault.ShutdownCollect(5 * time.Second)
	}
	if a.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.srv.Shutdown(ctx)
		cancel()
	}
	if a.Search != nil {
		_ = a.Search.Close()
	}
	if a.Store != nil {
		_ = a.Store.Close()
	}
	if a.Logger != nil {
		a.Logger.Infof("foxmail-archive 已退出")
		a.Logger.Close()
	}
}
