package cli

import (
	"errors"
	"fmt"
	"strings"

	"abox/internal/inst"
)

// netFlag 的两种写法对应两种模式：
//
//	（省略）  -> none    独立 netns，只有 lo，出不去
//	--net    -> shared  共享 Android 网络栈
//
// pflag 的 NoOptDefVal 让裸 `--net` 取到 "share"，带上取值时用取值。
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
		return "", errors.New("独立网络空间（--net mode=nwic）已移除：veth + NAT + DNS 中继整条链路都不再支持。\n" +
			"  实测的 ColorOS/OxygenOS 设备在 eBPF 层只承认应用 socket 的流量，容器 netns 出来的包\n" +
			"  连本机投递都被丢，隔离出来的网络用不了。现在两种选择：\n" +
			"    abox start ... -n 别名 -net    # 共享 Android 网络栈（能上网）\n" +
			"    abox start ... -n 别名         # 只有 lo，出不去（省略 --net）")
	}
	return "", fmt.Errorf("无法识别 --net 取值 %q；可选 --net（共享 Android 网络）、"+
		"--net none（只有 lo），或整个省略", raw)
}

// netLabel 是给人看的模式描述。
//
// 旧版本（网络隔离还在时）启动的实例，meta 里的 net 可能仍是 "isolated"：
// 直说「旧隔离」比把它显示成「无网络」诚实，也更接近事实（它确实还挂着 veth）。
func netLabel(mode string) string {
	switch mode {
	case inst.NetShared:
		return "共享 Android 网络"
	case legacyNetMode:
		return "旧版隔离网络（该模式已移除，停止后不再支持）"
	}
	return "无网络（仅 lo）"
}

// netLabelShort 给 ps 表格用。
func netLabelShort(mode string) string {
	switch mode {
	case inst.NetShared:
		return "共享"
	case legacyNetMode:
		return "旧隔离"
	}
	return "无网络"
}
