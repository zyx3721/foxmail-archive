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

const (
	// Foxmail ignores initial generated Account.rec0 blocks larger than the embedded template
	// and leaves the account disabled, so generated blocks must stay within this data length.
	winRecInitialMaxDlen = 1982
)

// winRecDropOrder lists optional default-off records that real Foxmail accounts commonly omit.
// They are dropped only as needed to make room for longer mailbox identities.
var winRecDropOrder = []string{
	"AutoBCCEmail", "AutoCCEmail", "AutoBCC", "AutoCC",
	"RequestReceipt", "stationery", "ESMTPAccountKey", "SmtpPassword",
	"SyncDeleteClientMails", "SignCertHash", "Seperator", "HasBoxMapping",
}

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

// winRecIdentity holds identity fields written into one Foxmail config block.
type winRecIdentity struct {
	Account    string
	Email      string
	ReplyEmail string
	SenderName string
	ReplySig   string
	Signature  string
}

func identityForAccount(accountName, signature string) winRecIdentity {
	return winRecIdentity{
		Account: accountName, Email: accountName, ReplyEmail: accountName,
		SenderName: accountName, ReplySig: signature, Signature: signature,
	}
}

// rewriteWindowsRecConfigBlock rewrites the identity fields in one Foxmail config block.
// The block stays at its original offset and must fit within winRecConfigBlockSpan bytes.
func rewriteWindowsRecConfigBlock(rec []byte, start int, accountName string) ([]byte, error) {
	return rewriteWindowsRecConfigBlockWith(rec, start, identityForAccount(accountName, localPartOfEmail(accountName)), nil)
}

func rewriteWindowsRecConfigBlockWith(rec []byte, start int, id winRecIdentity, drop map[string]bool) ([]byte, error) {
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
		if drop[key] {
			pos += size
			continue
		}
		switch key {
		case "Account", "Email", "ReplyEmail":
			if typ != winRecStringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			val := id.Email
			if key == "Account" {
				val = id.Account
			} else if key == "ReplyEmail" {
				val = id.ReplyEmail
			}
			raw = buildRecRecord(key, typ, recStringValue(val))
			seen[key]++
		case "SenderName":
			if typ != winRecUTF16StringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			raw = buildRecRecord(key, typ, recUTF16Value(id.SenderName))
			seen[key]++
		case "ReplySignature":
			if typ != winRecUTF16StringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			raw = buildRecRecord(key, typ, recUTF16Value(id.ReplySig))
			seen[key]++
		case "Signature":
			if typ != winRecUTF16StringType {
				return nil, fmt.Errorf("Foxmail 字段类型异常：%s", key)
			}
			raw = buildRecRecord(key, typ, recUTF16Value(id.Signature))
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
	if winRecHeaderLen+newDlen > winRecConfigBlockSpan || newDlen > winRecInitialMaxDlen {
		return nil, ErrWindowsEmailTooLong
	}
	out := make([]byte, winRecConfigBlockSpan)
	copy(out[:winRecHeaderLen], rec[start:start+winRecHeaderLen])
	// The block header stores the data length twice (offset 3 and offset 12);
	// Foxmail rejects the account when these copies disagree after length changes.
	binary.LittleEndian.PutUint32(out[3:7], uint32(newDlen))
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
	return rewriteWindowsRec0Identity(rec, identityForAccount(accountName, localPartOfEmail(accountName)), 0)
}

func dropKeySet(count int) map[string]bool {
	if count <= 0 {
		return nil
	}
	if count > len(winRecDropOrder) {
		count = len(winRecDropOrder)
	}
	drop := make(map[string]bool, count)
	for i := 0; i < count; i++ {
		drop[winRecDropOrder[i]] = true
	}
	return drop
}

func rewriteWindowsRec0Identity(rec []byte, id winRecIdentity, dropCount int) ([]byte, error) {
	if len(rec) < winTemplateRec0Size {
		return nil, fmt.Errorf("Account.rec0 大小异常：%d", len(rec))
	}
	drop := dropKeySet(dropCount)
	out := append([]byte(nil), rec...)
	for _, start := range winRecConfigBlocks {
		block, err := rewriteWindowsRecConfigBlockWith(rec, start, id, drop)
		if err != nil {
			return nil, err
		}
		copy(out[start:start+winRecConfigBlockSpan], block)
	}
	return out, nil
}

// resolveWindowsRec0Identity keeps the original mailbox identity in as many fields as possible.
// It first drops optional default-off records to fit the initial 1982-byte config ceiling;
// only extremely long addresses fall back to an internal alias for IMAP login while
// Email/ReplyEmail/SenderName still display the original address when space allows.
func resolveWindowsRec0Identity(rec []byte, accountName string) (loginEmail string, rewritten []byte, err error) {
	var lastErr error
	local := localPartOfEmail(accountName)
	for drop := 0; drop <= len(winRecDropOrder); drop++ {
		out, e := rewriteWindowsRec0Identity(rec, identityForAccount(accountName, local), drop)
		if e == nil {
			return accountName, out, nil
		}
		if !errors.Is(e, ErrWindowsEmailTooLong) {
			return "", nil, e
		}
		lastErr = e
	}
	alias := WindowsImapLoginEmail(accountName)
	aliasLocal := strings.TrimSuffix(alias, "@"+winTemplateDomain)
	if len(alias) != len(winTemplateEmail) || len(aliasLocal) != len(winTemplateLocal) {
		return "", nil, errors.New("账号别名长度异常")
	}
	candidates := []winRecIdentity{
		{Account: alias, Email: accountName, ReplyEmail: accountName, SenderName: accountName},
		{Account: alias, Email: accountName, ReplyEmail: alias, SenderName: accountName},
		{Account: alias, Email: alias, ReplyEmail: alias, SenderName: accountName},
		{Account: alias, Email: accountName, ReplyEmail: alias, SenderName: alias},
		{Account: alias, Email: alias, ReplyEmail: alias, SenderName: alias},
	}
	for _, id := range candidates {
		id.ReplySig, id.Signature = aliasLocal, aliasLocal
		for drop := 0; drop <= len(winRecDropOrder); drop++ {
			out, e := rewriteWindowsRec0Identity(rec, id, drop)
			if e == nil {
				return alias, out, nil
			}
			if !errors.Is(e, ErrWindowsEmailTooLong) {
				return "", nil, e
			}
			lastErr = e
		}
	}
	return "", nil, lastErr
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
