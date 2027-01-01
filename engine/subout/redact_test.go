package subout

import (
	"context"
	"testing"
)

// 订阅 URL 的 token 不能进日志/UI。这里锁住三件事：URL 里的 query 被抹掉、
// 没有 URL 形态的裸参数也被抹掉、以及重复调用结果不变（多个出口都会调一次）。
func TestScrubURLsHidesCredentials(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "订阅 URL 的 token",
			in:   "订阅「my-sub」拉取失败：Get \"https://sub.example.com/clash?token=SECRET123\": dial tcp: i/o timeout",
			want: "订阅「my-sub」拉取失败：Get \"https://sub.example.com/clash?[redacted]\": dial tcp: i/o timeout",
		},
		{
			name: "userinfo 里的账号密码",
			in:   "https://user:pass@sub.example.com/a.yaml",
			want: "https://sub.example.com/a.yaml",
		},
		{
			name: "没有 URL 形态的裸参数",
			in:   "请求带了 password=hunter2 这个参数",
			want: "请求带了 password=[redacted] 这个参数",
		},
		{
			name: "句尾标点：裸参数规则先吃掉标点（与桌面版 redact.go 行为一致）",
			in:   "详见 https://example.com/sub?token=abc.",
			want: "详见 https://example.com/sub?[redacted]",
		},
		{
			name: "普通文本不动",
			in:   "订阅模式：共 123 条，可用 63 条",
			want: "订阅模式：共 123 条，可用 63 条",
		},
	}
	for _, c := range cases {
		if got := ScrubURLs(c.in); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

func TestScrubURLsIsIdempotent(t *testing.T) {
	in := "Get \"https://sub.example.com/a.yaml?token=SECRET123\": timeout; password=hunter2"
	once := ScrubURLs(in)
	if twice := ScrubURLs(once); twice != once {
		t.Errorf("重复脱敏改变了文本:\n once  %q\n twice %q", once, twice)
	}
}

// 明文 http 的订阅地址等于把 token 明文过网，必须拒绝；https 与内置分片源不受影响。
func TestRequireHTTPS(t *testing.T) {
	ok := []string{
		"https://sub.example.com/clash?token=x",
		"  HTTPS://sub.example.com/clash  ",
		CountryURL("JP"), // 内置按国家分片源本来就是 https
	}
	for _, s := range ok {
		if err := RequireHTTPS(s); err != nil {
			t.Errorf("RequireHTTPS(%q) = %v，期望通过", s, err)
		}
	}
	bad := []string{
		"http://sub.example.com/clash?token=x",
		"ftp://sub.example.com/clash",
		"sub.example.com/clash",
		"",
	}
	for _, s := range bad {
		if err := RequireHTTPS(s); err == nil {
			t.Errorf("RequireHTTPS(%q) 通过，期望被拒绝", s)
		}
	}
}

// Fetch 是导出的拉取入口，也必须挡住明文地址（哪怕调用方自己带了 dialer）。
func TestFetchRejectsPlaintext(t *testing.T) {
	called := false
	_, err := Fetch(nil, "http://sub.example.com/clash?token=x", //nolint:staticcheck // ctx 未用到
		func(_ context.Context, _ string) ([]byte, error) {
			called = true
			return nil, nil
		})
	if err == nil {
		t.Fatal("Fetch 接受了明文 http")
	}
	if called {
		t.Fatal("被拒绝的地址仍然调用了 dialer")
	}
}
