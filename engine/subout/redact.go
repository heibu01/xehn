package subout

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// 订阅地址把凭据放在 query 里（`?token=…`），而 Go 的 http 错误会把整条 URL
// 原样带进 error。这些文本会流向 VpnLog（落盘 + logcat + 「分享日志」导出），
// 用户提 issue 时就是整段贴出来。所以凡可能带 URL 的文本，在写日志和回 UI
// 之前都必须过一遍 ScrubURLs。

var urlInText = regexp.MustCompile(`https?://[^\s"'<>]+`)

// credentialParam 兜住 URL 正则匹配不到的裸参数片段：域名里有空格之类会让整条
// 地址匹配失败，`token=…` 却仍然留在文本里。
var credentialParam = regexp.MustCompile(
	`(?i)\b(token|password|passwd|secret|api[_-]?key|access[_-]?token)=[^\s&"']+`)

// redactURL 保留 scheme / host / path（排障要看拉的是哪个域名的哪条路径），
// 丢掉 userinfo、query、fragment —— 凭据只可能出现在这三处。
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[redacted-url]"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	out := u.String()
	if strings.Contains(raw, "?") {
		out += "?[redacted]"
	}
	return out
}

// ScrubURLs 把文本里每条 URL 换成脱敏形式，并把裸凭据参数打成 `=[redacted]`。
//
// 幂等：已经脱敏过的文本再跑一遍结果不变，所以调用方可以放心地在多个出口
// （日志、JSON 错误、落盘）重复调用。
func ScrubURLs(text string) string {
	text = credentialParam.ReplaceAllString(text, "$1=[redacted]")
	return urlInText.ReplaceAllStringFunc(text, func(m string) string {
		// 句尾标点不是 URL 的一部分，去掉再解析，否则会污染 path。
		trimmed := strings.TrimRight(m, ".,;:)")
		return redactURL(trimmed) + m[len(trimmed):]
	})
}

// RequireHTTPS 校验订阅地址是否走加密传输。
//
// 为什么必须拦（2026-12 评估结论）：`fetchSubscription` 原来不校验 scheme，
// 用户导入 `http://…?token=…` 时整条地址（含 token）明文过网，同一 Wi-Fi 下
// 可被抓包。内置的按国家分片源 `subBase` 本来就硬编码 https，不受影响。
//
// 这里只拦「明文协议」，不改变任何正常 https 订阅的行为。
func RequireHTTPS(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("订阅地址为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("订阅地址格式不对：%v", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("订阅地址必须是 https://（拒绝明文 http：token 会明文上网），"+
			"当前是 %q", u.Scheme)
	}
	return nil
}
