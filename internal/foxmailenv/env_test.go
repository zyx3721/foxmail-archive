package foxmailenv

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFMStorageListByteOps(t *testing.T) {
	if !IsWindows {
		t.Skip("FMStorage.list 仅在 Windows 平台生效")
	}
	root := t.TempDir()
	path := StorageListPath(root)
	first := []byte("Storage\\old@sunline.cn\\")
	comment := append([]byte("# "), []byte{0xd6, 0xd0, 0xce, 0xc4}...) // GBK bytes must stay untouched
	keep := []byte("Storage\\keep@sunline.cn\\")
	raw := append(append(append(append([]byte{}, first...), []byte("\r\n")...), comment...), []byte("\r\n")...)
	raw = append(raw, keep...)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	ok, msg := RegisterAccount(root, "new@sunline.cn")
	if !ok {
		t.Fatalf("register failed: %s", msg)
	}
	got, _ := os.ReadFile(path)
	entry := []byte("Storage\\new@sunline.cn\\")
	want := append(append(append([]byte{}, raw...), []byte("\r\n")...), entry...) // joined with EOL, no trailing newline preserved
	if !bytes.Equal(got, want) {
		t.Fatalf("register bytes mismatch:\n got=%q\nwant=%q", got, want)
	}
	if ok2, _ := RegisterAccount(root, "NEW@sunline.cn"); ok2 {
		t.Fatal("duplicate email should not be registered")
	}

	ok, msg = UnregisterAccount(root, "old@sunline.cn")
	if !ok {
		t.Fatalf("unregister failed: %s", msg)
	}
	got, _ = os.ReadFile(path)
	rest := append(append(append([]byte{}, comment...), []byte("\r\n")...), keep...)
	rest = append(rest, []byte("\r\n")...)
	rest = append(rest, entry...)
	if !bytes.Equal(got, rest) {
		t.Fatalf("unregister bytes mismatch:\n got=%q\nwant=%q", got, rest)
	}
	if ok, _ := UnregisterAccount(root, "missing@sunline.cn"); ok {
		t.Fatal("missing email should not report hit")
	}
}

func TestFMStorageListTrailingNewlinePreserved(t *testing.T) {
	if !IsWindows {
		t.Skip("FMStorage.list 仅在 Windows 平台生效")
	}
	root := t.TempDir()
	path := StorageListPath(root)
	orig := []byte("Storage\\a@sunline.cn\\\r\n")
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, msg := RegisterAccount(root, "b@sunline.cn"); !ok {
		t.Fatalf("register failed: %s", msg)
	}
	got, _ := os.ReadFile(path)
	want := []byte("Storage\\a@sunline.cn\\\r\nStorage\\b@sunline.cn\\\r\n")
	if !bytes.Equal(got, want) {
		t.Fatalf("trailing newline handling mismatch:\n got=%q\nwant=%q", got, want)
	}
	if ok, msg := UnregisterAccount(root, "a@sunline.cn"); !ok {
		t.Fatalf("unregister failed: %s", msg)
	}
	got, _ = os.ReadFile(path)
	want = []byte("Storage\\b@sunline.cn\\\r\n")
	if !bytes.Equal(got, want) {
		t.Fatalf("unregister trailing mismatch:\n got=%q\nwant=%q", got, want)
	}
}

func TestSafeAccountName(t *testing.T) {
	if _, err := SafeAccountName("../evil"); err == nil {
		t.Fatal("path traversal must be rejected")
	}
	if _, err := SafeAccountName(".hidden"); err == nil {
		t.Fatal("hidden name must be rejected")
	}
	if n, err := SafeAccountName("zhangsan@sunline.cn"); err != nil || n != "zhangsan@sunline.cn" {
		t.Fatalf("valid name rejected: %q %v", n, err)
	}
}

func TestMovePathAcrossDirs(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "src")
	dst := filepath.Join(base, "dst")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MovePath(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source should be gone after move")
	}
	data, err := os.ReadFile(filepath.Join(dst, "sub", "a.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("moved content: %q %v", data, err)
	}
}

func TestFMStorageListUTF16LE(t *testing.T) {
	if !IsWindows {
		t.Skip("FMStorage.list 仅在 Windows 平台生效")
	}
	root := t.TempDir()
	path := StorageListPath(root)
	lineOld := encodeUTF16(`Storage\old@sunline.cn\`, false)
	lineKeep := encodeUTF16(`Storage\keep@sunline.cn\`, false)
	crlf := []byte{0x0d, 0x00, 0x0a, 0x00}
	raw := append([]byte{0xff, 0xfe}, lineOld...)
	raw = append(raw, crlf...)
	raw = append(raw, lineKeep...)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	reg := ListRegistered(root)
	if !reg["old@sunline.cn"] || !reg["keep@sunline.cn"] {
		t.Fatalf("ListRegistered failed for UTF-16LE: %v", reg)
	}
	if email := LineEmail(append([]byte{0xff, 0xfe}, lineOld...)); email != "old@sunline.cn" {
		t.Fatalf("LineEmail UTF-16LE = %q", email)
	}
	if ok, _ := RegisterAccount(root, "OLD@sunline.cn"); ok {
		t.Fatal("duplicate UTF-16LE email should not be registered")
	}
	if ok, msg := RegisterAccount(root, "new@sunline.cn"); !ok {
		t.Fatalf("UTF-16LE register failed: %s", msg)
	}
	lineNew := encodeUTF16(`Storage\new@sunline.cn\`, false)
	want := append(append([]byte{}, raw...), crlf...)
	want = append(want, lineNew...)
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, want) {
		t.Fatalf("UTF-16LE register bytes mismatch:\n got=%x\nwant=%x", got, want)
	}

	if ok, msg := UnregisterAccount(root, "old@sunline.cn"); !ok {
		t.Fatalf("UTF-16LE unregister failed: %s", msg)
	}
	want = append([]byte{0xff, 0xfe}, lineKeep...)
	want = append(want, crlf...)
	want = append(want, lineNew...)
	got, _ = os.ReadFile(path)
	if !bytes.Equal(got, want) {
		t.Fatalf("UTF-16LE unregister bytes mismatch:\n got=%x\nwant=%x", got, want)
	}
	if ok, _ := UnregisterAccount(root, "old@sunline.cn"); ok {
		t.Fatal("removed UTF-16LE email should not report hit again")
	}
}
