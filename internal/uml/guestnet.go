//go:build linux

package uml

import (
	"abox/internal/i18n"
	"net"
	"os"
	"strings"

	"abox/internal/inst"
	"abox/internal/netcfg"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// setupGuestIdentity 在 UML 客户机内设置 UTS 主机名与 /etc/hosts。
// UML 内核默认主机名是 "(none)"，bash 提示符就没有主机名；这里按实例别名设置，
// 并让本机解析能解析到自己的主机名。
func setupGuestIdentity(hostname string) {
	if hostname == "" {
		hostname = "abox"
	}
	if err := unix.Sethostname([]byte(hostname)); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 设置主机名 %s 失败: %v\n", "abox uml-init: failed to set hostname %s: %v\n", hostname, err)
	}
	hosts := "127.0.0.1\tlocalhost " + hostname + "\n" +
		"::1\tlocalhost ip6-localhost ip6-loopback\n"
	src := "/run/abox-hosts"
	if err := os.WriteFile(src, []byte(hosts), 0o644); err != nil {
		return
	}
	bindReplace("/etc/hosts", src)
	// systemd 启动后会按 /etc/hostname 重设主机名，把上面 Sethostname 设的别名
	// 覆盖回镜像默认的 "localhost"；同样用 bind mount 固定住实例别名。
	hs := "/run/abox-hostname"
	if err := os.WriteFile(hs, []byte(hostname+"\n"), 0o644); err == nil {
		bindReplace("/etc/hostname", hs)
	}
}

// bindReplace 把 /run 下的生成文件 bind 挂到 /etc 下对应的目标路径，
// 避免直接改 rootfs（也绕开 Debian /etc/resolv.conf 指向死链的软链）。
func bindReplace(target, src string) {
	if err := unix.Mount(src, target, "", unix.MS_BIND, ""); err == nil {
		return
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return
	}
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		return
	}
	if err := unix.Mount(src, target, "", unix.MS_BIND, ""); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 挂载 %s 失败: %v\n", "abox uml-init: failed to mount %s: %v\n", target, err)
	}
}

// setupGuestNetwork 在 UML 客户机内配置 vec0 网卡并把 DNS 写进 /etc/resolv.conf。
//
// 宿主在 --net（shared）时通过 vec0:transport=fd 注入一条以太网通道，
// eth0 拿到 10.0.2.15/24、默认网关 10.0.2.2，全部出入流量经宿主用户态 NAT；
// 无网络模式（--net 未开）时只保留回环。
func setupGuestNetwork(cfg GuestConfig) {
	_ = netcfg.BringUpLoop()
	if cfg.Net != inst.NetShared {
		return
	}
	link, err := netlink.LinkByName("vec0")
	if err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 找不到 UML 网卡 vec0: %v\n", "abox uml-init: UML NIC vec0 not found: %v\n", err)
		return
	}
	if err := netlink.LinkSetName(link, "eth0"); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 重命名网卡 vec0->eth0 失败: %v\n", "abox uml-init: failed to rename NIC vec0->eth0: %v\n", err)
	}
	link, err = netlink.LinkByName("eth0")
	if err != nil {
		return
	}
	if err := netlink.LinkSetMTU(link, GuestMTU); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 设置 MTU 失败: %v\n", "abox uml-init: failed to set MTU: %v\n", err)
	}
	addr, err := netlink.ParseAddr(GuestIPStr + "/24")
	if err == nil {
		if err := netlink.AddrAdd(link, addr); err != nil && !strings.Contains(err.Error(), "file exists") {
			i18n.Fprintf(os.Stderr, "abox uml-init: 配置 %s 失败: %v\n", "abox uml-init: failed to configure %s: %v\n", GuestIPStr, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 启用网卡失败: %v\n", "abox uml-init: failed to bring up NIC: %v\n", err)
	}
	gw := net.ParseIP(GatewayIPStr)
	if err := netlink.RouteReplace(&netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
		Gw:        gw,
	}); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 添加默认路由失败: %v\n", "abox uml-init: failed to add default route: %v\n", err)
	}
	upstream := netcfg.Upstreams(cfg.DNS)
	resolv := netcfg.ResolvConfShared(upstream)
	if resolv == "" {
		resolv = "nameserver " + DefaultUMLDNS + "\noptions timeout:2 attempts:1 rotate\n"
	}
	src := "/run/abox-resolv.conf"
	if err := os.WriteFile(src, []byte(resolv), 0o644); err == nil {
		bindReplace("/etc/resolv.conf", src)
	}
}

// DefaultUMLDNS 是宿主侧没发现任何上游 DNS 时的公共兜底。
const DefaultUMLDNS = "114.114.114.114"
