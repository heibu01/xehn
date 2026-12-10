//go:build linux

package core

import (
	"errors"
	"os"
)

// Linux has no single system-proxy switch this client can own: GNOME, KDE and
// the browsers each keep their own setting (and a wrong guess breaks the
// desktop). The connect pipeline treats a failed proxy edit as a warning, so
// this build reports the manual instruction instead of pretending to set it.
type ProxySnapshot struct{}

func SetSystemProxy(port int) (*ProxySnapshot, error) {
	return nil, errors.New("Linux 不自动修改系统代理：请在浏览器/应用中把代理指向 127.0.0.1:" + itoa(port) + "，或改用 TUN 模式接管全局流量")
}

func UnsetSystemProxy(*ProxySnapshot) error { return nil }

func SystemProxyEnabledAt(port int) bool { return false }

func SystemProxyPointsElsewhere(port int) bool { return false }

func ClearSystemProxy() error { return nil }

func DetectProxyBlocker() string { return "" }

// IsElevated decides whether TUN mode may start: creating a tun device and
// editing the routing table needs CAP_NET_ADMIN, which an ordinary user does
// not have. Running through sudo/root is the supported path on Linux.
func IsElevated() bool { return os.Geteuid() == 0 }

func SetSystemProxyElevated(port int) error {
	return errors.New("Linux 没有可提权的系统代理服务")
}

func RestoreSystemProxyElevated(*ProxySnapshot) error { return nil }

func RunProxyHelper([]string) int { return 2 }

// EnsureLanFirewall is a no-op: iptables/nftables layouts vary per distro, and
// the core's allow-lan listener binds fine without a rule. The GUI tells the
// user where the port is.
func EnsureLanFirewall(int, string) error { return nil }

func LanFirewallReady(int) bool { return false }

func RemoveLanFirewall(int) {}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
