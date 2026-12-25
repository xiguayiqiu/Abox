package cli

import (
	"abox/internal/i18n"
	"errors"
	"strings"

	"abox/internal/inst"
)

// netFlag 的两种写法对应两种模式：
//
//	（省略）  -> none    独立 netns，只有 lo，出不去
//	--net    -> shared  共享 Android 网络栈
//
// --net 用 netValue 注册（Type 报 "bool"），帮助里只显示裸 `--net`，
// 不出现 string[="share"]；NoOptDefVal="true" 让裸 `--net` 不吞下一个参数。
// 带 `=` 的老写法（--net=none、--net=mode=nwic）仍交给 netSpec 解析。
// legacyNetMode 是旧 meta 里的隔离网络取值，const 已随功能删除。
const legacyNetMode = "isolated"

const (
	netDefaultWhenAbsent = inst.NetNone
	netDefaultWhenBare   = inst.NetShared
)

// netSpec 解析 --net。given 表示这个开关是否出现过。
//
// mode=nwic（独立网络空间 + veth + NAT + DNS 中继）已经整体移除，但老写法要给出
// 看得懂的理由，而不是含糊的「无法识别取值」。
func netSpec(raw string, given bool) (string, error) {
	if !given {
		return netDefaultWhenAbsent, nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "true" {
		return netDefaultWhenBare, nil
	}
	if _, v, ok := strings.Cut(raw, "="); ok {
		raw = v
	}
	switch strings.ToLower(raw) {
	case "", "1", "true", "share", "shared", "host", "android":
		return inst.NetShared, nil
	case "none", "no", "off", "false", "0":
		return inst.NetNone, nil
	case "nwic", "isolated", "nat", "new":
		return "", errors.New(i18n.T("独立网络空间（--net mode=nwic）已移除：veth + NAT + DNS 中继整条链路都不再支持。\n", "Independent network namespace (--net mode=nwic) has been removed: the whole veth + NAT + DNS relay chain is gone.\n") +
			i18n.T("  实测的 ColorOS/OxygenOS 设备在 eBPF 层只承认应用 socket 的流量，容器 netns 出来的包\n", "  On tested ColorOS/OxygenOS devices, eBPF only accepts traffic from app sockets; packets from a container netns\n") +
			i18n.T("  连本机投递都被丢，隔离出来的网络用不了。现在两种选择：\n", "  are dropped even for local delivery, so an isolated network is unusable. Two choices now:\n") +
			i18n.T("    abox start ... -n 别名 -net    # 共享 Android 网络栈（能上网）\n", "    abox start ... -n <alias> -net    # shared Android network stack (internet works)\n") +
			i18n.T("    abox start ... -n 别名         # 只有 lo，出不去（省略 --net）", "    abox start ... -n <alias>         # lo only, no internet (omit --net)"))
	}
	return "", i18n.Errorf("无法识别 --net 取值 %q；可选 --net（共享 Android 网络）、", "Unrecognized --net value %q; choose --net (shared Android network),"+
		i18n.T("--net none（只有 lo），或整个省略", "--net none (lo only), or omit it entirely"), raw)
}

// netValue 是 --net 的 pflag 值类型。Type 报 "bool" 让帮助显示成裸 `--net`，
// 取值语义与报错都复用 netSpec。
type netValue struct{ mode string }

func (v *netValue) Set(s string) error {
	m, err := netSpec(s, true)
	if err != nil {
		return err
	}
	v.mode = m
	return nil
}

func (v *netValue) String() string { return v.mode }

func (v *netValue) Type() string { return "bool" }

// netLabel 是给人看的模式描述。
//
// 旧版本（网络隔离还在时）启动的实例，meta 里的 net 可能仍是 "isolated"：
// 直说「旧隔离」比把它显示成「无网络」诚实，也更接近事实（它确实还挂着 veth）。
func netLabel(mode string) string {
	switch mode {
	case inst.NetShared:
		return i18n.T("共享 Android 网络", "Shared Android network")
	case legacyNetMode:
		return i18n.T("旧版隔离网络（该模式已移除，停止后不再支持）", "Legacy isolated network (mode removed, no longer supported after stop)")
	}
	return i18n.T("无网络（仅 lo）", "No network (lo only)")
}

// netLabelShort 给 ps 表格用。
func netLabelShort(mode string) string {
	switch mode {
	case inst.NetShared:
		return i18n.T("共享", "Shared")
	case legacyNetMode:
		return i18n.T("旧隔离", "Legacy isolated")
	}
	return i18n.T("无网络", "No network")
}
