// Package netfw 管理「未声明端口拒绝局域网访问」的 iptables 规则。
//
// 容器共享 Android 网络栈（--net）时与宿主是同一个 network namespace，
// 容器里 bind 0.0.0.0 的服务天然对局域网开放，-fd 声明的端口是唯一的
// 放行名单。实例启动时在 INPUT 链挂一条 abox_<别名> 链：本机访问（lo）、
// ICMP 与已建立的连接始终放行，物理接口上未声明的 TCP/UDP 新连接一律
// DROP；实例停止时整链移除。语义是「声明才暴露」。
package netfw

import (
	"fmt"
	"hash/fnv"
	"os/exec"
	"strconv"
)

// maxChainLen 是 iptables 对自定义链名的长度限制。
const maxChainLen = 28

// ChainName 生成实例对应的链名：abox_ 前缀 + 别名。
// 别名最长 32 字符会超过 iptables 的 28 字符上限，超长时截断并补 4 位
// hash，保证删除时能算出同一条链。
func ChainName(alias string) string {
	base := "abox_" + alias
	if len(base) <= maxChainLen {
		return base
	}
	h := fnv.New32a()
	h.Write([]byte(alias))
	sum := fmt.Sprintf("%04x", h.Sum32())
	keep := maxChainLen - 1 - len(sum)
	return base[:keep] + "-" + sum
}

// Install 为共享网络实例创建防火墙链并挂到 INPUT。
//
// 放行顺序：ICMP、已建立/相关的连接、lo（本机访问）、-fd 声明的 TCP/UDP 端口，
// 其余新连接 DROP。ports 为空时等于全拦——没声明就是不让局域网进。
// 失败会整链回滚并返回错误，由调用方决定是否阻断启动。
func Install(alias string, ports []int) error {
	chain := ChainName(alias)
	// 幂等：上一次可能留下残留链，先清掉再重建。
	_ = remove(chain)
	cmds := [][]string{
		{"-N", chain},
		{"-A", chain, "-p", "icmp", "-j", "ACCEPT"},
		{"-A", chain, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "ACCEPT"},
		{"-A", chain, "-i", "lo", "-j", "ACCEPT"},
	}
	for _, p := range ports {
		port := strconv.Itoa(p)
		cmds = append(cmds,
			[]string{"-A", chain, "-p", "tcp", "-m", "tcp", "--dport", port, "-j", "ACCEPT"},
			[]string{"-A", chain, "-p", "udp", "-m", "udp", "--dport", port, "-j", "ACCEPT"},
		)
	}
	cmds = append(cmds,
		[]string{"-A", chain, "-m", "conntrack", "--ctstate", "NEW", "-j", "DROP"},
		[]string{"-I", "INPUT", "1", "-j", chain},
	)
	for _, args := range cmds {
		if err := run(args...); err != nil {
			// 半途失败就整链回滚，避免留下只放行一半的规则。
			_ = remove(chain)
			return err
		}
	}
	return nil
}

// Remove 删除实例的防火墙链并解除 INPUT 跳转。幂等：规则不存在时忽略。
func Remove(alias string) error {
	return remove(ChainName(alias))
}

func remove(chain string) error {
	for _, args := range [][]string{
		{"-D", "INPUT", "-j", chain},
		{"-F", chain},
		{"-X", chain},
	} {
		_ = run(args...) // 不存在或已删都忽略
	}
	return nil
}

// run 执行一条 iptables 命令；-w 等 xtables 锁，避免与 netd 抢锁时报错。
func run(args ...string) error {
	cmd := exec.Command("iptables", append([]string{"-w"}, args...)...)
	return cmd.Run()
}
