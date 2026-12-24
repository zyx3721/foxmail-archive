// Package imapserver implements a small read-only IMAP4rev1 subset that lets Foxmail
// (Windows 7.2 / macOS) "receive" mails from foxmail-archive backup profiles.
package imapserver

import (
	"bufio"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"foxmail-archive/internal/buildinfo"
	"foxmail-archive/internal/foxmailenv"
	"foxmail-archive/internal/imapclient"
	"foxmail-archive/internal/imaputf7"
	"foxmail-archive/internal/mailparse"
)

const (
	delim         = "/"
	defaultPort   = 143
	defaultPass   = "foxmail"
	maxLogLines   = 300
	capabilityStr = "IMAP4rev1 AUTH=PLAIN AUTH=LOGIN ID IDLE"

	// selectLogDedupeWindow suppresses duplicate folder-select logs from Foxmail's extra sync connections.
	selectLogDedupeWindow = 15 * time.Second
)

var specialTypes = map[int]string{1: "INBOX", 2: "Drafts", 3: "Sent Messages", 4: "Deleted Messages"}

var junkTitles = map[string]bool{"junk": true, "junk e-mail": true, "junk email": true, "spam": true, "垃圾邮件": true, "垃圾箱": true}

type Folder struct {
	BoxID int64
	Name  string
	Label string
	Type  int
}

type Mail struct {
	UID     uint32
	MailID  int64
	Size    int64
	Date    int64
	Seen    bool
	Flagged bool
	Path    string
}

func (m *Mail) flags() string {
	out := []string{}
	if m.Seen {
		out = append(out, `\Seen`)
	}
	if m.Flagged {
		out = append(out, `\Flagged`)
	}
	return strings.Join(out, " ")
}

type Profile struct {
	Name     string
	Path     string
	DBPath   string
	MailRoot string

	mu          sync.Mutex
	folders     []Folder
	mailsCache  map[int64][]*Mail
	rawCache    map[int64][]byte
	rawOrder    []int64
	uidvalidity int64
}

func newProfile(name, path string) *Profile {
	return &Profile{
		Name: name, Path: path,
		DBPath: filepath.Join(path, "messages.db"), MailRoot: filepath.Join(path, "Mail"),
		mailsCache: map[int64][]*Mail{}, rawCache: map[int64][]byte{},
	}
}

func (p *Profile) ok() bool {
	st1, e1 := os.Stat(p.DBPath)
	st2, e2 := os.Stat(p.MailRoot)
	return e1 == nil && !st1.IsDir() && e2 == nil && st2.IsDir()
}

func (p *Profile) openDB() (*sql.DB, error) {
	dsn := "file:" + filepath.ToSlash(p.DBPath) + "?mode=ro&immutable=1"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		db, err = sql.Open("sqlite", "file:"+filepath.ToSlash(p.DBPath)+"?mode=ro")
	}
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, _ = db.Exec(`PRAGMA busy_timeout=5000`)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func (p *Profile) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.folders = nil
	p.mailsCache = map[int64][]*Mail{}
	p.rawCache = map[int64][]byte{}
	p.rawOrder = nil
	p.uidvalidity = 0
}

func (p *Profile) Folders() []Folder {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.folders != nil {
		return p.folders
	}
	type row struct {
		id, pid    int64
		title      string
		serverPath string
		typ        int
		serial     int
	}
	var rows []row
	if db, err := p.openDB(); err == nil {
		r, err := db.Query(`SELECT id, COALESCE(title,''), COALESCE(parentid,0), COALESCE(type,0), COALESCE(serial,0), COALESCE(serverpath,'') FROM boxes`)
		if err == nil {
			for r.Next() {
				var x row
				if r.Scan(&x.id, &x.title, &x.pid, &x.typ, &x.serial, &x.serverPath) == nil {
					rows = append(rows, x)
				}
			}
			r.Close()
		}
		_ = db.Close()
	}
	byParent := map[int64][]row{}
	for _, x := range rows {
		byParent[x.pid] = append(byParent[x.pid], x)
	}
	for k := range byParent {
		sort.SliceStable(byParent[k], func(i, j int) bool {
			a, b := byParent[k][i], byParent[k][j]
			if a.serial != b.serial {
				return a.serial < b.serial
			}
			return a.id < b.id
		})
	}
	var out []Folder
	seen := map[string]bool{}
	var walk func(parent int64, prefix string, depth int)
	walk = func(parent int64, prefix string, depth int) {
		if depth > 6 {
			return
		}
		for _, x := range byParent[parent] {
			name := ""
			if sys, ok := specialTypes[x.typ]; ok {
				name = sys
			} else {
				t := strings.TrimSpace(x.title)
				if t == "" {
					t = "未命名"
				}
				if junkTitles[strings.ToLower(t)] {
					name = "Junk"
				} else {
					name = strings.ReplaceAll(t, "/", "_")
				}
			}
			full := name
			if prefix != "" {
				full = prefix + delim + name
			}
			if seen[strings.ToLower(full)] {
				continue
			}
			seen[strings.ToLower(full)] = true
			rawPath := x.serverPath
			if strings.TrimSpace(rawPath) == "" {
				if sys, ok := specialTypes[x.typ]; ok {
					rawPath = sys
				}
			}
			label := imapclient.FolderDisplayName(rawPath, x.title)
			out = append(out, Folder{BoxID: x.id, Name: full, Label: label, Type: x.typ})
			walk(x.id, full, depth+1)
		}
	}
	walk(0, "", 0)
	p.folders = out
	return out
}

// FolderCounts returns message counts per box without listing/statting every mail file.
func (p *Profile) FolderCounts() map[int64]int {
	out := map[int64]int{}
	db, err := p.openDB()
	if err != nil {
		return out
	}
	defer db.Close()
	rows, err := db.Query(`SELECT mail_folderid, COUNT(*) FROM mail_box_info WHERE mail_folderid IS NOT NULL GROUP BY mail_folderid`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id sql.NullInt64
		var n int
		if rows.Scan(&id, &n) == nil && id.Valid {
			out[id.Int64] = n
		}
	}
	return out
}

func (p *Profile) FindFolder(name string) *Folder {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	folders := p.Folders()
	for i := range folders {
		if strings.EqualFold(folders[i].Name, name) {
			return &folders[i]
		}
	}
	want := imaputf7.Decode(name)
	for i := range folders {
		if strings.EqualFold(folders[i].Name, want) {
			return &folders[i]
		}
	}
	return nil
}

func (p *Profile) UIDValidity() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.uidvalidity != 0 {
		return p.uidvalidity
	}
	stamp := time.Now().Unix()
	if st, err := os.Stat(p.DBPath); err == nil {
		stamp = st.ModTime().Unix()
	}
	v := stamp % 4294967295
	if v < 1 {
		v = 1
	}
	p.uidvalidity = v
	return v
}

func mailPath(mailRoot string, mailID int64) string {
	return filepath.Join(mailRoot, strconv.FormatInt((mailID>>5)&31, 10), strconv.FormatInt(mailID&31, 10), strconv.FormatInt(mailID, 10)+".mail")
}

func (p *Profile) Mails(boxID int64) []*Mail {
	p.mu.Lock()
	defer p.mu.Unlock()
	if cached, ok := p.mailsCache[boxID]; ok {
		return cached
	}
	var out []*Mail
	db, err := p.openDB()
	if err == nil {
		rows, qerr := db.Query(`SELECT b.rowid, b.mail_id, COALESCE(m.size,0), COALESCE(m.date,0), COALESCE(m.readstat,0), COALESCE(m.star,0)
			FROM mail_box_info b LEFT JOIN mailinfo m ON m.mailid = b.mail_id
			WHERE b.mail_folderid = ? ORDER BY b.rowid`, boxID)
		if qerr == nil {
			type rec struct {
				mailID         int64
				size, date     int64
				readstat, star int
			}
			var recs []rec
			for rows.Next() {
				var rid sql.NullInt64
				var r rec
				var mid sql.NullInt64
				if rows.Scan(&rid, &mid, &r.size, &r.date, &r.readstat, &r.star) == nil && mid.Valid {
					r.mailID = mid.Int64
					recs = append(recs, r)
				}
			}
			rows.Close()
			var seq uint32
			for _, r := range recs {
				path := mailPath(p.MailRoot, r.mailID)
				st, serr := os.Stat(path)
				if serr != nil || st.IsDir() {
					continue
				}
				if r.size <= 0 {
					r.size = st.Size()
				}
				seq++
				out = append(out, &Mail{
					UID: seq, MailID: r.mailID, Size: r.size, Date: r.date,
					Seen: r.readstat != 0, Flagged: r.star != 0, Path: path,
				})
			}
		}
		_ = db.Close()
	}
	p.mailsCache[boxID] = out
	return out
}

func (p *Profile) Raw(m *Mail) []byte {
	p.mu.Lock()
	if data, ok := p.rawCache[m.MailID]; ok {
		for i, id := range p.rawOrder {
			if id == m.MailID {
				p.rawOrder = append(p.rawOrder[:i], p.rawOrder[i+1:]...)
				break
			}
		}
		p.rawOrder = append(p.rawOrder, m.MailID)
		p.mu.Unlock()
		return data
	}
	p.mu.Unlock()
	data, err := os.ReadFile(m.Path)
	if err != nil {
		data = nil
	}
	p.mu.Lock()
	p.rawCache[m.MailID] = data
	p.rawOrder = append(p.rawOrder, m.MailID)
	for len(p.rawOrder) > 6 {
		old := p.rawOrder[0]
		p.rawOrder = p.rawOrder[1:]
		delete(p.rawCache, old)
	}
	p.mu.Unlock()
	return data
}

type Stats struct {
	Logins  int   `json:"logins"`
	Fetched int   `json:"fetched"`
	Bytes   int64 `json:"bytes"`
	Errors  int   `json:"errors"`
}

type accountView struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Folders    int    `json:"folders"`
	Mails      int    `json:"mails"`
	Exists     bool   `json:"exists"`
	FolderList []struct {
		Name  string `json:"name"`
		Mails int    `json:"mails"`
	} `json:"folder_list"`
}

type Service struct {
	getBackupDir func() string

	mu        sync.Mutex
	listener  net.Listener
	running   bool
	port      int
	password  string
	startedAt time.Time
	logs      []string
	clients   int
	stats     Stats
	profiles  map[string]*Profile
	cacheAt   time.Time
	conns     map[net.Conn]bool

	lastSelectLog     map[string]time.Time
	loginActive       map[string]int
	accountExists     func(string) bool
	lastIngest        any
	accountViewsCache []accountView
	accountViewsAt    time.Time

	// Emit notifies the HTTP/SSE layer about new log lines.
	Emit func(event string)
}

func NewService(getBackupDir func() string) *Service {
	return &Service{
		getBackupDir: getBackupDir, password: defaultPass,
		profiles: map[string]*Profile{}, conns: map[net.Conn]bool{},
		lastSelectLog: map[string]time.Time{}, loginActive: map[string]int{},
	}
}

func (s *Service) emit() {
	if s.Emit != nil {
		s.Emit("push-log")
	}
}

func (s *Service) log(text, client string) {
	line := time.Now().Format("15:04:05") + " "
	if client != "" {
		line += "[" + client + "] "
	}
	line += text
	s.mu.Lock()
	s.logs = append(s.logs, line)
	if len(s.logs) > maxLogLines {
		s.logs = s.logs[len(s.logs)-maxLogLines:]
	}
	s.mu.Unlock()
	s.emit()
}

// logSelect logs one folder selection per account/folder/count within a short burst.
// Foxmail opens additional IMAP connections for non-empty folders and issues duplicate SELECTs;
// empty folders usually trigger only the main connection, which is why they appeared once.
func (s *Service) logSelect(profileName, folderName, label string, count int, client string) {
	key := strings.ToLower(strings.TrimSpace(profileName)) + "\x00" + folderName + "\x00" + strconv.Itoa(count)
	now := time.Now()
	s.mu.Lock()
	if s.lastSelectLog == nil {
		s.lastSelectLog = map[string]time.Time{}
	}
	if last, ok := s.lastSelectLog[key]; ok && now.Sub(last) < selectLogDedupeWindow {
		s.mu.Unlock()
		return
	}
	s.lastSelectLog[key] = now
	if len(s.lastSelectLog) > 512 {
		for k, at := range s.lastSelectLog {
			if now.Sub(at) >= selectLogDedupeWindow {
				delete(s.lastSelectLog, k)
			}
		}
	}
	s.mu.Unlock()
	if label == "" {
		label = folderName
	}
	s.log(fmt.Sprintf("%s：选中 %s（%d 封）", profileName, label, count), client)
}

func (s *Service) releaseLogin(profileName string) {
	s.mu.Lock()
	if s.loginActive != nil {
		if n := s.loginActive[profileName]; n <= 1 {
			delete(s.loginActive, profileName)
		} else {
			s.loginActive[profileName] = n - 1
		}
	}
	s.mu.Unlock()
}

func (s *Service) addStats(logins, fetched int, bytes int64, errs int) {
	s.mu.Lock()
	s.stats.Logins += logins
	s.stats.Fetched += fetched
	s.stats.Bytes += bytes
	s.stats.Errors += errs
	s.mu.Unlock()
}

func (s *Service) refresh(force bool) map[string]*Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !force && now.Sub(s.cacheAt) < 3*time.Second {
		return s.profiles
	}
	s.cacheAt = now
	root := ""
	if s.getBackupDir != nil {
		root = s.getBackupDir()
	}
	found := map[string]*Profile{}
	if root != "" {
		if entries, err := os.ReadDir(root); err == nil {
			for _, e := range entries {
				name := e.Name()
				if !e.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~") {
					continue
				}
				p := newProfile(name, filepath.Join(root, name))
				if p.ok() {
					found[strings.ToLower(name)] = p
				}
			}
		}
	}
	for k, p := range s.profiles {
		if _, ok := found[k]; !ok {
			p.Close()
		}
	}
	s.profiles = found
	return s.profiles
}

func (s *Service) findProfile(username string) *Profile {
	key := strings.ToLower(strings.TrimRight(strings.TrimSpace(username), "/"))
	if key == "" {
		return nil
	}
	if p := lookupProfile(s.refresh(false), key); p != nil {
		return p
	}
	return lookupProfile(s.refresh(true), key)
}

func lookupProfile(items map[string]*Profile, key string) *Profile {
	if p, ok := items[key]; ok {
		return p
	}
	for _, p := range items {
		if strings.EqualFold(foxmailenv.WindowsImapLoginEmail(p.Name), key) {
			return p
		}
	}
	local := key
	if i := strings.IndexByte(key, '@'); i > 0 {
		local = key[:i]
	}
	for k, p := range items {
		kl := k
		if i := strings.IndexByte(k, '@'); i > 0 {
			kl = k[:i]
		}
		if kl == local {
			return p
		}
	}
	return nil
}

// Start begins listening on 127.0.0.1:port.
func (s *Service) Start(port int, password string) (int, error) {
	s.mu.Lock()
	if s.running {
		p := s.port
		s.mu.Unlock()
		return p, nil
	}
	s.mu.Unlock()
	if port <= 0 {
		port = defaultPort
	}
	if strings.TrimSpace(password) != "" {
		s.mu.Lock()
		s.password = password
		s.mu.Unlock()
	}
	if len(s.refresh(true)) == 0 {
		return 0, errors.New("备份库里还没有可灌入的账号（要有 messages.db 和 Mail 目录）")
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return 0, fmt.Errorf("监听 127.0.0.1:%d 失败（可能被占用，换一个端口再试）：%w", port, err)
	}
	s.mu.Lock()
	s.listener = ln
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.running = true
	s.startedAt = time.Now()
	s.stats = Stats{}
	s.clients = 0
	s.logs = nil
	s.accountViewsCache = nil
	s.accountViewsAt = time.Time{}
	s.lastSelectLog = map[string]time.Time{}
	s.loginActive = map[string]int{}
	s.mu.Unlock()
	s.log(fmt.Sprintf("服务已启动，监听 127.0.0.1:%d，可用账号 %d 个", s.port, len(s.refresh(true))), "")
	go s.acceptLoop(ln)
	return s.port, nil
}

func (s *Service) Stop() error {
	s.mu.Lock()
	ln := s.listener
	s.listener = nil
	s.running = false
	for c := range s.conns {
		_ = c.Close()
	}
	s.conns = map[net.Conn]bool{}
	profiles := s.profiles
	s.profiles = map[string]*Profile{}
	s.cacheAt = time.Time{}
	s.clients = 0
	s.port = 0
	s.accountViewsCache = nil
	s.accountViewsAt = time.Time{}
	s.lastSelectLog = map[string]time.Time{}
	s.loginActive = map[string]int{}
	s.mu.Unlock()
	for _, p := range profiles {
		p.Close()
	}
	if ln != nil {
		_ = ln.Close()
		s.log("服务已停止", "")
	}
	return nil
}

func (s *Service) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if !s.running {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = true
		s.clients++
		s.mu.Unlock()
		go s.handleConn(conn)
	}
}

func (s *Service) accountViews() []accountView {
	s.mu.Lock()
	if s.accountViewsCache != nil && time.Since(s.accountViewsAt) < 5*time.Second {
		views := append([]accountView(nil), s.accountViewsCache...)
		s.mu.Unlock()
		return views
	}
	s.mu.Unlock()
	profiles := s.refresh(false)
	names := make([]string, 0, len(profiles))
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	sort.SliceStable(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	views := make([]accountView, 0, len(names))
	for _, n := range names {
		p := profiles[strings.ToLower(n)]
		folders := p.Folders()
		counts := p.FolderCounts()
		total := 0
		av := accountView{Name: p.Name, Path: p.Path, Folders: len(folders)}
		for _, f := range folders {
			cnt := counts[f.BoxID]
			total += cnt
			if len(av.FolderList) < 40 {
				label := f.Label
				if label == "" {
					label = f.Name
				}
				av.FolderList = append(av.FolderList, struct {
					Name  string `json:"name"`
					Mails int    `json:"mails"`
				}{Name: label, Mails: cnt})
			}
		}
		av.Mails = total
		views = append(views, av)
	}
	s.mu.Lock()
	s.accountViewsCache = views
	s.accountViewsAt = time.Now()
	s.mu.Unlock()
	return views
}

func (s *Service) State() map[string]any {
	s.mu.Lock()
	running := s.running
	port := s.port
	pw := s.password
	uptime := 0
	if running {
		uptime = int(time.Since(s.startedAt).Seconds())
	}
	clients := s.clients
	stats := s.stats
	logs := append([]string{}, s.logs...)
	accountExists := s.accountExists
	lastIngest := s.lastIngest
	s.mu.Unlock()
	baseViews := s.accountViews()
	accounts := make([]accountView, 0, len(baseViews))
	for _, base := range baseViews {
		av := base
		av.Exists = accountExists != nil && accountExists(base.Name)
		accounts = append(accounts, av)
	}
	return map[string]any{
		"running": running, "port": port, "password": pw, "host": "127.0.0.1",
		"uptime": uptime, "clients": clients, "stats": stats, "accounts": accounts, "log": logs, "ssl": false,
		"last_ingest": lastIngest,
	}
}

func (s *Service) LogLines(limit int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > len(s.logs) {
		limit = len(s.logs)
	}
	return append([]string{}, s.logs[len(s.logs)-limit:]...)
}

// InvalidateProfiles clears cached profile and account view timestamps so the next lookup rescans the backup dir.
func (s *Service) InvalidateProfiles() {
	s.mu.Lock()
	s.cacheAt = time.Time{}
	s.accountViewsCache = nil
	s.accountViewsAt = time.Time{}
	s.mu.Unlock()
}

// IsRunning reports whether the read-only IMAP listener is active without scanning profiles.
func (s *Service) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Status returns the current listener state for handlers that need to reuse or start the service.
func (s *Service) Status() (running bool, port int, password string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, s.port, s.password
}

// AddLog appends a message to the push service log ring.
func (s *Service) AddLog(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	s.log(text, "")
}

// SetAccountExists installs the callback used to report accounts already present in Foxmail.
func (s *Service) SetAccountExists(fn func(string) bool) {
	s.mu.Lock()
	s.accountExists = fn
	s.mu.Unlock()
}

// SetLastIngestReport stores the latest successful batch ingest report in process memory.
func (s *Service) SetLastIngestReport(report any) {
	s.mu.Lock()
	s.lastIngest = report
	s.mu.Unlock()
}

type connState struct {
	svc      *Service
	conn     net.Conn
	r        *bufio.Reader
	w        *bufio.Writer
	peer     string
	authed   bool
	profile  *Profile
	mailbox  *Folder
	msgs     []*Mail
	readOnly bool
	closed   bool
	// lastSelectKey suppresses duplicate SELECT logs for the same folder on one connection.
	lastSelectKey string
}

func (c *connState) write(s string) error {
	_, err := c.w.WriteString(s)
	return err
}

func (c *connState) writeln(s string) error {
	_, err := c.w.WriteString(s + "\r\n")
	return err
}

func (c *connState) flush() { _ = c.w.Flush() }

func (s *Service) handleConn(conn net.Conn) {
	peer := conn.RemoteAddr().String()
	c := &connState{
		svc: s, conn: conn, peer: peer,
		r: bufio.NewReaderSize(conn, 64*1024), w: bufio.NewWriterSize(conn, 64*1024),
	}
	defer func() {
		if c.profile != nil {
			s.releaseLogin(c.profile.Name)
		}
		s.mu.Lock()
		delete(s.conns, conn)
		if s.clients > 0 {
			s.clients--
		}
		s.mu.Unlock()
		_ = conn.Close()
	}()
	_ = c.write("* OK [CAPABILITY " + capabilityStr + "] foxmail-archive ready\r\n")
	c.flush()
	for !c.closed {
		_ = conn.SetReadDeadline(time.Now().Add(35 * time.Minute))
		line, err := c.r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		// Handle client literals: read {n}\r\n blocks before tokenizing.
		line, err = c.expandLiterals(line)
		if err != nil {
			return
		}
		toks := tokenize(line)
		if len(toks) < 2 {
			continue
		}
		tag := toks[0].val
		cmd := strings.ToUpper(toks[1].val)
		args := toks[2:]
		c.dispatch(tag, cmd, args)
		c.flush()
	}
}

// expandLiterals reads {n} literal blocks from the client and substitutes them as quoted atoms.
func (c *connState) expandLiterals(line string) (string, error) {
	for {
		trimmed := strings.TrimRight(line, " \t")
		if !strings.HasSuffix(trimmed, "}") {
			return line, nil
		}
		i := strings.LastIndexByte(trimmed, '{')
		if i < 0 {
			return line, nil
		}
		num := trimmed[i+1 : len(trimmed)-1]
		plus := strings.HasSuffix(num, "+")
		num = strings.TrimSuffix(num, "+")
		n, err := strconv.Atoi(num)
		if err != nil || n < 0 || n > 64*1024*1024 {
			return line, nil
		}
		if !plus {
			_ = c.write("+ Ready for literal data\r\n")
			c.flush()
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(c.r, buf); err != nil {
			return "", err
		}
		rest, err := c.r.ReadString('\n')
		if err != nil {
			return "", err
		}
		line = trimmed[:i] + `"` + strings.ReplaceAll(strings.ReplaceAll(string(buf), `\`, `\\`), `"`, `\"`) + `"` + strings.TrimRight(rest, "\r\n")
	}
}

func (c *connState) dispatch(tag, cmd string, args []token) {
	switch cmd {
	case "CAPABILITY":
		_ = c.write("* CAPABILITY " + capabilityStr + "\r\n")
		_ = c.writeln(tag + " OK CAPABILITY completed")
	case "NOOP":
		_ = c.writeln(tag + " OK NOOP completed")
	case "LOGOUT":
		_ = c.writeln("* BYE foxmail-archive logging out")
		_ = c.writeln(tag + " OK LOGOUT completed")
		c.closed = true
	case "ID":
		_ = c.writeln(fmt.Sprintf(`* ID ("name" "foxmail-archive" "version" "%s")`, qstr(buildinfo.Version)))
		_ = c.writeln(tag + " OK ID completed")
	case "NAMESPACE":
		_ = c.writeln(`* NAMESPACE (("" "/")) NIL NIL`)
		_ = c.writeln(tag + " OK NAMESPACE completed")
	case "STARTTLS":
		_ = c.writeln(tag + " NO STARTTLS not supported")
	case "LOGIN":
		if len(args) < 2 {
			_ = c.writeln(tag + " BAD LOGIN missing arguments")
			return
		}
		c.doLogin(tag, args[0].val, args[1].val)
	case "AUTHENTICATE":
		c.cmdAuthenticate(tag, args)
	case "LIST", "LSUB", "XLIST":
		c.cmdList(tag, cmd, args)
	case "STATUS":
		c.cmdStatus(tag, args)
	case "SELECT":
		c.cmdSelect(tag, args, false)
	case "EXAMINE":
		c.cmdSelect(tag, args, true)
	case "CREATE", "DELETE", "APPEND", "COPY", "SUBSCRIBE", "UNSUBSCRIBE":
		_ = c.writeln(tag + " NO read-only archive server")
	case "CLOSE", "UNSELECT":
		c.mailbox = nil
		c.msgs = nil
		c.lastSelectKey = ""
		_ = c.writeln(tag + " OK " + cmd + " completed")
	case "CHECK", "EXPUNGE":
		_ = c.writeln(tag + " OK " + cmd + " completed")
	case "STORE":
		_ = c.writeln(tag + " OK STORE completed (read-only)")
	case "IDLE":
		c.cmdIdle(tag)
	case "SEARCH":
		c.cmdSearch(tag, args, false, "")
	case "UID":
		if len(args) < 1 {
			_ = c.writeln(tag + " BAD UID missing subcommand")
			return
		}
		sub := strings.ToUpper(args[0].val)
		rest := args[1:]
		switch sub {
		case "SEARCH":
			c.cmdSearch(tag, rest, true, "UID ")
		case "FETCH":
			c.cmdFetch(tag, rest, true)
		case "STORE":
			_ = c.writeln(tag + " OK STORE completed (read-only)")
		case "COPY":
			_ = c.writeln(tag + " NO read-only archive server")
		default:
			_ = c.writeln(tag + " BAD unknown UID subcommand")
		}
	case "FETCH":
		c.cmdFetch(tag, args, false)
	default:
		_ = c.writeln(tag + " BAD unknown command " + cmd)
	}
}

func (c *connState) needAuth(tag string) bool {
	if !c.authed || c.profile == nil {
		_ = c.writeln(tag + " NO please login first")
		return false
	}
	return true
}

func (c *connState) doLogin(tag, user, pass string) {
	p := c.svc.findProfile(user)
	c.svc.mu.Lock()
	want := c.svc.password
	c.svc.mu.Unlock()
	if p == nil || pass != want {
		c.svc.addStats(0, 0, 0, 1)
		c.svc.log(user+"：登录失败", c.peer)
		_ = c.writeln(tag + " NO [AUTHENTICATIONFAILED] login failed")
		return
	}
	c.authed = true
	c.profile = p
	c.mailbox = nil
	c.msgs = nil
	c.svc.mu.Lock()
	if c.svc.loginActive == nil {
		c.svc.loginActive = map[string]int{}
	}
	firstLogin := c.svc.loginActive[p.Name] == 0
	c.svc.loginActive[p.Name]++
	c.svc.mu.Unlock()
	c.svc.addStats(1, 0, 0, 0)
	if firstLogin {
		c.svc.log(p.Name+"：登录成功", c.peer)
	}
	_ = c.writeln(tag + " OK [CAPABILITY " + capabilityStr + "] LOGIN completed")
}

func (c *connState) cmdAuthenticate(tag string, args []token) {
	if len(args) < 1 {
		_ = c.writeln(tag + " BAD AUTHENTICATE missing mechanism")
		return
	}
	mech := strings.ToUpper(args[0].val)
	readB64 := func() (string, bool) {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return "", false
		}
		line = strings.TrimSpace(line)
		if strings.EqualFold(line, "*") {
			return "", false
		}
		b, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
	switch mech {
	case "PLAIN":
		payload := ""
		if len(args) > 1 && !args[1].list {
			payload = args[1].val
			if payload == "=" {
				payload = ""
			}
		} else {
			_ = c.write("+ \r\n")
			c.flush()
			line, err := c.r.ReadString('\n')
			if err != nil {
				return
			}
			raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(line))
			if derr != nil {
				_ = c.writeln(tag + " BAD invalid base64")
				return
			}
			payload = string(raw)
		}
		parts := strings.Split(payload, "\x00")
		if len(parts) < 3 {
			_ = c.writeln(tag + " BAD invalid PLAIN payload")
			return
		}
		c.doLogin(tag, parts[1], parts[2])
	case "LOGIN":
		_ = c.write("+ VXNlcm5hbWU6\r\n")
		c.flush()
		user, ok := readB64()
		if !ok {
			_ = c.writeln(tag + " BAD authentication cancelled")
			return
		}
		_ = c.write("+ UGFzc3dvcmQ6\r\n")
		c.flush()
		pass, ok := readB64()
		if !ok {
			_ = c.writeln(tag + " BAD authentication cancelled")
			return
		}
		c.doLogin(tag, user, pass)
	default:
		_ = c.writeln(tag + " NO unsupported authentication mechanism")
	}
}

func qstr(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return `"` + s + `"`
}

func qname(name string) string { return qstr(imaputf7.Encode(name)) }

func (c *connState) cmdList(tag, cmd string, args []token) {
	if !c.needAuth(tag) {
		return
	}
	pattern := "*"
	if len(args) > 1 {
		pattern = args[1].val
	}
	if strings.TrimSpace(pattern) == "" || pattern == `""` {
		_ = c.writeln(`* LIST (\Noselect) "/" ""`)
		_ = c.writeln(tag + " OK LIST completed")
		return
	}
	folders := c.profile.Folders()
	for i, f := range folders {
		hasChildren := false
		for j, o := range folders {
			if i != j && strings.HasPrefix(strings.ToLower(o.Name), strings.ToLower(f.Name)+delim) {
				hasChildren = true
				break
			}
		}
		flags := []string{`\HasNoChildren`}
		if hasChildren {
			flags = []string{`\HasChildren`}
		}
		low := strings.ToLower(f.Name)
		switch {
		case low == "inbox":
		case strings.HasPrefix(low, "sent"):
			flags = append(flags, `\Sent`)
		case strings.HasPrefix(low, "draft"):
			flags = append(flags, `\Drafts`)
		case strings.HasPrefix(low, "deleted") || low == "trash":
			flags = append(flags, `\Trash`)
		case low == "junk":
			flags = append(flags, `\Junk`)
		}
		_ = c.writeln("* LIST (" + strings.Join(flags, " ") + `) "/" ` + qname(f.Name))
	}
	_ = c.writeln(tag + " OK LIST completed")
}

func (c *connState) cmdStatus(tag string, args []token) {
	if !c.needAuth(tag) {
		return
	}
	if len(args) < 1 {
		_ = c.writeln(tag + " BAD STATUS missing mailbox")
		return
	}
	folder := c.profile.FindFolder(args[0].val)
	if folder == nil {
		_ = c.writeln(tag + " NO no such folder")
		return
	}
	msgs := c.profile.Mails(folder.BoxID)
	wanted := []string{"MESSAGES", "UIDNEXT", "UIDVALIDITY", "UNSEEN"}
	if len(args) > 1 {
		inner := args[1].val
		fields := strings.Fields(strings.ToUpper(inner))
		if len(fields) > 0 {
			wanted = fields
		}
	}
	var pairs []string
	uidnext := uint32(1)
	if len(msgs) > 0 {
		maxUID := uint32(0)
		for _, m := range msgs {
			if m.UID > maxUID {
				maxUID = m.UID
			}
		}
		uidnext = maxUID + 1
	}
	unseen := 0
	for _, m := range msgs {
		if !m.Seen {
			unseen++
		}
	}
	for _, item := range wanted {
		switch item {
		case "MESSAGES":
			pairs = append(pairs, fmt.Sprintf("MESSAGES %d", len(msgs)))
		case "UIDNEXT":
			pairs = append(pairs, fmt.Sprintf("UIDNEXT %d", uidnext))
		case "UIDVALIDITY":
			pairs = append(pairs, fmt.Sprintf("UIDVALIDITY %d", c.profile.UIDValidity()))
		case "UNSEEN":
			pairs = append(pairs, fmt.Sprintf("UNSEEN %d", unseen))
		case "RECENT":
			pairs = append(pairs, "RECENT 0")
		}
	}
	_ = c.writeln("* STATUS " + qname(folder.Name) + " (" + strings.Join(pairs, " ") + ")")
	_ = c.writeln(tag + " OK STATUS completed")
}

func (c *connState) cmdSelect(tag string, args []token, examine bool) {
	if !c.needAuth(tag) {
		return
	}
	if len(args) < 1 {
		_ = c.writeln(tag + " BAD SELECT missing mailbox")
		return
	}
	folder := c.profile.FindFolder(args[0].val)
	if folder == nil {
		_ = c.writeln(tag + " NO [NONEXISTENT] no such folder")
		return
	}
	c.mailbox = folder
	c.msgs = c.profile.Mails(folder.BoxID)
	c.readOnly = examine
	msgs := c.msgs
	unseen := 0
	firstUnseen := 0
	uidnext := uint32(1)
	maxUID := uint32(0)
	for i, m := range msgs {
		if !m.Seen {
			unseen++
			if firstUnseen == 0 {
				firstUnseen = i + 1
			}
		}
		if m.UID > maxUID {
			maxUID = m.UID
		}
	}
	if maxUID > 0 {
		uidnext = maxUID + 1
	}
	_ = c.writeln(`* FLAGS (\Answered \Flagged \Deleted \Seen \Draft)`)
	_ = c.writeln(fmt.Sprintf("* %d EXISTS", len(msgs)))
	_ = c.writeln("* 0 RECENT")
	if unseen > 0 {
		_ = c.writeln(fmt.Sprintf("* OK [UNSEEN %d] first unseen message", firstUnseen))
	}
	_ = c.writeln(fmt.Sprintf("* OK [UIDVALIDITY %d] UID validity", c.profile.UIDValidity()))
	_ = c.writeln(fmt.Sprintf("* OK [UIDNEXT %d] next UID", uidnext))
	_ = c.writeln(`* OK [PERMANENTFLAGS ()] read-only`)
	mode := "READ-WRITE"
	cmdName := "SELECT"
	if examine {
		mode = "READ-ONLY"
		cmdName = "EXAMINE"
	}
	_ = c.writeln(tag + " OK [" + mode + "] " + cmdName + " completed")
	logKey := folder.Name + "\x00" + strconv.Itoa(len(msgs))
	if c.lastSelectKey != logKey {
		label := folder.Label
		if label == "" {
			label = folder.Name
		}
		c.svc.logSelect(c.profile.Name, folder.Name, label, len(msgs), c.peer)
		c.lastSelectKey = logKey
	}
}

func (c *connState) cmdIdle(tag string) {
	if !c.needAuth(tag) {
		return
	}
	_ = c.write("+ idling\r\n")
	c.flush()
	for {
		_ = c.conn.SetReadDeadline(time.Now().Add(30 * time.Minute))
		line, err := c.r.ReadString('\n')
		if err != nil {
			c.closed = true
			return
		}
		if strings.EqualFold(strings.TrimSpace(line), "DONE") {
			break
		}
	}
	_ = c.writeln(tag + " OK IDLE terminated")
}

func (c *connState) cmdSearch(tag string, args []token, uidMode bool, prefix string) {
	if !c.needAuth(tag) {
		return
	}
	if c.mailbox == nil {
		_ = c.writeln(tag + " NO select a mailbox first")
		return
	}
	var hits []string
	for i, m := range c.msgs {
		if matchSearch(c.profile, m, args) {
			if uidMode {
				hits = append(hits, strconv.FormatUint(uint64(m.UID), 10))
			} else {
				hits = append(hits, strconv.Itoa(i+1))
			}
		}
	}
	if len(hits) > 0 {
		_ = c.writeln("* SEARCH " + strings.Join(hits, " "))
	} else {
		_ = c.writeln("* SEARCH")
	}
	_ = c.writeln(tag + " OK SEARCH completed")
}

func matchSearch(p *Profile, m *Mail, args []token) bool {
	// Flatten tokens (strip list wrapper) enough for the common Foxmail search criteria.
	var toks []string
	var flatten func(ts []token)
	flatten = func(ts []token) {
		for _, t := range ts {
			if t.list {
				flatten(tokenize(t.val))
			} else {
				toks = append(toks, t.val)
			}
		}
	}
	flatten(args)
	match := true
	needHeader := false
	for i := 0; i < len(toks); i++ {
		up := strings.ToUpper(toks[i])
		switch up {
		case "ALL", "CHARSET", "UTF-8":
			if up == "CHARSET" {
				i++
			}
		case "SEEN":
			if !m.Seen {
				match = false
			}
		case "UNSEEN":
			if m.Seen {
				match = false
			}
		case "FLAGGED":
			if !m.Flagged {
				match = false
			}
		case "UNFLAGGED":
			if m.Flagged {
				match = false
			}
		case "ANSWERED", "UNANSWERED", "DELETED", "UNDELETED", "DRAFT", "UNDRAFT", "NEW", "OLD", "RECENT":
			// flags not tracked beyond Seen/Flagged
		case "FROM", "TO", "SUBJECT":
			if i+1 < len(toks) {
				i++
				needHeader = true
				if !matchHeader(p, m, up, toks[i]) {
					match = false
				}
			}
		case "SINCE", "BEFORE", "ON", "SENTSINCE", "SENTBEFORE", "SENTON":
			if i+1 < len(toks) {
				i++
				tm, err := time.Parse("02-Jan-2006", toks[i])
				if err == nil {
					mt := time.Unix(m.Date, 0)
					d := time.Date(mt.Year(), mt.Month(), mt.Day(), 0, 0, 0, 0, time.Local)
					switch up {
					case "SINCE", "SENTSINCE":
						if d.Before(tm) {
							match = false
						}
					case "BEFORE", "SENTBEFORE":
						if !d.Before(tm) {
							match = false
						}
					case "ON", "SENTON":
						if !d.Equal(tm) {
							match = false
						}
					}
				}
			}
		case "NOT":
			// limited: NOT SEEN / NOT FLAGGED
			if i+1 < len(toks) {
				i++
				nx := strings.ToUpper(toks[i])
				if nx == "SEEN" && m.Seen {
					match = false
				}
				if nx == "FLAGGED" && m.Flagged {
					match = false
				}
			}
		case "UID":
			if i+1 < len(toks) {
				i++
				if !uidSetMatch(toks[i], m.UID, true) {
					match = false
				}
			}
		case "OR":
			// not fully supported
		default:
			if isNumberSet(toks[i]) {
				if !uidSetMatch(toks[i], m.UID, true) {
					match = false
				}
			}
		}
	}
	_ = needHeader
	return match
}

func isNumberSet(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != ',' && r != ':' && r != '*' {
			return false
		}
	}
	return true
}

func matchHeader(p *Profile, m *Mail, field, value string) bool {
	raw := p.Raw(m)
	h := mailparse.ReadHeader(raw)
	var hv string
	switch field {
	case "FROM":
		hv = mailparse.FormatAddressList(h.Get("From"))
	case "TO":
		hv = mailparse.FormatAddressList(h.Get("To"))
	case "SUBJECT":
		hv = mailparse.DecodeHeader(h.Get("Subject"))
	}
	return strings.Contains(strings.ToLower(hv), strings.ToLower(value))
}

func uidSetMatch(set string, uid uint32, uidMode bool) bool {
	u := int64(uid)
	max := int64(1<<32 - 1)
	for _, part := range strings.Split(set, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi := part, part
		if i := strings.IndexByte(part, ':'); i >= 0 {
			lo = part[:i]
			hi = part[i+1:]
		}
		var l, h int64
		if lo == "*" {
			l = max
		} else {
			l, _ = strconv.ParseInt(lo, 10, 64)
		}
		if hi == "*" {
			h = max
		} else {
			h, _ = strconv.ParseInt(hi, 10, 64)
		}
		if l > h {
			if strings.Contains(part, ":") && (lo == "*" || hi == "*") {
				// In IMAP, 100:* means from 100 to max; *:100 is unusual, treat as reversed bounds.
				l, h = h, l
			} else {
				l, h = h, l
			}
		}
		if u >= l && u <= h {
			return true
		}
	}
	return false
}

var _ = tls.VersionTLS12
