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

// Probe connects to the mailbox read-only and returns per-folder counts/sizes/oldest dates.
// It never downloads message bodies.
func (m *Manager) Probe(mailbox, password, host string, port int) (*ProbeResult, error) {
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
	defer conn.Close()
	boxes, err := conn.List()
	if err != nil {
		return nil, errors.New("读取文件夹失败：" + err.Error())
	}
	imapclient.SortMailboxes(boxes)
	res := &ProbeResult{Mailbox: mailbox, Host: host, Port: port, Workers: Workers(), Folders: []ProbeFolder{}}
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
		if _, err := conn.Select(b.Raw, true); err != nil {
			// Retry once with a fresh connection for transient network failures.
			if imapclient.IsNetError(err) {
				conn.Close()
				if nc, derr := dialLogin(host, port, mailbox, password, m.logger); derr == nil {
					conn = nc
					if _, err2 := conn.Select(b.Raw, true); err2 == nil {
						err = nil
					}
				}
			}
			if err != nil {
				res.Folders = append(res.Folders, ProbeFolder{Raw: b.Raw, Display: disp, Mails: 0, Size: 0})
				continue
			}
		}
		uids, err := conn.UidSearchAll()
		if err != nil {
			return nil, errors.New("读取文件夹 " + disp + " 失败：" + err.Error())
		}
		infos, err := conn.UidFetchInfo(uids)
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
		pf := ProbeFolder{Raw: b.Raw, Display: disp, Mails: len(uids), Size: size}
		if !oldest.IsZero() {
			pf.Oldest = oldest.Format("2006-01-02")
		}
		res.Folders = append(res.Folders, pf)
		res.TotalMails += pf.Mails
		res.TotalSize += pf.Size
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
