package foxmailenv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

const (
	winRecConfigBlockSpan  = 2048
	winRecHeaderLen        = 20
	winRecRecordHeaderLen  = 12
	winRecTrailerLen       = 8
	winRecStringType       = 256
	winRecUTF16StringType  = 8
	winRecConfigBlockStart = 128
)

var (
	winRecConfigBlocks = [...]int{winRecConfigBlockStart, 2304}
	// ErrWindowsEmailTooLong means the account email cannot fit the fixed 2 KB config blocks.
	ErrWindowsEmailTooLong = errors.New("邮箱地址过长，无法写入 Foxmail 账号模板配置块")
)

func recStringValue(s string) []byte {
	out := make([]byte, 4+len(s))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(s)))
	copy(out[4:], s)
	return out
}

func recUTF16Value(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 4+len(units)*2)
	binary.LittleEndian.PutUint32(out[:4], uint32(len(units)))
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[4+i*2:], u)
	}
	return out
}

func buildRecRecord(key string, typ uint32, value []byte) []byte {
	size := winRecRecordHeaderLen + len(key) + len(value)
	out := make([]byte, size)
	binary.LittleEndian.PutUint32(out[0:4], uint32(size))
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(key)))
	copy(out[8:8+len(key)], key)
	binary.LittleEndian.PutUint32(out[8+len(key):12+len(key)], typ)
	copy(out[12+len(key):], value)
	return out
}

func localPartOfEmail(email string) string {
	if i := strings.IndexByte(email, '@'); i > 0 {
		return email[:i]
	}
	return email
}

// rewriteWindowsRecConfigBlock rewrites the identity fields in one Foxmail config block.
// The block stays at its original offset and must fit within winRecConfigBlockSpan bytes.
func rewriteWindowsRecConfigBlock(rec []byte, start int, accountName string) ([]byte, error) {
	if start < 0 || start+winRecHeaderLen > len(rec) {
		return nil, fmt.Errorf("Foxmail 配置块偏移异常：%d", start)
	}
	if (rec[start] != 0xf7 && rec[start] != 0xf4) || rec[start+1] != 0xea {
		return nil, fmt.Errorf("Foxmail 配置块标识异常：%d", start)
	}
	dlen := int(binary.LittleEndian.Uint32(rec[start+12 : start+16]))
	count := int(binary.LittleEndian.Uint32(rec[start+16 : start+20]))
	if dlen < winRecTrailerLen {
		return nil, fmt.Errorf("Foxmail 配置块长度异常：%d", dlen)
	}
	dataEnd := start + winRecHeaderLen + dlen
	if dataEnd > len(rec) {
		return nil, fmt.Errorf("Foxmail 配置块超出文件范围：%d", dlen)
	}
	if dataEnd > start+winRecConfigBlockSpan {
		return nil, ErrWindowsEmailTooLong
	}
	recordsEnd := dataEnd - winRecTrailerLen
	pos := start + winRecHeaderLen
	records := make([][]byte, 0, count)
	seen := map[string]int{}
	local := localPartOfEmail(accountName)

	for i := 0; i < count; i++ {
		if pos+winRecRecordHeaderLen > recordsEnd {
			return nil, fmt.Errorf("Foxmail 配置记录被截断：块 %d 第 %d 条", start, i)
		}
		size := int(binary.LittleEndian.Uint32(rec[pos : pos+4]))
		klen := int(binary.LittleEndian.Uint32(rec[pos+4 : pos+8]))
		if size < winRecRecordHeaderLen+klen || pos+size > recordsEnd {
			return nil, fmt.Errorf("Foxmail 配置记录长度异常：块 %d 第 %d 条", start, i)
		}
		key := string(rec[pos+8 : pos+8+klen])
		typ := binary.LittleEndian.Uint32(rec[pos+8+klen : pos+12+klen])
		raw := rec[pos : pos+size]
		switch key {
		case "Account", "Email", "ReplyEmail":
			if typ != winRecStringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			raw = buildRecRecord(key, typ, recStringValue(accountName))
			seen[key]++
		case "SenderName":
			if typ != winRecUTF16StringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			raw = buildRecRecord(key, typ, recUTF16Value(accountName))
			seen[key]++
		case "ReplySignature", "Signature":
			if typ != winRecUTF16StringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			raw = buildRecRecord(key, typ, recUTF16Value(local))
			seen[key]++
		}
		records = append(records, raw)
		pos += size
	}
	if pos != recordsEnd {
		return nil, fmt.Errorf("Foxmail 配置块尾部长度不一致：块 %d", start)
	}
	for _, key := range []string{"Account", "Email", "ReplyEmail", "SenderName"} {
		if seen[key] == 0 {
			return nil, fmt.Errorf("Foxmail 配置块缺少字段：%s", key)
		}
	}
	newDlen := winRecTrailerLen
	for _, r := range records {
		newDlen += len(r)
	}
	if winRecHeaderLen+newDlen > winRecConfigBlockSpan {
		return nil, ErrWindowsEmailTooLong
	}
	out := make([]byte, winRecConfigBlockSpan)
	copy(out[:winRecHeaderLen], rec[start:start+winRecHeaderLen])
	binary.LittleEndian.PutUint32(out[12:16], uint32(newDlen))
	off := winRecHeaderLen
	for _, r := range records {
		copy(out[off:], r)
		off += len(r)
	}
	copy(out[off:], rec[recordsEnd:dataEnd])
	return out, nil
}

// rewriteWindowsRec0Email rewrites the two account config blocks in Account.rec0 to use
// the original mailbox address and local-part signature. It returns ErrWindowsEmailTooLong
// when the address cannot fit the fixed 2 KB block regions.
func rewriteWindowsRec0Email(rec []byte, accountName string) ([]byte, error) {
	if len(rec) < winTemplateRec0Size {
		return nil, fmt.Errorf("Account.rec0 大小异常：%d", len(rec))
	}
	out := append([]byte(nil), rec...)
	for _, start := range winRecConfigBlocks {
		block, err := rewriteWindowsRecConfigBlock(rec, start, accountName)
		if err != nil {
			return nil, err
		}
		copy(out[start:start+winRecConfigBlockSpan], block)
	}
	return out, nil
}

func accountEmailFromRec0(rec []byte) string {
	start := winRecConfigBlockStart
	if start+winRecHeaderLen > len(rec) {
		return ""
	}
	dlen := int(binary.LittleEndian.Uint32(rec[start+12 : start+16]))
	count := int(binary.LittleEndian.Uint32(rec[start+16 : start+20]))
	if dlen < winRecTrailerLen {
		return ""
	}
	recordsEnd := start + winRecHeaderLen + dlen - winRecTrailerLen
	pos := start + winRecHeaderLen
	for i := 0; i < count && pos+winRecRecordHeaderLen <= recordsEnd; i++ {
		size := int(binary.LittleEndian.Uint32(rec[pos : pos+4]))
		klen := int(binary.LittleEndian.Uint32(rec[pos+4 : pos+8]))
		if size < winRecRecordHeaderLen+klen || pos+size > recordsEnd {
			return ""
		}
		key := string(rec[pos+8 : pos+8+klen])
		if key == "Account" {
			typ := binary.LittleEndian.Uint32(rec[pos+8+klen : pos+12+klen])
			val := rec[pos+12+klen : pos+size]
			if typ != winRecStringType || len(val) < 4 {
				return ""
			}
			n := int(binary.LittleEndian.Uint32(val[:4]))
			if n < 0 || 4+n > len(val) {
				return ""
			}
			return string(val[4 : 4+n])
		}
		pos += size
	}
	return ""
}
