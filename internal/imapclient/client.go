// Package imapclient is a small read-only IMAP client tailored to the legacy tool's
// fetch pattern: LIST, SELECT (read-only), UID SEARCH ALL, UID FETCH sizes/dates and
// UID FETCH BODY.PEEK[] in batches.
package imapclient

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"foxmail-archive/internal/imaputf7"
	"foxmail-archive/internal/logx"
)

type Mailbox struct {
	Raw       string   `json:"raw"`
	Display   string   `json:"display"`
	Delimiter string   `json:"delimiter"`
	Flags     []string `json:"flags"`
}

func (m Mailbox) NoSelect() bool {
	for _, f := range m.Flags {
		if strings.EqualFold(f, `\Noselect`) {
			return true
		}
	}
	return false
}

type SizeInfo struct {
	Size         int64
	InternalDate string
	UID          uint32
}

type Client struct {
	host    string
	port    int
	timeout time.Duration
	conn    net.Conn
	r       *bufio.Reader
	w       *bufio.Writer
	mu      sync.Mutex
	tag     int
	logger  *logx.Logger
}

// Dial connects over implicit TLS (port 993 by convention).
func Dial(host string, port int, timeout time.Duration) (*Client, error) {
	return DialWithTLSConfig(host, port, timeout, nil)
}

// TLSConfigHook lets tests supply a TLS config. It must stay nil in production.
var TLSConfigHook func() *tls.Config

// DialWithTLSConfig is Dial with an optional TLS config override (used by tests).
func DialWithTLSConfig(host string, port int, timeout time.Duration, cfg *tls.Config) (*Client, error) {
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	d := &net.Dialer{Timeout: 30 * time.Second}
	if cfg == nil && TLSConfigHook != nil {
		cfg = TLSConfigHook()
	}
	var tlsCfg *tls.Config
	if cfg != nil {
		tlsCfg = cfg.Clone()
		if tlsCfg.ServerName == "" {
			tlsCfg.ServerName = host
		}
		if tlsCfg.MinVersion == 0 {
			tlsCfg.MinVersion = tls.VersionTLS12
		}
	} else {
		tlsCfg = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	}
	tlsConn, err := tls.DialWithDialer(d, "tcp", addr, tlsCfg)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败：%w", addr, err)
	}
	c := &Client{
		host: host, port: port, timeout: timeout,
		conn: tlsConn, r: bufio.NewReaderSize(tlsConn, 64*1024), w: bufio.NewWriterSize(tlsConn, 16*1024),
	}
	_ = tlsConn.SetReadDeadline(time.Now().Add(30 * time.Second))
	line, err := c.r.ReadString('\n')
	if err != nil {
		tlsConn.Close()
		return nil, fmt.Errorf("读取 IMAP 欢迎信息失败：%w", err)
	}
	upper := strings.ToUpper(strings.TrimSpace(line))
	if !strings.HasPrefix(upper, "* OK") && !strings.HasPrefix(upper, "* PREAUTH") {
		tlsConn.Close()
		return nil, fmt.Errorf("IMAP 服务器拒绝连接：%s", strings.TrimSpace(line))
	}
	return c, nil
}

func (c *Client) SetLogger(l *logx.Logger) { c.logger = l }

func (c *Client) Close() {
	if c == nil || c.conn == nil {
		return
	}
	_ = c.conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = fmt.Fprintf(c.w, "a999 LOGOUT\r\n")
	_ = c.w.Flush()
	_ = c.conn.Close()
}

type Entry struct {
	Text     string
	Literals [][]byte
}

func trailingLiteral(trimmed string) (int, bool) {
	if !strings.HasSuffix(trimmed, "}") {
		return 0, false
	}
	i := strings.LastIndexByte(trimmed, '{')
	if i < 0 || i+1 >= len(trimmed)-1 {
		return 0, false
	}
	num := trimmed[i+1 : len(trimmed)-1]
	if strings.HasSuffix(num, "+") {
		num = strings.TrimSuffix(num, "+")
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 || n > 512*1024*1024 {
		return 0, false
	}
	return n, true
}

func (c *Client) readEntry(deadline time.Time) (*Entry, error) {
	_ = c.conn.SetReadDeadline(deadline)
	e := &Entry{}
	var sb strings.Builder
	afterLiteral := false
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if n, ok := trailingLiteral(trimmed); ok {
			sb.WriteString(trimmed)
			sb.WriteByte(' ')
			data := make([]byte, n)
			if _, err := io.ReadFull(c.r, data); err != nil {
				return nil, err
			}
			e.Literals = append(e.Literals, data)
			afterLiteral = true
			_ = c.conn.SetReadDeadline(deadline)
			continue
		}
		if strings.HasPrefix(trimmed, "+") {
			// Server continuation (we never send client literals); skip it.
			continue
		}
		sb.WriteString(trimmed)
		e.Text = sb.String()
		if afterLiteral {
			return e, nil
		}
		return e, nil
	}
}

// run sends one command and collects untagged entries until the tagged response.
func (c *Client) run(command string) ([]Entry, error) {
	c.tag++
	tag := fmt.Sprintf("a%03d", c.tag)
	_ = c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err := fmt.Fprintf(c.w, "%s %s\r\n", tag, command); err != nil {
		return nil, err
	}
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(c.timeout)
	var out []Entry
	for {
		e, err := c.readEntry(deadline)
		if err != nil {
			return out, err
		}
		if strings.HasPrefix(e.Text, tag+" ") {
			rest := strings.TrimSpace(strings.TrimPrefix(e.Text, tag+" "))
			up := strings.ToUpper(rest)
			if strings.HasPrefix(up, "OK") || strings.HasPrefix(up, "OK ") {
				return out, nil
			}
			return out, fmt.Errorf("IMAP 命令失败（%s）：%s", firstWord(command), strings.TrimSpace(rest))
		}
		out = append(out, *e)
	}
}

func firstWord(s string) string {
	if i := strings.IndexByte(s, ' '); i > 0 {
		return s[:i]
	}
	return s
}

func quote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func (c *Client) Login(user, pass string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.run("LOGIN " + quote(user) + " " + quote(pass))
	return err
}

func (c *Client) rawList(reference, pattern string) ([]Mailbox, []string, error) {
	entries, err := c.run(`LIST ` + quote(reference) + ` ` + quote(pattern))
	if err != nil {
		return nil, nil, err
	}
	var out []Mailbox
	var containers []string
	seen := map[string]bool{}
	for _, e := range entries {
		if !strings.HasPrefix(strings.ToUpper(e.Text), "* LIST ") && !strings.HasPrefix(strings.ToUpper(e.Text), "* XLIST ") {
			continue
		}
		m, ok := parseListEntry(e)
		if !ok {
			continue
		}
		if m.NoSelect() {
			if !seen["C:"+m.Raw] {
				seen["C:"+m.Raw] = true
				containers = append(containers, m.Raw)
			}
			continue
		}
		if !seen[m.Raw] {
			seen[m.Raw] = true
			out = append(out, m)
		}
	}
	return out, containers, nil
}

// List returns mailboxes, expanding containers one level like the legacy tool: some
// enterprise servers do not include nested folders in a plain LIST "" "*".
func (c *Client) List() ([]Mailbox, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	all, containers, err := c.rawList("", "*")
	if err != nil {
		return nil, err
	}
	tops, topContainers, err := c.rawList("", "%")
	if err == nil {
		all = append(all, tops...)
		containers = append(containers, topContainers...)
	}
	result := map[string]Mailbox{}
	var order []string
	add := func(m Mailbox) {
		if m.NoSelect() {
			containers = append(containers, m.Raw)
			return
		}
		if _, exists := result[m.Raw]; !exists {
			result[m.Raw] = m
			order = append(order, m.Raw)
		}
	}
	for _, m := range all {
		add(m)
	}
	var parents []string
	seenParent := map[string]bool{}
	for _, raw := range append(append([]string{}, order...), containers...) {
		if raw == "" || seenParent[raw] {
			continue
		}
		seenParent[raw] = true
		parents = append(parents, raw)
	}
	for _, parent := range parents {
		children, _, err := c.rawList(parent, "*")
		if err != nil {
			continue
		}
		for _, ch := range children {
			add(ch)
		}
	}
	out := make([]Mailbox, 0, len(result))
	for _, raw := range order {
		out = append(out, result[raw])
	}
	return out, nil
}

var reListHead = regexp.MustCompile(`(?i)^\*\s+(?:LIST|XLIST)\s+\(([^)]*)\)\s+("(?:[^"\\]|\\.)*"|NIL)\s+(.*)$`)

func parseListEntry(e Entry) (Mailbox, bool) {
	m := reListHead.FindStringSubmatch(e.Text)
	if m == nil {
		return Mailbox{}, false
	}
	flags := strings.Fields(m[1])
	delim := ""
	if !strings.EqualFold(m[2], "NIL") {
		delim = unquoteString(m[2])
	}
	namePart := strings.TrimSpace(m[3])
	namePart = strings.TrimSuffix(namePart, "{0}")
	// A literal mailbox name is delivered as a literal; the trailing {n} marker is in Text.
	var raw string
	if strings.HasPrefix(namePart, `"`) {
		raw = unquoteString(namePart)
	} else if len(e.Literals) > 0 {
		raw = string(e.Literals[0])
	} else {
		raw = strings.TrimSpace(namePart)
		// Strip a remaining literal marker like {12}
		if i := strings.LastIndexByte(raw, '{'); i > 0 && strings.HasSuffix(raw, "}") {
			raw = strings.TrimSpace(raw[:i])
		}
	}
	if raw == "" {
		return Mailbox{}, false
	}
	return Mailbox{Raw: raw, Display: imaputf7.Decode(raw), Delimiter: delim, Flags: flags}, true
}

func unquoteString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
		var sb strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				sb.WriteByte(s[i])
			} else {
				sb.WriteByte(s[i])
			}
		}
		return sb.String()
	}
	return s
}

var folderNameZH = map[string]string{
	"inbox": "收件箱", "junk": "垃圾邮件", "junk e-mail": "垃圾邮件", "spam": "垃圾邮件",
	"drafts": "草稿箱", "sent messages": "已发送", "sent": "已发送", "sent items": "已发送",
	"deleted messages": "已删除", "deleted items": "已删除", "trash": "已删除",
	"archive": "归档", "outbox": "发件箱",
}

var folderOrder = map[string]int{
	"inbox": 0, "drafts": 1, "sent messages": 2, "sent": 2, "sent items": 2,
	"deleted messages": 3, "deleted items": 3, "trash": 3, "junk": 4, "junk e-mail": 4, "spam": 4,
}

// LocalizeFolderName maps system folder raw/display names to the Chinese display names used by the web UI.
func LocalizeFolderName(raw, display string) string {
	for _, key := range []string{strings.ToLower(strings.TrimSpace(raw)), strings.ToLower(strings.TrimSpace(display))} {
		if zh, ok := folderNameZH[key]; ok {
			return zh
		}
	}
	return display
}

// FolderDisplayName returns the localized folder label shared by collection, vault and ingest views.
func FolderDisplayName(serverPath, title string) string {
	raw := strings.TrimSpace(serverPath)
	decoded := strings.TrimSpace(imaputf7.Decode(raw))
	if decoded == "" {
		decoded = strings.TrimSpace(title)
	}
	display := strings.TrimSpace(LocalizeFolderName(raw, decoded))
	if display == "" {
		display = "未命名"
	}
	return display
}

func sortKey(folder string) int {
	top := strings.SplitN(folder, "/", 2)[0]
	if n, ok := folderOrder[strings.ToLower(strings.TrimSpace(top))]; ok {
		return n
	}
	return 100
}

// SortMailboxes applies the legacy display order (INBOX, draft, sent, deleted, junk, custom).
func SortMailboxes(mb []Mailbox) {
	sort.SliceStable(mb, func(i, j int) bool { return sortKey(mb[i].Raw) < sortKey(mb[j].Raw) })
}

// Select opens a folder read-only by default. It returns the EXISTS count when present.
func (c *Client) Select(rawName string, readOnly bool) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cmd := "SELECT"
	if readOnly {
		cmd = "EXAMINE"
	}
	entries, err := c.run(cmd + " " + quote(rawName))
	if err != nil {
		return 0, err
	}
	exists := -1
	for _, e := range entries {
		if m := reExists.FindStringSubmatch(e.Text); m != nil {
			exists, _ = strconv.Atoi(m[1])
		}
	}
	return exists, nil
}

var reExists = regexp.MustCompile(`(?i)^\*\s+(\d+)\s+EXISTS`)

type Status struct {
	Messages    int
	UIDNext     int
	UIDValidity int
	Unseen      int
}

func (c *Client) Status(rawName string) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := c.run("STATUS " + quote(rawName) + " (MESSAGES UIDNEXT UIDVALIDITY UNSEEN)")
	if err != nil {
		return Status{}, err
	}
	var st Status
	for _, e := range entries {
		if !strings.HasPrefix(strings.ToUpper(e.Text), "* STATUS") {
			continue
		}
		extract := func(key string) int {
			re := regexp.MustCompile(`(?i)\b` + key + `\s+(\d+)`)
			if m := re.FindStringSubmatch(e.Text); m != nil {
				n, _ := strconv.Atoi(m[1])
				return n
			}
			return 0
		}
		st.Messages = extract("MESSAGES")
		st.UIDNext = extract("UIDNEXT")
		st.UIDValidity = extract("UIDVALIDITY")
		st.Unseen = extract("UNSEEN")
	}
	return st, nil
}

var reSearchLine = regexp.MustCompile(`(?i)^\*\s+SEARCH(.*)$`)

// UidSearchAll returns all UIDs ascending.
func (c *Client) UidSearchAll() ([]uint32, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := c.run("UID SEARCH ALL")
	if err != nil {
		return nil, err
	}
	var uids []uint32
	for _, e := range entries {
		m := reSearchLine.FindStringSubmatch(e.Text)
		if m == nil {
			continue
		}
		for _, tok := range strings.Fields(m[1]) {
			n, err := strconv.ParseUint(tok, 10, 32)
			if err == nil && n > 0 {
				uids = append(uids, uint32(n))
			}
		}
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	return uids, nil
}

func joinUIDs(uids []uint32) string {
	parts := make([]string, len(uids))
	for i, u := range uids {
		parts[i] = strconv.FormatUint(uint64(u), 10)
	}
	return strings.Join(parts, ",")
}

var (
	reUID        = regexp.MustCompile(`(?i)\bUID\s+(\d+)`)
	reRFC822Size = regexp.MustCompile(`(?i)\bRFC822\.SIZE\s+(\d+)`)
	reInternalDt = regexp.MustCompile(`(?i)\bINTERNALDATE\s+"([^"]+)"`)
)

// UidFetchInfo fetches RFC822.SIZE and INTERNALDATE for the given UIDs in chunks.
func (c *Client) UidFetchInfo(uids []uint32) (map[uint32]SizeInfo, error) {
	return c.UidFetchInfoProgress(uids, nil)
}

// UidFetchInfoProgress is UidFetchInfo with an optional progress callback after each chunk.
func (c *Client) UidFetchInfoProgress(uids []uint32, onProgress func(done, total int)) (map[uint32]SizeInfo, error) {
	out := map[uint32]SizeInfo{}
	if len(uids) == 0 {
		return out, nil
	}
	const chunk = 400
	for start := 0; start < len(uids); start += chunk {
		end := start + chunk
		if end > len(uids) {
			end = len(uids)
		}
		part, err := c.uidFetchInfoChunk(uids[start:end])
		if err != nil {
			return out, err
		}
		for k, v := range part {
			out[k] = v
		}
		if onProgress != nil {
			onProgress(end, len(uids))
		}
	}
	return out, nil
}

func (c *Client) uidFetchInfoChunk(uids []uint32) (map[uint32]SizeInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := c.run("UID FETCH " + joinUIDs(uids) + " (UID RFC822.SIZE INTERNALDATE)")
	if err != nil {
		return nil, err
	}
	out := map[uint32]SizeInfo{}
	for _, e := range entries {
		if !strings.Contains(strings.ToUpper(e.Text), "FETCH") {
			continue
		}
		um := reUID.FindStringSubmatch(e.Text)
		if um == nil {
			continue
		}
		uid64, _ := strconv.ParseUint(um[1], 10, 32)
		info := SizeInfo{UID: uint32(uid64)}
		if sm := reRFC822Size.FindStringSubmatch(e.Text); sm != nil {
			info.Size, _ = strconv.ParseInt(sm[1], 10, 64)
		}
		if dm := reInternalDt.FindStringSubmatch(e.Text); dm != nil {
			info.InternalDate = dm[1]
		}
		out[info.UID] = info
	}
	return out, nil
}

// UidFetchRaw downloads full messages with BODY.PEEK[] (does not mark them Seen).
func (c *Client) UidFetchRaw(uids []uint32) (map[uint32][]byte, error) {
	out := map[uint32][]byte{}
	if len(uids) == 0 {
		return out, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := c.run("UID FETCH " + joinUIDs(uids) + " (UID BODY.PEEK[])")
	if err != nil {
		return out, err
	}
	for _, e := range entries {
		if !strings.Contains(strings.ToUpper(e.Text), "FETCH") || len(e.Literals) == 0 {
			continue
		}
		if um := reUID.FindStringSubmatch(e.Text); um != nil {
			uid64, _ := strconv.ParseUint(um[1], 10, 32)
			out[uint32(uid64)] = e.Literals[0]
		}
	}
	return out, nil
}

// ParseInternalDate parses an IMAP INTERNALDATE string.
func ParseInternalDate(s string) time.Time {
	if t, err := time.Parse("02-Jan-2006 15:04:05 -0700", strings.TrimSpace(s)); err == nil {
		return t
	}
	if t, err := time.Parse("02-Jan-2006 15:04:05", strings.TrimSpace(s)); err == nil {
		return t
	}
	return time.Time{}
}

// IsNetError mirrors the Python heuristic for reconnect-worthy errors.
func IsNetError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	text := strings.ToLower(err.Error())
	for _, kw := range []string{"timeout", "timed out", "connection reset", "broken pipe", "abort", "eof", "socket", "unexpected", "network", "use of closed", "tls:", "server closed"} {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

// IsTooManyConnections reports the server's per-account concurrent connection limit error.
func IsTooManyConnections(err error) bool {
	if err == nil {
		return false
	}
	t := strings.ToLower(err.Error())
	return strings.Contains(t, "too many simultaneous connections") ||
		strings.Contains(t, "too many connections") ||
		strings.Contains(t, "too many concurrent")
}
