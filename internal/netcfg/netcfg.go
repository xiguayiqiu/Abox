// Package netcfg 负责容器的 DNS：发现宿主侧可用的上游、生成容器里的 /etc/resolv.conf，
// 以及无网络模式下把回环起起来。
//
// 0.2.0 之前这里还做「独立网络空间」（veth + iptables/nft MASQUERADE + 宿主侧 DNS 中继，
// 即 PRD 里的 mode=nwic），已整体移除：实测的几台 ColorOS/OxygenOS 设备在 eBPF 层只承认
// 应用 socket 的流量，容器 netns 出来的包连本机投递都被丢，隔离出来的网络用不了。
// 现在容器要么共享 Android 网络栈（`--net`），要么只有 lo（省略 `--net`）。
package netcfg

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// MaxNameservers 是 glibc 的上限，写多了后面的直接被忽略。
const MaxNameservers = 3

// DefaultResolvers 是公共 DNS 兜底顺序。
//
// 114.114.114.114 与阿里 223.5.5.5 放前面：国内网络里直连 8.8.8.8/1.1.1.1 的
// UDP/53 经常被打掉或超时，把它们排前面等于每次解析都先撞墙几秒。
var DefaultResolvers = []string{"114.114.114.114", "223.5.5.5", "8.8.8.8", "1.1.1.1"}

// UpstreamResolvers 找宿主侧可用的 DNS 服务器（等价于 Upstreams(nil)）。
func UpstreamResolvers() []string { return Upstreams(nil) }

// Upstreams 按优先级拼出可用的 DNS 上游列表。
//
// 顺序：命令行 --dns > ABOX_DNS > 默认路由网关 > 公共 DNS（114 优先）>
// /etc/resolv.conf > Android getprop。显式指定时完全照用户给的来，只补一条公共兜底。
// Android 没有 /etc/resolv.conf 可读，而 rootfs 里那份往往是空的，
// 所以这一步决定共享网络模式下能不能解析域名。
func Upstreams(explicit []string) []string {
	var out []string
	if len(explicit) > 0 {
		out = append(out, validIPs(explicit)...)
	}
	if len(out) == 0 {
		out = append(out, validIPs(strings.FieldsFunc(os.Getenv("ABOX_DNS"), func(r rune) bool {
			return r == ',' || r == ' ' || r == ';' || r == '\n'
		}))...)
	}
	if len(out) > 0 {
		// 用户指定了就别再混入自动发现结果，只保留一条公共兜底。
		if !contains(out, DefaultResolvers[0]) {
			out = append(out, DefaultResolvers[0])
		}
		return out
	}
	// 1) 默认路由网关：家/司里的路由器基本都兼做 DNS，而且一定可达，排最前。
	if gw := defaultRouteGateway(); gw != "" {
		out = append(out, gw)
	}
	// 2) 公共兜底，114.114.114.114 打头（国内直连 8.8.8.8/1.1.1.1 的 UDP/53 常被掐）。
	for _, pub := range DefaultResolvers {
		if !contains(out, pub) {
			out = append(out, pub)
		}
	}
	// 3) /etc/resolv.conf 里剩下的条目（PC 上可能有自建 stub）。
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && f[0] == "nameserver" && net.ParseIP(f[1]) != nil {
				if !contains(out, f[1]) {
					out = append(out, f[1])
				}
			}
		}
	}
	// 4) Android 老接口上的 net.dns1/2。
	for _, prop := range []string{"net.dns1", "net.dns2", "dns.ipv3dns1"} {
		b, err := exec.Command("getprop", prop).Output()
		if err != nil {
			continue
		}
		if ip := strings.TrimSpace(string(b)); net.ParseIP(ip) != nil && !contains(out, ip) {
			out = append(out, ip)
		}
	}
	return out
}

// ResolvConfShared 返回共享 Android 网络时该写进容器的 resolv.conf。
//
// 容器和宿主同一个网络栈，所以宿主的回环 DNS（systemd-resolved 的 127.0.0.53 之类）
// 照样能用，不需要过滤。真正的坑是 Alpine/Debian 的 rootfs 里 /etc/resolv.conf 是空的：
// Android 没有系统级 resolv.conf 可继承，不补上游就是 `ping: bad address`。
func ResolvConfShared(upstream []string) string {
	var ips []string
	for _, ip := range upstream {
		if net.ParseIP(ip) == nil || contains(ips, ip) {
			continue
		}
		ips = append(ips, ip)
		if len(ips) == MaxNameservers {
			break
		}
	}
	if len(ips) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# 由 abox 生成：共享 Android 网络栈，直接用宿主侧可达的 DNS 上游\n")
	for _, ip := range ips {
		b.WriteString("nameserver " + ip + "\n")
	}
	// 上游被掐掉时要快速失败换下一个，而不是干等 5 秒 x2。
	b.WriteString("options timeout:2 attempts:1 rotate\n")
	return b.String()
}

// HasNameserver 判断一个 resolv.conf 里是否已有可用的 nameserver 行。
//
// 只认拼写正确的 `nameserver`：手写成 nameaerver 之类的文件等于没有 DNS。
func HasNameserver(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "nameserver" && net.ParseIP(f[1]) != nil {
			return true
		}
	}
	return false
}

// BringUpLoop 在只有 lo 的容器 netns（无网络模式）里把回环起起来。
func BringUpLoop() error {
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		return nil // 没有 lo 说明网络栈还没准备好，忽略
	}
	if err := netlink.LinkSetUp(lo); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("启动 lo 失败: %w", err)
	}
	_, all, err := net.ParseCIDR("127.0.0.1/8")
	if err != nil {
		return nil
	}
	all.IP = net.IPv4(127, 0, 0, 1)
	// 新建 netns 里 lo 已带 127.0.0.1/8，重复添加的 EEXIST 属于正常。
	if err := netlink.AddrAdd(lo, &netlink.Addr{IPNet: all}); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("配置 lo 地址失败: %w", err)
	}
	return nil
}

// validIPs 过滤出合法地址并去重。
func validIPs(in []string) []string {
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || net.ParseIP(s) == nil {
			continue
		}
		if !contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// defaultRouteGateway 返回默认路由的下一跳地址。
func defaultRouteGateway() string {
	routes, err := netlink.RouteGet(net.ParseIP("8.8.8.8"))
	if err == nil {
		for _, r := range routes {
			if r.Gw != nil {
				return r.Gw.String()
			}
		}
	}
	rs, err := netlink.RouteList(nil, unix.AF_INET)
	if err != nil {
		return ""
	}
	for _, r := range rs {
		if r.Dst == nil && r.Gw != nil {
			return r.Gw.String()
		}
	}
	return ""
}
