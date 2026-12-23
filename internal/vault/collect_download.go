package vault

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"foxmail-archive/internal/foxmailprofile"
	"foxmail-archive/internal/imapclient"
)

type collectFolderPlan struct {
	Folder       foxmailprofile.Folder
	AccountIndex int
	UIDs         []uint32
	Sizes        map[uint32]int64
	SizeTotal    int64
	Existing     int
	SkippedBytes int64
}

type collectBatchJob struct {
	FolderIdx int
	UIDs      []uint32
}

type collectBatchQueue struct {
	mu    sync.Mutex
	items []*collectBatchJob
}

func (q *collectBatchQueue) pop() *collectBatchJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil
	}
	it := q.items[0]
	q.items = q.items[1:]
	return it
}

func (q *collectBatchQueue) pushFront(b *collectBatchJob) {
	q.mu.Lock()
	q.items = append([]*collectBatchJob{b}, q.items...)
	q.mu.Unlock()
}

func (q *collectBatchQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

type collectDownloadState struct {
	mu       sync.Mutex
	fatalErr string
	tooMany  bool
}

func (d *collectDownloadState) setFatal(msg string) {
	d.mu.Lock()
	if d.fatalErr == "" {
		d.fatalErr = msg
	}
	d.mu.Unlock()
}

func (d *collectDownloadState) getFatal() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fatalErr
}

func (d *collectDownloadState) isAborted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fatalErr != ""
}

func (d *collectDownloadState) setTooMany() {
	d.mu.Lock()
	d.tooMany = true
	d.mu.Unlock()
}

func (d *collectDownloadState) takeTooMany() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := d.tooMany
	d.tooMany = false
	return v
}

// collectWorkers reads MAIL_WORKERS (1..8, default 4) like archive tasks.
func collectWorkers() int {
	def := 4
	v := strings.TrimSpace(os.Getenv("MAIL_WORKERS"))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	return n
}

// runCollectDownloads downloads queued batches over MAIL_WORKERS parallel IMAP connections
// while serializing Foxmail profile writes. It returns a fatal error message, if any.
func (s *Service) runCollectDownloads(
	job *CollectJob,
	idx int,
	acc *CollectAccount,
	plans []collectFolderPlan,
	queue *collectBatchQueue,
	builder *foxmailprofile.Builder,
	host string,
	port int,
	password string,
	updateFoldersDone func(),
) string {
	dl := &collectDownloadState{}
	var writeMu sync.Mutex

	dialWorker := func() (*imapclient.Client, error) {
		c, err := imapclient.Dial(host, port, 300*time.Second)
		if err != nil {
			return nil, err
		}
		c.SetLogger(s.logger)
		if err := c.Login(acc.Email, password); err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	}

	worker := func() {
		if job.isCancelled() || dl.isAborted() {
			return
		}
		wconn, err := dialWorker()
		if err != nil {
			if imapclient.IsTooManyConnections(err) {
				dl.setTooMany()
				return
			}
			for attempt := 0; attempt < 3 && err != nil; attempt++ {
				if job.isCancelled() {
					return
				}
				time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
				wconn, err = dialWorker()
			}
			if err != nil {
				if imapclient.IsTooManyConnections(err) {
					dl.setTooMany()
				} else {
					dl.setFatal("无法建立下载连接：" + classifyLoginError(err))
				}
				return
			}
		}
		defer func() {
			if wconn != nil {
				wconn.Close()
			}
		}()

		selRaw := ""
		reconnect := func() bool {
			if wconn != nil {
				wconn.Close()
				wconn = nil
			}
			for attempt := 0; attempt < 3; attempt++ {
				if job.isCancelled() {
					return false
				}
				nc, e := dialWorker()
				if e == nil {
					wconn = nc
					selRaw = ""
					return true
				}
				if imapclient.IsTooManyConnections(e) {
					dl.setTooMany()
					return false
				}
				time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			}
			return false
		}

		for {
			if job.isCancelled() || dl.isAborted() {
				return
			}
			b := queue.pop()
			if b == nil {
				return
			}
			plan := plans[b.FolderIdx]
			if selRaw != plan.Folder.Raw {
				_, serr := wconn.Select(plan.Folder.Raw, true)
				if serr != nil {
					if imapclient.IsTooManyConnections(serr) {
						queue.pushFront(b)
						dl.setTooMany()
						return
					}
					if imapclient.IsNetError(serr) && reconnect() {
						_, serr = wconn.Select(plan.Folder.Raw, true)
					}
					if serr != nil {
						queue.pushFront(b)
						dl.setFatal("下载 " + plan.Folder.Display + " 失败：" + serr.Error())
						return
					}
				}
				selRaw = plan.Folder.Raw
			}

			var got map[uint32][]byte
			var ferr error
			for attempt := 0; attempt < 4; attempt++ {
				if job.isCancelled() || dl.isAborted() {
					queue.pushFront(b)
					return
				}
				got, ferr = wconn.UidFetchRaw(b.UIDs)
				if ferr == nil {
					break
				}
				if imapclient.IsTooManyConnections(ferr) {
					queue.pushFront(b)
					dl.setTooMany()
					return
				}
				if !imapclient.IsNetError(ferr) {
					break
				}
				if !reconnect() {
					break
				}
				if _, e := wconn.Select(plan.Folder.Raw, true); e != nil {
					break
				}
				selRaw = plan.Folder.Raw
				time.Sleep(time.Duration(attempt+1) * time.Second)
			}
			if ferr != nil && len(got) == 0 {
				if job.isCancelled() {
					queue.pushFront(b)
					return
				}
				dl.setFatal("下载 " + plan.Folder.Display + " 失败：" + ferr.Error())
				return
			}

			for _, uid := range b.UIDs {
				if job.isCancelled() || dl.isAborted() {
					return
				}
				rawBytes := got[uid]
				if rawBytes == nil {
					var serr error
					for attempt := 0; attempt < 4; attempt++ {
						if job.isCancelled() {
							break
						}
						if imapclient.IsNetError(serr) && attempt > 0 {
							if reconnect() {
								_, _ = wconn.Select(plan.Folder.Raw, true)
								selRaw = plan.Folder.Raw
							}
						}
						got1, e := wconn.UidFetchRaw([]uint32{uid})
						if e == nil && got1[uid] != nil {
							rawBytes = got1[uid]
							serr = nil
							break
						}
						if e != nil {
							serr = e
						} else {
							serr = errors.New("服务器未返回该邮件内容")
						}
						if imapclient.IsTooManyConnections(serr) {
							dl.setFatal("服务器拒绝新连接（Too many simultaneous connections），请稍后重试")
							return
						}
						time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
					}
					if rawBytes == nil {
						if job.isCancelled() {
							return
						}
						s.mutate(job, func(j *CollectJob) { j.Accounts[idx].Failed++ })
						continue
					}
				}
				writeMu.Lock()
				added, aerr := builder.AddMail(plan.Folder.Display, rawBytes)
				var checkpointErr error
				if aerr == nil && added {
					checkpointErr = builder.Checkpoint()
				}
				writeMu.Unlock()
				if aerr != nil {
					dl.setFatal("写入索引失败：" + aerr.Error())
					return
				}
				if checkpointErr != nil {
					dl.setFatal("保存采集进度失败：" + checkpointErr.Error())
					return
				}
				if added {
					s.mutate(job, func(j *CollectJob) {
						a := j.Accounts[idx]
						if plan.AccountIndex >= 0 && plan.AccountIndex < len(a.Folders) {
							a.Folders[plan.AccountIndex].Done++
							a.Folders[plan.AccountIndex].SizeDone += int64(len(rawBytes))
						}
						a.Mails++
						a.Bytes += int64(len(rawBytes))
					})
				}
			}
			updateFoldersDone()
		}
	}

	active := collectWorkers()
	if active > queue.len() {
		active = queue.len()
	}
	if active < 1 {
		active = 1
	}
	s.mutate(job, func(j *CollectJob) {
		if idx < len(j.Accounts) {
			if active > 1 {
				j.Current = fmt.Sprintf("%s · %d 连接并行", acc.Email, active)
			} else {
				j.Current = acc.Email
			}
		}
	})
	retries := 2
	for queue.len() > 0 {
		if job.isCancelled() || dl.isAborted() {
			break
		}
		if active > queue.len() {
			active = queue.len()
		}
		if active < 1 {
			active = 1
		}
		var wg sync.WaitGroup
		for i := 0; i < active; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				worker()
			}()
		}
		wg.Wait()
		if queue.len() == 0 || job.isCancelled() || dl.isAborted() {
			break
		}
		if dl.takeTooMany() {
			if active > 1 {
				active = 1
				continue
			}
			dl.setFatal("服务器拒绝新连接（Too many simultaneous connections），请稍后重试")
			break
		}
		retries--
		if retries < 0 {
			dl.setFatal("下载过程中连接反复中断，已停止。已下载部分保留，可再次采集继续")
			break
		}
	}
	return dl.getFatal()
}
