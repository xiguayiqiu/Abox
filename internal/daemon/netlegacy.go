package daemon

import (
	"abox/internal/i18n"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"

	"abox/internal/inst"

	"github.com/vishvananda/netlink"
)

// legacyNet 是旧版本 meta.json 里可能还留着的隔离网络字段。
//
// 0.2.0 移除了网络隔离（veth + NAT + DNS 中继），Meta 里对应字段也删了，
// 但升级前启动的实例留下的 veth 与 iptables 链还在系统里。守护进程还活着时
// 由它自己收尾（用的还是旧代码，能清干净）；守护进程已经死了（kill -9、断电、
// 重启）就靠这里的兜底，否则设备上会留下没人认领的 abx-h* 网卡和 abox<i> 链。
type legacyNet struct {
	HostVeth string `json:"host_veth,omitempty"`
	Subnet   string `json:"subnet,omitempty"`
	NetIndex int    `json:"net_index,omitempty"`
	Net      string `json:"net,omitempty"`
}

// legacyIsolated 是旧版本 meta.json 里 net 字段的取值，const 已随功能一起删掉。
const legacyIsolated = "isolated"

// legacyNetOf 读出别名 meta.json 里遗留的隔离网络信息。
func legacyNetOf(name string) (legacyNet, bool) {
	var raw struct {
		HostVeth string `json:"host_veth"`
		Subnet   string `json:"subnet"`
		NetIndex int    `json:"net_index"`
		Net      string `json:"net"`
	}
	b, err := os.ReadFile(inst.MetaPath(name))
	if err != nil {
		return legacyNet{}, false
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return legacyNet{}, false
	}
	l := legacyNet{HostVeth: raw.HostVeth, Subnet: raw.Subnet, NetIndex: raw.NetIndex, Net: raw.Net}
	return l, l.HostVeth != "" || l.Net == legacyIsolated || l.Subnet != ""
}

// legacyNetLeft 判断旧隔离网络的资源是否还留在系统里。
func legacyNetLeft(l legacyNet) bool {
	if l.HostVeth != "" && linkExists(l.HostVeth) {
		return true
	}
	return natChainExists(chainName(l.NetIndex))
}

// CleanupLegacyNet 删掉旧版本留下的 veth 与 NAT/forward 链。
//
// 只用与本机一致的命令：iptables 与 nft 各试一次，全部忽略「不存在」的错误，
// 因为我们要的是「清完」，不是「每一步都成功」。
func CleanupLegacyNet(l legacyNet) []string {
	var done []string
	if l.HostVeth != "" {
		if linkExists(l.HostVeth) {
			if dev, err := netlink.LinkByName(l.HostVeth); err == nil && netlink.LinkDel(dev) == nil {
				done = append(done, "veth "+dev.Attrs().Name)
			}
		}
	}
	chain := chainName(l.NetIndex)
	steps := [][]string{
		{"-D", "FORWARD", "-s", l.Subnet, "-j", chain},
		{"-t", "nat", "-D", "POSTROUTING", "-s", l.Subnet, "!", "-o", l.HostVeth, "-j", chain},
		{"-t", "nat", "-F", chain},
		{"-t", "nat", "-X", chain},
		{"-F", chain},
		{"-X", chain},
	}
	if natChainExists(chain) {
		for _, args := range steps {
			_ = runIptables(args...)
		}
		done = append(done, i18n.T("iptables 链 ", "iptables chain ")+chain)
	}
	// nft 后端时代的表名叫 abox<i>
	_ = exec.Command("nft", "delete", "table", "ip", chain).Run()
	return done
}

func chainName(index int) string { return "abox" + strconv.Itoa(index) }

func linkExists(name string) bool {
	if name == "" {
		return false
	}
	_, err := netlink.LinkByName(name)
	return err == nil
}

func natChainExists(chain string) bool {
	return runIptables("-t", "nat", "-S", chain) == nil
}

func runIptables(args ...string) error {
	cmd := exec.Command("iptables", append([]string{"-w"}, args...)...)
	return cmd.Run()
}
