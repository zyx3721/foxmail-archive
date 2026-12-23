package imapclient

import "testing"

func TestFolderDisplayName(t *testing.T) {
	cases := []struct {
		serverPath, title, want string
	}{
		{"INBOX", "收件箱", "收件箱"},
		{"Drafts", "草稿", "草稿箱"},
		{"Sent Messages", "已发送", "已发送"},
		{"Deleted Messages", "已删除", "已删除"},
		{"Junk", "Junk", "垃圾邮件"},
		{"&g0l6Pw-", "草稿", "草稿"},
		{"VPN&Uhte+k4ObOiVAA-", "VPN创建与注销", "VPN创建与注销"},
		{"", "", "未命名"},
	}
	for _, c := range cases {
		if got := FolderDisplayName(c.serverPath, c.title); got != c.want {
			t.Fatalf("FolderDisplayName(%q, %q) = %q, want %q", c.serverPath, c.title, got, c.want)
		}
	}
}
