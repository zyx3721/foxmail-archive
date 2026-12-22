package imapserver

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"foxmail-archive/internal/mailparse"
)

type token struct {
	val  string
	list bool
}

// tokenize splits an IMAP command line into atoms/quoted strings/parenthesized lists.
// Atoms track [] depth so a token like BODY.PEEK[HEADER.FIELDS (SUBJECT FROM)] stays intact.
func tokenize(s string) []token {
	var out []token
	i, n := 0, len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		ch := s[i]
		if ch == '(' {
			depth := 1
			start := i + 1
			i++
			inQuote := false
			for i < n && depth > 0 {
				c := s[i]
				if inQuote {
					if c == '\\' && i+1 < n {
						i += 2
						continue
					}
					if c == '"' {
						inQuote = false
					}
				} else {
					switch c {
					case '"':
						inQuote = true
					case '(':
						depth++
					case ')':
						depth--
						if depth == 0 {
							goto doneList
						}
					}
				}
				i++
			}
		doneList:
			end := i
			if end > n {
				end = n
			}
			out = append(out, token{val: s[start:end], list: true})
			if i < n && s[i] == ')' {
				i++
			}
			continue
		}
		if ch == '"' {
			i++
			var sb strings.Builder
			for i < n {
				c := s[i]
				if c == '\\' && i+1 < n {
					sb.WriteByte(s[i+1])
					i += 2
					continue
				}
				if c == '"' {
					i++
					break
				}
				sb.WriteByte(c)
				i++
			}
			out = append(out, token{val: sb.String()})
			continue
		}
		start := i
		bracket := 0
		for i < n {
			c := s[i]
			if c == '[' {
				bracket++
			} else if c == ']' && bracket > 0 {
				bracket--
			} else if bracket == 0 && (c == ' ' || c == '\t') {
				break
			}
			i++
		}
		out = append(out, token{val: s[start:i]})
	}
	return out
}

// splitFetchItems splits the inside of a FETCH item list on spaces at top level only.
func splitFetchItems(s string) []string {
	var out []string
	var cur strings.Builder
	bracket, paren := 0, 0
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote {
			cur.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		switch c {
		case '"':
			inQuote = true
			cur.WriteByte(c)
		case '[':
			bracket++
			cur.WriteByte(c)
		case ']':
			if bracket > 0 {
				bracket--
			}
			cur.WriteByte(c)
		case '(':
			paren++
			cur.WriteByte(c)
		case ')':
			if paren > 0 {
				paren--
			}
			cur.WriteByte(c)
		case ' ', '\t':
			if bracket == 0 && paren == 0 {
				if cur.Len() > 0 {
					out = append(out, cur.String())
					cur.Reset()
				}
			} else {
				cur.WriteByte(c)
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

var rePartial = regexp.MustCompile(`<(\d+)\.(\d+)>\s*$`)

func (c *connState) cmdFetch(tag string, args []token, uidMode bool) {
	if !c.needAuth(tag) {
		return
	}
	if c.mailbox == nil {
		_ = c.writeln(tag + " NO select a mailbox first")
		return
	}
	if len(args) < 2 {
		_ = c.writeln(tag + " BAD FETCH missing arguments")
		return
	}
	set := args[0].val
	var items []string
	if args[1].list {
		items = splitFetchItems(args[1].val)
	} else {
		for _, a := range args[1:] {
			if a.list {
				items = append(items, splitFetchItems(a.val)...)
			} else {
				items = append(items, a.val)
			}
		}
	}
	if len(items) == 0 {
		items = []string{"FLAGS"}
	}
	hasUID := false
	for _, it := range items {
		if strings.EqualFold(strings.TrimSpace(it), "UID") {
			hasUID = true
		}
	}
	forceUID := uidMode || hasUID
	var totalBytes int64
	fetchedCount := 0
	for i, m := range c.msgs {
		seq := uint32(i + 1)
		key := seq
		if uidMode {
			key = m.UID
		}
		if !uidSetMatch(set, key, uidMode) {
			continue
		}
		pieces, nbytes := buildFetchPieces(c.profile, m, items, forceUID)
		totalBytes += nbytes
		fetchedCount++
		_ = c.writeln(fmt.Sprintf("* %d FETCH (%s)", i+1, strings.Join(pieces, " ")))
	}
	if fetchedCount > 0 {
		c.svc.addStats(0, fetchedCount, totalBytes, 0)
	}
	_ = c.writeln(tag + " OK FETCH completed")
}

func literalPiece(label string, data []byte) string {
	return label + " {" + strconv.Itoa(len(data)) + "}\r\n" + string(data)
}

func formatInternalDate(ts int64) string {
	t := time.Unix(ts, 0)
	return t.Format("02-Jan-2006 15:04:05 -0700")
}

func buildFetchPieces(p *Profile, m *Mail, items []string, forceUID bool) ([]string, int64) {
	var out []string
	var bytesUsed int64
	if forceUID {
		out = append(out, fmt.Sprintf("UID %d", m.UID))
	}
	var raw []byte
	rawLoaded := false
	getRaw := func() []byte {
		if !rawLoaded {
			raw = p.Raw(m)
			rawLoaded = true
		}
		return raw
	}
	for _, item := range items {
		up := strings.ToUpper(strings.TrimSpace(item))
		switch {
		case up == "UID":
			continue
		case up == "FLAGS":
			out = append(out, "FLAGS ("+m.flags()+")")
		case up == "INTERNALDATE":
			out = append(out, `INTERNALDATE "`+formatInternalDate(m.Date)+`"`)
		case up == "RFC822.SIZE":
			out = append(out, fmt.Sprintf("RFC822.SIZE %d", m.Size))
		case up == "RFC822":
			data := getRaw()
			bytesUsed += int64(len(data))
			out = append(out, literalPiece("RFC822", data))
		case up == "ENVELOPE":
			out = append(out, "ENVELOPE "+buildEnvelope(getRaw()))
		case up == "BODYSTRUCTURE", up == "BODY":
			out = append(out, up+" "+buildBodyStructure(getRaw(), up == "BODYSTRUCTURE"))
		case up == "RFC822.HEADER", up == "RFC822.TEXT":
			head, body := mailparse.SplitHeaderBody(getRaw())
			data := head
			if up == "RFC822.TEXT" {
				data = body
			}
			bytesUsed += int64(len(data))
			out = append(out, literalPiece(up, data))
		case strings.HasPrefix(up, "BODY[") || strings.HasPrefix(up, "BODY.PEEK["):
			orig := strings.TrimSpace(item)
			start := strings.IndexByte(orig, '[')
			end := strings.LastIndexByte(orig, ']')
			spec := ""
			if start >= 0 && end > start {
				spec = orig[start+1 : end]
			}
			data := sectionData(getRaw(), spec)
			if mm := rePartial.FindStringSubmatch(orig); len(mm) == 3 {
				off, _ := strconv.Atoi(mm[1])
				ln, _ := strconv.Atoi(mm[2])
				if off > len(data) {
					data = []byte{}
				} else {
					endOff := off + ln
					if endOff > len(data) {
						endOff = len(data)
					}
					data = data[off:endOff]
				}
			}
			bytesUsed += int64(len(data))
			out = append(out, literalPiece("BODY["+strings.ToUpper(spec)+"]", data))
		default:
			out = append(out, up+" NIL")
		}
	}
	return out, bytesUsed
}

func sectionData(raw []byte, spec string) []byte {
	spec = strings.TrimSpace(spec)
	up := strings.ToUpper(spec)
	head, body := mailparse.SplitHeaderBody(raw)
	if up == "" {
		return raw
	}
	if up == "HEADER" {
		return head
	}
	if up == "TEXT" {
		return body
	}
	if strings.HasPrefix(up, "HEADER.FIELDS") {
		inner := ""
		if i := strings.IndexByte(spec, '('); i >= 0 {
			inner = spec[i+1:]
		}
		fields := regexp.MustCompile(`[A-Za-z0-9-]+`).FindAllString(inner, -1)
		exclude := strings.Contains(strings.ToUpper(strings.SplitN(spec, "(", 2)[0]), ".NOT")
		return mailparse.HeaderFields(head, fields, exclude)
	}
	if up == "MIME" {
		return head
	}
	if len(spec) > 0 && spec[0] >= '0' && spec[0] <= '9' {
		return partData(raw, spec)
	}
	return raw
}

type mimeNode struct {
	raw        []byte
	head       []byte
	body       []byte
	maintype   string
	subtype    string
	params     map[string]string
	disp       string
	dispParams map[string]string
	cid        string
	desc       string
	encoding   string
	payloadLen int
	lines      int
	children   []*mimeNode
}

func parseMimeNode(raw []byte) *mimeNode {
	head, body := mailparse.SplitHeaderBody(raw)
	h := mailparse.ReadHeader(raw)
	ct := h.Get("Content-Type")
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || mt == "" {
		mt = "text/plain"
		params = map[string]string{}
	}
	main, sub, _ := strings.Cut(mt, "/")
	if sub == "" {
		sub = "plain"
	}
	node := &mimeNode{
		raw: raw, head: head, body: body,
		maintype: strings.ToUpper(main), subtype: strings.ToUpper(sub), params: params,
		cid: strings.TrimSpace(h.Get("Content-ID")), desc: h.Get("Content-Description"),
		encoding:   strings.ToUpper(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))),
		payloadLen: len(body),
	}
	if node.encoding == "" {
		node.encoding = "7BIT"
	}
	if disp := h.Get("Content-Disposition"); disp != "" {
		d, dp, _ := mime.ParseMediaType(disp)
		node.disp = strings.ToUpper(d)
		if dp != nil {
			node.dispParams = dp
		}
	}
	node.lines = mailparse.CountLines(body)
	if strings.HasPrefix(strings.ToLower(main), "multipart/") && params["boundary"] != "" {
		mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for {
			p, perr := mr.NextPart()
			if perr != nil {
				break
			}
			data, rerr := io.ReadAll(p)
			if rerr != nil {
				data = nil
			}
			var hb bytes.Buffer
			keys := make([]string, 0, len(p.Header))
			for k := range p.Header {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				for _, v := range p.Header[k] {
					hb.WriteString(k + ": " + v + "\r\n")
				}
			}
			hb.WriteString("\r\n")
			hb.Write(data)
			node.children = append(node.children, parseMimeNode(hb.Bytes()))
		}
	}
	return node
}

func paramsStr(params map[string]string) string {
	if len(params) == 0 {
		return "NIL"
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "" || strings.Contains(k, "/") {
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return "NIL"
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, qstr(strings.ToUpper(k))+" "+qstr(params[k]))
	}
	return "(" + strings.Join(parts, " ") + ")"
}

func nstring(s string) string {
	if s == "" {
		return "NIL"
	}
	return qstr(s)
}

func bsNode(node *mimeNode, extended bool) string {
	if len(node.children) > 0 {
		var subs strings.Builder
		for _, ch := range node.children {
			subs.WriteString(bsNode(ch, extended))
		}
		out := "(" + subs.String() + " " + qstr(node.subtype)
		if extended {
			out += " " + paramsStr(node.params) + " NIL NIL NIL"
		}
		return out + ")"
	}
	out := "(" + qstr(node.maintype) + " " + qstr(node.subtype) + " " + paramsStr(node.params) + " " +
		nstring(node.cid) + " " + nstring(node.desc) + " " + qstr(node.encoding) + " " + strconv.Itoa(node.payloadLen)
	if node.maintype == "TEXT" {
		out += " " + strconv.Itoa(node.lines)
	}
	if extended {
		out += " NIL"
		if node.disp != "" {
			out += " (" + qstr(node.disp) + " " + paramsStr(node.dispParams) + ")"
		} else {
			out += " NIL"
		}
		out += " NIL NIL"
	}
	return out + ")"
}

func buildBodyStructure(raw []byte, extended bool) string {
	node := parseMimeNode(raw)
	return bsNode(node, extended)
}

func partData(raw []byte, spec string) []byte {
	segs := strings.Split(spec, ".")
	wantMIME := false
	if len(segs) > 0 && strings.EqualFold(segs[len(segs)-1], "MIME") {
		wantMIME = true
		segs = segs[:len(segs)-1]
	}
	root := parseMimeNode(raw)
	if len(root.children) == 0 && len(segs) == 1 && segs[0] == "1" {
		if wantMIME {
			return root.head
		}
		return root.body
	}
	node := root
	for _, seg := range segs {
		n, err := strconv.Atoi(seg)
		if err != nil || n < 1 || n > len(node.children) {
			return []byte{}
		}
		node = node.children[n-1]
	}
	if wantMIME {
		return node.head
	}
	if len(node.children) > 0 {
		return node.raw
	}
	return node.body
}

func buildEnvelope(raw []byte) string {
	h := mailparse.ReadHeader(raw)
	one := func(field string, decode bool) string {
		v := h.Get(field)
		if strings.TrimSpace(v) == "" {
			return "NIL"
		}
		if decode {
			v = mailparse.DecodeHeader(v)
		}
		return qstr(v)
	}
	addrList := func(field string) string {
		v := mailparse.DecodeHeader(h.Get(field))
		if strings.TrimSpace(v) == "" {
			return "NIL"
		}
		list, err := mail.ParseAddressList(v)
		if err != nil || len(list) == 0 {
			return "NIL"
		}
		var parts []string
		for _, a := range list {
			local, domain, _ := strings.Cut(a.Address, "@")
			name := "NIL"
			if a.Name != "" {
				name = qstr(a.Name)
			}
			parts = append(parts, "("+name+" NIL "+qstr(local)+" "+qstr(domain)+")")
		}
		if len(parts) == 0 {
			return "NIL"
		}
		return "(" + strings.Join(parts, "") + ")"
	}
	return "(" + one("Date", false) + " " + one("Subject", true) + " " + addrList("From") + " " +
		addrList("Sender") + " " + addrList("Reply-To") + " " + addrList("To") + " " + addrList("Cc") + " " +
		addrList("Bcc") + " " + one("In-Reply-To", false) + " " + one("Message-ID", false) + ")"
}
