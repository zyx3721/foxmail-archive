//go:build windows

package foxmailenv

import "testing"

func TestExtractWinPath(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`"D:\软件\Foxmail\Foxmail.exe",0`, `D:\软件\Foxmail\Foxmail.exe`},
		{`D:\软件\Foxmail\uninst.exe /S`, `D:\软件\Foxmail\uninst.exe`},
		{`D:\Program Files\Foxmail\Foxmail.exe,0`, `D:\Program Files\Foxmail\Foxmail.exe`},
		{`"D:\Program Files\Foxmail\uninst.exe" /S`, `D:\Program Files\Foxmail\uninst.exe`},
		{`D:\Foxmail`, `D:\Foxmail`},
		{`D:\My Apps\Foxmail\`, `D:\My Apps\Foxmail`},
		{"  \"D:\\Foxmail\\\"  ", `D:\Foxmail`},
	}
	for _, tc := range cases {
		if got := extractWinPath(tc.raw); got != tc.want {
			t.Errorf("extractWinPath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
