package imaputf7

import "testing"

func TestRoundTrip(t *testing.T) {
	cases := []string{
		"INBOX",
		"Sent Messages",
		"收件箱",
		"其他文件夹/公司相关",
		"R&D",
		"A&B",
		"已发送",
	}
	for _, c := range cases {
		enc := Encode(c)
		dec := Decode(enc)
		if dec != c {
			t.Errorf("roundtrip %q -> %q -> %q", c, enc, dec)
		}
	}
}

func TestKnownEncoding(t *testing.T) {
	// "收件箱" in modified UTF-7.
	if got := Encode("收件箱"); got != "&ZTZO9nux-" {
		t.Fatalf("unexpected encoding: %s", got)
	}
	if got := Encode("A&B"); got != "A&-B" {
		t.Fatalf("unexpected ampersand encoding: %s", got)
	}
	if got := Decode("&ZTZO9nux-"); got != "收件箱" {
		t.Fatalf("unexpected decoding: %s", got)
	}
}
