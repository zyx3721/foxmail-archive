package mailparse

import (
	"bytes"
	"strings"
	"testing"
)

func TestDecodeHeaderEncodedAndRawGBK(t *testing.T) {
	if got := DecodeHeader("=?UTF-8?B?5rWL6K+V5Li76aKY?="); got != "测试主题" {
		t.Fatalf("quoted encoded word: %q", got)
	}
	// Raw GBK header bytes (not RFC 2047 encoded).
	gbk := []byte{0xd6, 0xd0, 0xce, 0xc4, 0xd6, 0xf7, 0xcc, 0xe2} // 中文主题 in GBK
	if got := DecodeHeader(string(gbk)); got != "中文主题" {
		t.Fatalf("raw GBK header: %q", got)
	}
}

func TestSafeFilename(t *testing.T) {
	if got := SafeFilename(`a/b:c*d?"e<f>g|h`, 60); got != "a_b_c_d__e_f_g_h" {
		t.Fatalf("illegal chars: %q", got)
	}
	if got := SafeFilename("CON", 60); got != "_CON" {
		t.Fatalf("reserved name: %q", got)
	}
	if got := SafeFilename("hello. . ", 60); got != "hello" {
		t.Fatalf("trailing dots: %q", got)
	}
	long := strings.Repeat("中", 100)
	if got := SafeFilename(long, 60); len([]rune(got)) != 60 {
		t.Fatalf("truncate length: %d", len([]rune(got)))
	}
}

func TestEmlNameAndMeta(t *testing.T) {
	raw := "From: =?UTF-8?B?5byg5LiJ?= <zhangsan@example.com>\r\n" +
		"To: a@b.com\r\n" +
		"Subject: =?UTF-8?B?5rWL6K+V5Li76aKY?=\r\n" +
		"Date: Mon, 21 Dec 2026 10:30:00 +0800\r\n" +
		"Message-ID: <abc@example.com>\r\n\r\nhello"
	name, meta := EmlName(12, []byte(raw))
	if !strings.HasPrefix(name, "00012_20261221_103000_") || !strings.HasSuffix(name, ".eml") {
		t.Fatalf("unexpected eml name: %s", name)
	}
	if meta.Subject != "测试主题" || meta.From == "" || meta.Date == "" {
		t.Fatalf("unexpected meta: %+v", meta)
	}
}

func TestParseMailMultipartAndAttachment(t *testing.T) {
	raw := "From: =?UTF-8?B?5byg5LiJ?= <zhangsan@example.com>\r\n" +
		"To: lisi@example.com\r\n" +
		"Subject: =?UTF-8?B?5rWL6K+V5Li76aKY?=\r\n" +
		"Date: Mon, 21 Dec 2026 10:30:00 +0800\r\n" +
		"Message-ID: <abc@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"BOUND\"\r\n\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"5L2g5aW9\r\n" +
		"--BOUND\r\n" +
		"Content-Type: application/pdf; name=\"report.pdf\"\r\n" +
		"Content-Disposition: attachment; filename=\"report.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--BOUND--\r\n"
	pm := Parse([]byte(raw))
	if pm.Subject != "测试主题" {
		t.Fatalf("subject: %q", pm.Subject)
	}
	if pm.TextBody != "你好" {
		t.Fatalf("text: %q", pm.TextBody)
	}
	if len(pm.Attachments) != 1 || pm.Attachments[0].Name != "report.pdf" || pm.Attachments[0].Size != 8 {
		t.Fatalf("attachments: %+v", pm.Attachments)
	}
	if AttachmentNames(pm) != "report.pdf" {
		t.Fatalf("attachment names: %q", AttachmentNames(pm))
	}
	if !strings.Contains(pm.From, "zhangsan@example.com") {
		t.Fatalf("from: %q", pm.From)
	}
	att, err := ExtractAttachment([]byte(raw), 0)
	if err != nil {
		t.Fatalf("extract attachment: %v", err)
	}
	if att.Name != "report.pdf" || string(att.Data) != "%PDF-1.4" {
		t.Fatalf("extracted attachment: %+v", att)
	}
	if _, err := ExtractAttachment([]byte(raw), 1); err == nil {
		t.Fatal("expected out-of-range attachment error")
	}
}

func TestParseInlineImageWithCIDNotAttachment(t *testing.T) {
	raw := "From: a@b.com\r\n" +
		"To: c@d.com\r\n" +
		"Subject: inline\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=\"B\"\r\n\r\n" +
		"--B\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><body><img src=\"cid:img1@test\"></body></html>\r\n" +
		"--B\r\n" +
		"Content-Type: image/jpeg; name=\"8AC.jpg\"\r\n" +
		"Content-Disposition: attachment; filename=\"8AC.jpg\"\r\n" +
		"Content-ID: <img1@test>\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"/9j/4AAQSkZJRg==\r\n" +
		"--B--\r\n"
	pm := Parse([]byte(raw))
	if len(pm.Attachments) != 0 {
		t.Fatalf("inline image misclassified as attachment: %+v", pm.Attachments)
	}
	if strings.Contains(pm.HTMLBody, "cid:img1@test") || !strings.Contains(pm.HTMLBody, "data:image/jpeg;base64,") {
		t.Fatalf("inline image not embedded in HTML: %q", pm.HTMLBody)
	}
	if _, err := ExtractAttachment([]byte(raw), 0); err == nil {
		t.Fatal("inline image should not be downloadable as attachment")
	}
}

func TestStripHTMLAndNormalizeFolder(t *testing.T) {
	got := StripHTML(`<html><style>.a{color:red}</style><body><p>你好&nbsp;<b>世界</b></p><script>x()</script></body></html>`)
	if !strings.Contains(got, "你好") || !strings.Contains(got, "世界") || strings.Contains(got, "color:red") || strings.Contains(got, "x()") {
		t.Fatalf("strip html: %q", got)
	}
	cases := map[string]string{
		"001_收件箱/00001_a.eml":        "收件箱",
		"005_其他文件夹_公司相关/00001_a.eml": "其他文件夹/公司相关",
		"00002_其他文件夹_公司相关/sub/a.eml": "其他文件夹/公司相关/sub",
		"root.eml": "未分类",
	}
	for in, want := range cases {
		if got := NormalizeArchiveFolder(in); got != want {
			t.Errorf("NormalizeArchiveFolder(%q)=%q want %q", in, got, want)
		}
	}
}

func TestHeaderFields(t *testing.T) {
	head := []byte("From: a@b.com\r\nTo: c@d.com\r\nSubject: hi\r\n\r\n")
	got := string(HeaderFields(head, []string{"from", "subject"}, false))
	if !strings.Contains(got, "From: a@b.com") || !strings.Contains(got, "Subject: hi") || strings.Contains(got, "To:") {
		t.Fatalf("header fields: %q", got)
	}
	got2 := string(HeaderFields(head, []string{"to"}, true))
	if strings.Contains(got2, "To:") || !bytes.Contains([]byte(got2), []byte("From:")) {
		t.Fatalf("header fields not: %q", got2)
	}
}
