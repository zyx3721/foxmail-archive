package archiver

import (
	"errors"
	"strings"
	"time"

	"foxmail-archive/internal/imapclient"
)

type ProbeFolder struct {
	Raw     string `json:"raw"`
	Display string `json:"display"`
	Mails   int    `json:"mails"`
	Size    int64  `json:"size"`
	Oldest  string `json:"oldest,omitempty"`
}

type ProbeResult struct {
	Mailbox    string        `json:"mailbox"`
	Host       string        `json:"host"`
	Port       int           `json:"port"`
	Folders    []ProbeFolder `json:"folders"`
	TotalMails int           `json:"total_mails"`
	TotalSize  int64         `json:"total_size"`
	EstSeconds float64       `json:"est_seconds"`
	Workers    int           `json:"workers"`
	AvgBps     float64       `json:"avg_bps"`
}

type probeHooks struct {
	onFolders      func(total, workers int)
	onFolderStart  func(display string, mails int)
	onMailProgress func(done, total int)
	onFolderDone   func(res *ProbeResult, done, total int)
}

// Probe connects to the mailbox read-only and returns per-folder counts/sizes/oldest dates.
// It never downloads message bodies.
func (m *Manager) Probe(mailbox, password, host string, port int) (*ProbeResult, error) {
	return m.probeRun(mailbox, password, host, port, nil)
}

func (m *Manager) probeRun(mailbox, password, host string, port int, hooks *probeHooks) (*ProbeResult, error) {
	mailbox = strings.TrimSpace(mailbox)
	if !mailboxRe.MatchString(mailbox) {
		return nil, errors.New("邮箱格式不正确")
	}
	if strings.TrimSpace(password) == "" {
		return nil, errors.New("请填写邮箱密码或客户端授权码")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = defaultHost
	}
	if port <= 0 {
		port = defaultPort
	}
	conn, err := dialLogin(host, port, mailbox, password, m.logger)
	if err != nil {
		return nil, errors.New(friendlyLoginError(err))
	}
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	boxes, err := conn.List()
	if err != nil {
		return nil, errors.New("读取文件夹失败：" + err.Error())
	}
	imapclient.SortMailboxes(boxes)
	type probeTarget struct{ raw, display string }
	targets := make([]probeTarget, 0, len(boxes))
	seen := map[string]bool{}
	for _, b := range boxes {
		if b.NoSelect() || strings.TrimSpace(b.Raw) == "" {
			continue
		}
		disp := imapclient.LocalizeFolderName(b.Raw, b.Display)
		if disp == "" {
			disp = b.Raw
		}
		if seen[disp] {
			disp = disp + " (" + b.Raw + ")"
		}
		seen[disp] = true
		targets = append(targets, probeTarget{raw: b.Raw, display: disp})
	}
	res := &ProbeResult{Mailbox: mailbox, Host: host, Port: port, Workers: Workers(), Folders: []ProbeFolder{}}
	if hooks != nil && hooks.onFolders != nil {
		hooks.onFolders(len(targets), res.Workers)
	}
	for idx, target := range targets {
		if hooks != nil && hooks.onFolderStart != nil {
			hooks.onFolderStart(target.display, 0)
		}
		if _, err := conn.Select(target.raw, true); err != nil {
			// Retry once with a fresh connection for transient network failures.
			if imapclient.IsNetError(err) {
				conn.Close()
				conn = nil
				if nc, derr := dialLogin(host, port, mailbox, password, m.logger); derr == nil {
					conn = nc
					if _, err2 := conn.Select(target.raw, true); err2 == nil {
						err = nil
					}
				} else {
					err = derr
				}
			}
			if err != nil {
				if conn == nil {
					return nil, errors.New("重新连接邮箱失败：" + err.Error())
				}
				res.Folders = append(res.Folders, ProbeFolder{Raw: target.raw, Display: target.display, Mails: 0, Size: 0})
				if hooks != nil && hooks.onFolderDone != nil {
					hooks.onFolderDone(res, idx+1, len(targets))
				}
				continue
			}
		}
		uids, err := conn.UidSearchAll()
		if err != nil {
			return nil, errors.New("读取文件夹 " + target.display + " 失败：" + err.Error())
		}
		if hooks != nil && hooks.onFolderStart != nil {
			hooks.onFolderStart(target.display, len(uids))
		}
		infos, err := conn.UidFetchInfoProgress(uids, func(done, total int) {
			if hooks != nil && hooks.onMailProgress != nil {
				hooks.onMailProgress(done, total)
			}
		})
		if err != nil {
			return nil, errors.New("读取邮件大小失败：" + err.Error())
		}
		var size int64
		var oldest time.Time
		for _, u := range uids {
			info := infos[u]
			size += info.Size
			if info.InternalDate != "" {
				t := imapclient.ParseInternalDate(info.InternalDate)
				if !t.IsZero() && (oldest.IsZero() || t.Before(oldest)) {
					oldest = t
				}
			}
		}
		pf := ProbeFolder{Raw: target.raw, Display: target.display, Mails: len(uids), Size: size}
		if !oldest.IsZero() {
			pf.Oldest = oldest.Format("2006-01-02")
		}
		res.Folders = append(res.Folders, pf)
		res.TotalMails += pf.Mails
		res.TotalSize += pf.Size
		if hooks != nil && hooks.onFolderDone != nil {
			hooks.onFolderDone(res, idx+1, len(targets))
		}
	}
	avg := 0.0
	if m.st != nil {
		avg = m.st.AvgThroughput()
	}
	if avg <= 0 {
		avg = 1.2 * 1024 * 1024
	}
	res.AvgBps = avg
	if res.TotalSize > 0 {
		res.EstSeconds = float64(res.TotalSize) / avg
		if res.EstSeconds < 1 {
			res.EstSeconds = 1
		}
	}
	return res, nil
}
