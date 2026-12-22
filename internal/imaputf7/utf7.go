// Package imaputf7 implements IMAP modified UTF-7 (RFC 3501 section 5.1.3).
package imaputf7

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

// Encode converts a UTF-8 string into IMAP modified UTF-7.
func Encode(s string) string {
	if s == "" {
		return ""
	}
	var out strings.Builder
	var buf []rune
	flush := func() {
		if len(buf) == 0 {
			return
		}
		u := utf16.Encode(buf)
		raw := make([]byte, 0, len(u)*2)
		for _, v := range u {
			raw = append(raw, byte(v>>8), byte(v))
		}
		b64 := base64.StdEncoding.EncodeToString(raw)
		b64 = strings.TrimRight(b64, "=")
		b64 = strings.ReplaceAll(b64, "/", ",")
		out.WriteString("&")
		out.WriteString(b64)
		out.WriteString("-")
		buf = buf[:0]
	}
	for _, r := range s {
		if r >= 0x20 && r <= 0x7E {
			flush()
			if r == '&' {
				out.WriteString("&-")
			} else {
				out.WriteRune(r)
			}
		} else {
			buf = append(buf, r)
		}
	}
	flush()
	return out.String()
}

// Decode converts IMAP modified UTF-7 back to UTF-8.
func Decode(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '&' {
			out.WriteByte(s[i])
			i++
			continue
		}
		j := strings.IndexByte(s[i:], '-')
		if j < 0 {
			out.WriteString(s[i:])
			break
		}
		j += i
		if j == i+1 {
			out.WriteByte('&')
			i = j + 1
			continue
		}
		payload := strings.ReplaceAll(s[i+1:j], ",", "/")
		if pad := len(payload) % 4; pad != 0 {
			payload += strings.Repeat("=", 4-pad)
		}
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(raw)%2 != 0 {
			out.WriteString(s[i : j+1])
			i = j + 1
			continue
		}
		u := make([]uint16, len(raw)/2)
		for k := range u {
			u[k] = uint16(raw[2*k])<<8 | uint16(raw[2*k+1])
		}
		out.WriteString(string(utf16.Decode(u)))
		i = j + 1
	}
	return out.String()
}
