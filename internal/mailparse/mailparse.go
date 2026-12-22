// Package mailparse decodes MIME headers/bodies, extracts plain/HTML text, attachments and
// inline images, and builds the EML file names used by archive zips.
package mailparse

import (
	"bytes"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

type Attachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
	CID         string `json:"-"`
	Data        []byte `json:"-"`
}

type ParsedMail struct {
	Subject     string            `json:"subject"`
	From        string            `json:"from"`
	To          string            `json:"to"`
	Cc          string            `json:"cc"`
	ReplyTo     string            `json:"reply_to,omitempty"`
	DateRaw     string            `json:"date_raw,omitempty"`
	Date        string            `json:"date,omitempty"`
	MessageID   string            `json:"message_id,omitempty"`
	TextBody    string            `json:"text,omitempty"`
	HTMLBody    string            `json:"html,omitempty"`
	Attachments []Attachment      `json:"attachments"`
	Inline      map[string]string `json:"inline,omitempty"`
}

type EmlMeta struct {
	Date    string
	From    string
	Subject string
}

var (
	reTag       = regexp.MustCompile(`(?s)<[^>]*>`)
	reScript    = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reSpaces    = regexp.MustCompile(`[ \t\r\f\v]+`)
	reBlankLine = regexp.MustCompile(`\n{3,}`)
	reCID       = regexp.MustCompile(`(?i)cid:([^"'\s>)]+)`)
)

func decodeWith(enc encoding.Encoding, b []byte) (string, error) {
	if enc == nil {
		return "", io.ErrUnexpectedEOF
	}
	out, err := enc.NewDecoder().Bytes(b)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func decodeGB(b []byte) string {
	if s, err := decodeWith(simplifiedchinese.GB18030, b); err == nil {
		return s
	}
	return strings.ToValidUTF8(string(b), "")
}

// DecodeCharset converts bytes in the named charset to UTF-8. Unknown charsets fall back
// to UTF-8 when valid, then GB18030, so bare 8-bit Chinese headers still decode sensibly.
func DecodeCharset(b []byte, charset string) string {
	cs := strings.ToLower(strings.Trim(strings.TrimSpace(charset), `"'`))
	switch cs {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		if utf8.Valid(b) {
			return string(b)
		}
		return decodeGB(b)
	case "gbk", "gb2312", "gb18030", "x-gbk", "cp936", "euc-cn", "csgb2312":
		return decodeGB(b)
	case "big5", "big-5", "cp950":
		if s, err := decodeWith(traditionalchinese.Big5, b); err == nil {
			return s
		}
	case "utf-16", "utf-16le", "utf-16be", "unicode":
		endian := unicode.LittleEndian
		if cs == "utf-16be" {
			endian = unicode.BigEndian
		}
		if s, err := decodeWith(unicode.UTF16(endian, unicode.UseBOM), b); err == nil {
			return s
		}
	case "iso-8859-1", "latin1", "latin-1", "windows-1252", "cp1252":
		var sb strings.Builder
		for _, c := range b {
			sb.WriteRune(rune(c))
		}
		return sb.String()
	default:
		if utf8.Valid(b) {
			return string(b)
		}
		return decodeGB(b)
	}
	if utf8.Valid(b) {
		return string(b)
	}
	return decodeGB(b)
}

var wordDecoder = mime.WordDecoder{
	CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
		data, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		return strings.NewReader(DecodeCharset(data, charset)), nil
	},
}

// DecodeHeader decodes RFC 2047 encoded words and repairs raw 8-bit (GBK) header text.
func DecodeHeader(s string) string {
	if s == "" {
		return ""
	}
	out, err := wordDecoder.DecodeHeader(s)
	if err != nil {
		out = s
	}
	if !utf8.ValidString(out) {
		out = DecodeCharset([]byte(out), "")
	}
	out = strings.ReplaceAll(out, "\r", " ")
	out = strings.ReplaceAll(out, "\n", " ")
	return strings.TrimSpace(out)
}

// FormatAddressList decodes a header and returns "Name <addr>, ..." for display.
func FormatAddressList(raw string) string {
	decoded := DecodeHeader(raw)
	if decoded == "" {
		return ""
	}
	list, err := mail.ParseAddressList(decoded)
	if err != nil || len(list) == 0 {
		return decoded
	}
	parts := make([]string, 0, len(list))
	for _, a := range list {
		if a.Name != "" {
			parts = append(parts, a.Name+" <"+a.Address+">")
		} else {
			parts = append(parts, a.Address)
		}
	}
	return strings.Join(parts, ", ")
}

// FoxmailAddrList formats addresses the way Foxmail's mailinfo table expects:
// "Name" <addr>; repeated.
func FoxmailAddrList(raw string) string {
	decoded := DecodeHeader(raw)
	if strings.TrimSpace(decoded) == "" {
		return ""
	}
	list, err := mail.ParseAddressList(decoded)
	if err != nil || len(list) == 0 {
		return strings.TrimSpace(decoded)
	}
	var sb strings.Builder
	for _, a := range list {
		name := a.Name
		if name == "" {
			if i := strings.IndexByte(a.Address, '@'); i > 0 {
				name = a.Address[:i]
			} else {
				name = a.Address
			}
		}
		name = strings.ReplaceAll(name, `"`, "'")
		name = strings.ReplaceAll(name, ";", ",")
		sb.WriteString(`"`)
		sb.WriteString(name)
		sb.WriteString(`" <`)
		sb.WriteString(a.Address)
		sb.WriteString(`>;`)
	}
	return sb.String()
}

// SplitHeaderBody returns the header block (including the blank separator) and body.
func SplitHeaderBody(raw []byte) (head, body []byte) {
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		return raw[:i+4], raw[i+4:]
	}
	if i := bytes.Index(raw, []byte("\n\n")); i >= 0 {
		return raw[:i+2], raw[i+2:]
	}
	return raw, nil
}

func decodeB64(data []byte) []byte {
	clean := make([]byte, 0, len(data))
	for _, c := range data {
		if c == '\r' || c == '\n' || c == ' ' || c == '\t' {
			continue
		}
		clean = append(clean, c)
	}
	if out, err := base64.StdEncoding.DecodeString(string(clean)); err == nil {
		return out
	}
	if out, err := base64.RawStdEncoding.DecodeString(string(clean)); err == nil {
		return out
	}
	// Decode as much as possible rather than dropping the part.
	out, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(clean)))
	return out
}

func decodeTransfer(data []byte, cte string) []byte {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		return decodeB64(data)
	case "quoted-printable":
		out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
		if err == nil {
			return out
		}
	}
	return data
}

// StripHTML produces a rough plain-text version of an HTML body for indexing.
func StripHTML(s string) string {
	s = reScript.ReplaceAllString(s, " ")
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = reSpaces.ReplaceAllString(s, " ")
	s = reBlankLine.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

const maxInlineTotal = 8 * 1024 * 1024

func Parse(raw []byte) *ParsedMail {
	return parseMail(raw, false)
}

// ExtractAttachment parses raw mail and returns the attachment at the given index.
func ExtractAttachment(raw []byte, index int) (*Attachment, error) {
	pm := parseMail(raw, true)
	if index < 0 || index >= len(pm.Attachments) {
		return nil, errors.New("附件不存在")
	}
	return &pm.Attachments[index], nil
}

func parseMail(raw []byte, keepAllAttachments bool) *ParsedMail {
	pm := &ParsedMail{Inline: map[string]string{}}
	if len(raw) == 0 {
		return pm
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || msg == nil {
		head, body := SplitHeaderBody(raw)
		_ = head
		pm.TextBody = DecodeCharset(body, "")
		return pm
	}
	h := msg.Header
	pm.Subject = DecodeHeader(h.Get("Subject"))
	pm.From = FormatAddressList(h.Get("From"))
	pm.To = FormatAddressList(h.Get("To"))
	pm.Cc = FormatAddressList(h.Get("Cc"))
	pm.ReplyTo = FormatAddressList(h.Get("Reply-To"))
	pm.DateRaw = strings.TrimSpace(h.Get("Date"))
	if t, e := mail.ParseDate(pm.DateRaw); e == nil {
		pm.Date = t.Format("2006-01-02 15:04:05")
	}
	pm.MessageID = strings.Trim(strings.TrimSpace(h.Get("Message-ID")), "<> ")
	inlineTotal := 0
	parseEntity(pm, h, msg.Body, 0, &inlineTotal, keepAllAttachments)
	if pm.HTMLBody != "" && len(pm.Attachments) > 0 {
		refs := map[string]bool{}
		for _, m := range reCID.FindAllStringSubmatch(pm.HTMLBody, -1) {
			if len(m) < 2 {
				continue
			}
			key := strings.TrimSpace(m[1])
			refs[strings.ToLower(key)] = true
			if dec, err := url.QueryUnescape(key); err == nil {
				refs[strings.ToLower(dec)] = true
			}
		}
		if len(refs) > 0 {
			kept := make([]Attachment, 0, len(pm.Attachments))
			for _, att := range pm.Attachments {
				inlineKey := strings.TrimSpace(att.CID)
				if inlineKey == "" {
					inlineKey = strings.TrimSpace(att.Name)
				}
				cidKey := strings.ToLower(inlineKey)
				if inlineKey != "" && refs[cidKey] && strings.HasPrefix(att.ContentType, "image/") && len(att.Data) > 0 && inlineTotal < maxInlineTotal {
					uri := "data:" + att.ContentType + ";base64," + base64.StdEncoding.EncodeToString(att.Data)
					pm.Inline[inlineKey] = uri
					if cidKey != inlineKey {
						pm.Inline[cidKey] = uri
					}
					inlineTotal += len(att.Data)
					continue
				}
				kept = append(kept, att)
			}
			pm.Attachments = kept
		}
	}
	if pm.TextBody == "" && pm.HTMLBody != "" {
		pm.TextBody = StripHTML(pm.HTMLBody)
	}
	if pm.HTMLBody != "" && len(pm.Inline) > 0 {
		pm.HTMLBody = reCID.ReplaceAllStringFunc(pm.HTMLBody, func(m string) string {
			sub := reCID.FindStringSubmatch(m)
			if len(sub) < 2 {
				return m
			}
			key := sub[1]
			if uri, ok := pm.Inline[key]; ok {
				return uri
			}
			if dec, err := url.QueryUnescape(key); err == nil {
				if uri, ok := pm.Inline[dec]; ok {
					return uri
				}
			}
			return m
		})
	}
	return pm
}

func parseEntity(pm *ParsedMail, h mail.Header, body io.Reader, depth int, inlineTotal *int, keepAllAttachments bool) {
	if depth > 12 {
		return
	}
	ct := h.Get("Content-Type")
	mediaType, params, _ := mime.ParseMediaType(ct)
	if mediaType == "" {
		mediaType = "text/plain"
	}
	mediaType = strings.ToLower(mediaType)
	disp, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	disp = strings.ToLower(disp)
	filename := dparams["filename"]
	if filename == "" {
		filename = params["name"]
	}
	filename = DecodeHeader(filename)

	if strings.HasPrefix(mediaType, "multipart/") && params["boundary"] != "" && depth < 12 {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			parseEntity(pm, mail.Header(part.Header), part, depth+1, inlineTotal, keepAllAttachments)
			_ = part.Close()
		}
		return
	}

	data, err := io.ReadAll(body)
	if err != nil {
		return
	}
	data = decodeTransfer(data, h.Get("Content-Transfer-Encoding"))
	cid := strings.Trim(strings.TrimSpace(h.Get("Content-ID")), "<> ")

	isAttachment := disp == "attachment" || (filename != "" && disp != "inline")
	if isAttachment {
		att := Attachment{Name: filename, ContentType: mediaType, Size: len(data), CID: cid}
		if strings.TrimSpace(att.Name) == "" {
			att.Name = "未命名"
		}
		if keepAllAttachments || len(data) <= 8*1024*1024 {
			att.Data = data
		}
		pm.Attachments = append(pm.Attachments, att)
		return
	}

	if cid != "" && strings.HasPrefix(mediaType, "image/") && *inlineTotal < maxInlineTotal {
		uri := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
		pm.Inline[cid] = uri
		*inlineTotal += len(data)
		return
	}

	switch mediaType {
	case "text/plain":
		if pm.TextBody == "" {
			pm.TextBody = DecodeCharset(data, params["charset"])
		}
	case "text/html":
		if pm.HTMLBody == "" {
			pm.HTMLBody = DecodeCharset(data, params["charset"])
		}
	}
}

// AttachmentNames joins attachment names for search indexing.
func AttachmentNames(pm *ParsedMail) string {
	if pm == nil || len(pm.Attachments) == 0 {
		return ""
	}
	names := make([]string, 0, len(pm.Attachments))
	for _, a := range pm.Attachments {
		names = append(names, a.Name)
	}
	return strings.Join(names, " ")
}

// ParseReceivedDate extracts the receiving timestamp from the last parseable Received header.
func ParseReceivedDate(h mail.Header) (time.Time, bool) {
	vals := h["Received"]
	for i := len(vals) - 1; i >= 0; i-- {
		v := vals[i]
		if j := strings.LastIndexByte(v, ';'); j >= 0 {
			if t, err := mail.ParseDate(strings.TrimSpace(v[j+1:])); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

var reservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SafeFilename replaces characters illegal on Windows/macOS, avoids reserved device names
// and trailing dots/spaces, then truncates to maxLen runes (default 60).
func SafeFilename(name string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 60
	}
	var sb strings.Builder
	for _, r := range name {
		if r == 0 || r == '\r' || r == '\n' || r == '\t' || r < 0x20 || strings.ContainsRune(`\/:*?"<>|`, r) {
			sb.WriteByte('_')
		} else {
			sb.WriteRune(r)
		}
	}
	out := strings.TrimSpace(sb.String())
	out = strings.TrimRight(out, ". ")
	if out == "" {
		return ""
	}
	stem := out
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if reservedNames[strings.ToUpper(strings.TrimSpace(stem))] {
		out = "_" + out
	}
	rr := []rune(out)
	if len(rr) > maxLen {
		out = string(rr[:maxLen])
	}
	return out
}

// EmlName mirrors build_eml_and_meta: "UID_YYYYMMDD_HHMMSS_主题.eml" where UID is zero-padded to 5 digits.
func EmlName(uid uint32, raw []byte) (string, EmlMeta) {
	meta := EmlMeta{}
	parts := []string{padUID(uid)}
	head, _ := SplitHeaderBody(raw)
	if len(head) > 0 && !bytes.HasSuffix(head, []byte("\r\n\r\n")) && !bytes.HasSuffix(head, []byte("\n\n")) {
		head = append(append([]byte{}, head...), "\r\n\r\n"...)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(head))
	if err == nil && msg != nil {
		if date := strings.TrimSpace(msg.Header.Get("Date")); date != "" {
			stamp := ""
			if t, e := mail.ParseDate(date); e == nil {
				stamp = t.Format("20060102_150405")
				meta.Date = t.Format("2006-01-02 15:04:05")
			} else {
				stamp = SafeFilename(strings.ReplaceAll(date, ",", ""), 24)
				meta.Date = date
			}
			if stamp != "" {
				parts = append(parts, stamp)
			}
		}
		subject := DecodeHeader(msg.Header.Get("Subject"))
		meta.Subject = strings.TrimSpace(subject)
		if meta.Subject != "" {
			if safe := SafeFilename(meta.Subject, 60); safe != "" {
				parts = append(parts, safe)
			}
		}
		meta.From = DecodeHeader(msg.Header.Get("From"))
	}
	return strings.Join(parts, "_") + ".eml", meta
}

func padUID(uid uint32) string {
	s := "00000" + itoa(int64(uid))
	return s[len(s)-5:]
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// HeaderFields returns BODY[HEADER.FIELDS (...)] style header bytes (including the final CRLF).
func HeaderFields(head []byte, fields []string, exclude bool) []byte {
	want := map[string]bool{}
	for _, f := range fields {
		want[strings.ToLower(strings.TrimSpace(f))] = true
	}
	lines := splitLines(head)
	type block struct {
		name string
		data []byte
	}
	var blocks []block
	for _, line := range lines {
		if len(line) == 0 {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && len(blocks) > 0 {
			blocks[len(blocks)-1].data = append(blocks[len(blocks)-1].data, line...)
			continue
		}
		colon := bytes.IndexByte(line, ':')
		name := ""
		if colon > 0 {
			name = strings.ToLower(strings.TrimSpace(string(line[:colon])))
		}
		blocks = append(blocks, block{name: name, data: append([]byte{}, line...)})
	}
	var out bytes.Buffer
	for _, b := range blocks {
		keep := want[b.name]
		if exclude {
			keep = !keep
		}
		if keep {
			out.Write(b.data)
		}
	}
	out.WriteString("\r\n")
	return out.Bytes()
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			out = append(out, b)
			break
		}
		out = append(out, b[:i+1])
		b = b[i+1:]
	}
	return out
}

// CountLines counts lines in a payload for BODYSTRUCTURE text parts.
func CountLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte("\n"))
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// FolderDisplay normalizes a folder path for display (forward slashes, no edge slashes).
func FolderDisplay(folder string) string {
	parts := strings.Split(strings.ReplaceAll(folder, "\\", "/"), "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			clean = append(clean, p)
		}
	}
	return strings.Join(clean, "/")
}

// BaseName returns the final element of a zip entry path.
func BaseName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	return filepath.Base(name)
}

// ReceivedDateString extracts the receipt timestamp from Received headers as "YYYY-MM-DD HH:MM:SS".
func ReceivedDateString(raw []byte) string {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || msg == nil {
		return ""
	}
	if t, ok := ParseReceivedDate(msg.Header); ok {
		return t.Format("2006-01-02 15:04:05")
	}
	return ""
}

// ReadHeader parses only the header block of a raw message.
func ReadHeader(raw []byte) mail.Header {
	head, _ := SplitHeaderBody(raw)
	if !bytes.HasSuffix(head, []byte("\r\n\r\n")) && !bytes.HasSuffix(head, []byte("\n\n")) {
		head = append(append([]byte{}, head...), "\r\n\r\n"...)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(head))
	if err != nil || msg == nil {
		return mail.Header{}
	}
	return msg.Header
}

var reArchivePrefix = regexp.MustCompile(`^\d{3,}_`)

// NormalizeArchiveFolder converts a zip entry path (e.g. "001_收件箱/a.eml" or
// "005_其他文件夹_公司相关/a.eml") into the display folder path used by browse and profiles.
func NormalizeArchiveFolder(entryName string) string {
	norm := strings.ReplaceAll(entryName, "\\", "/")
	dir := ""
	if i := strings.LastIndex(norm, "/"); i >= 0 {
		dir = strings.Trim(norm[:i], "/")
	}
	if dir == "" {
		return "未分类"
	}
	first, rest, hasRest := strings.Cut(dir, "/")
	base := reArchivePrefix.ReplaceAllString(first, "")
	if strings.HasPrefix(base, "其他文件夹_") {
		base = "其他文件夹/" + base[len("其他文件夹_"):]
	}
	if hasRest && rest != "" {
		base = base + "/" + rest
	}
	if base == "" {
		return "未分类"
	}
	return base
}

var _ = textproto.MIMEHeader{}
