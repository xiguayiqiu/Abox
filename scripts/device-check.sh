#!/system/bin/sh
# abox 设备端验证：在已 root 的 Android 上跑（su 环境），只依赖 toybox/mksh，不用 bash 扩展
#
# 前置（PC 上做一次即可）：
#   make push                        # 原子写到唯一落点 /data/local/abox/bin/abox 并补 PATH 软链接
#   adb push alpine-minirootfs.tar.gz /data/local/tmp/
#   adb shell su -c 'mkdir -p /data/adb/abox && mv /data/local/tmp/alpine-minirootfs.tar.gz /data/adb/abox/'
#   adb push scripts/device-check.sh /data/local/tmp/
#   adb shell su -c sh /data/local/tmp/device-check.sh
#
#   装到 /data/local/tmp 只是中转：Android 11+ 会在开机后清理那里，别把二进制和 rootfs 留在那儿。
#   脚本第一次跑会把压缩包解到 $ROOTFS（用 abox rootfs，纯 Go，不需要额外工具）。
#
# 可覆盖：ABOX_BIN ABOX_ROOTFS ABOX_ROOTFS_TGZ ABOX_NAME ABOX_SHARE
# 全部输出同时写到 $ABOX_HOME/check-<时间>.log，失败时把那一段贴回来即可。

# abox 二进制的唯一落点（本项目不再提供模块，装到哪由 make push / App 决定）
BIN=${ABOX_BIN:-/data/local/abox/bin/abox}
# 发行版来源只有一个：解包好的 rootfs 目录
ROOTFS=${ABOX_ROOTFS:-/data/adb/abox/alpine-rootfs}
TGZ=${ABOX_ROOTFS_TGZ:-/data/adb/abox/alpine-minirootfs.tar.gz}
NAME=${ABOX_NAME:-check}
SHARE=${ABOX_SHARE:-/sdcard/Download}
HOME_DIR=${ABOX_HOME:-/data/adb/abox}
LOG="$HOME_DIR/check-$(date +%Y%m%d-%H%M%S).log"

pass=0
fail=0
skip=0

say() { printf '\n== %s\n' "$*"; }
ok() { pass=$((pass + 1)); printf '  PASS %s\n' "$*"; }
no() { fail=$((fail + 1)); printf '  FAIL %s\n' "$*"; }
sk() { skip=$((skip + 1)); printf '  SKIP %s\n' "$*"; }

# check <说明> <命令>：命令在子 shell 里执行，所以靠 PATH 找 abox，而不是 shell 函数
check() {
	if sh -c "$2" >>"$LOG" 2>&1; then
		ok "$1"
	else
		no "$1   [命令: $2]"
	fi
}

PATH="$(dirname "$BIN"):$PATH"
export PATH

{
	echo "abox 设备端验证  $(date)"
	echo "binary=$BIN rootfs=$ROOTFS"
	abox version
	uname -a
	id
	getenforce 2>/dev/null
	echo "----------------------------------------------------------------"
} >>"$LOG" 2>&1

say "0. 环境"
if [ "$(id -u)" != "0" ]; then
	echo "  需要 root：adb shell su -c $0"
	exit 1
fi
[ -x "$BIN" ] || { echo "  找不到可执行文件 $BIN"; exit 1; }
# 没有现成目录就从一个 rootfs 压缩包解一份出来；两个都没有就别往下跑了
if [ ! -d "$ROOTFS/bin" ] && [ -f "$TGZ" ]; then
	echo "  解包 $TGZ -> $ROOTFS"
	mkdir -p "$ROOTFS"
	abox rootfs "$TGZ" "$ROOTFS" >>"$LOG" 2>&1
fi
[ -d "$ROOTFS/bin" ] || {
	echo "  找不到 rootfs 目录 $ROOTFS，也没有压缩包 $TGZ"
	echo "  adb push 一个 rootfs 压缩包到 $TGZ，或设 ABOX_ROOTFS 指向已解好的目录"
	exit 1
}
command -v iptables >/dev/null && ok "有 iptables（本机其它用途）" || sk "没有 iptables：abox 已不再下发 NAT，不影响使用"
check "rootfs 目录自检通过" "abox doctor -r '$ROOTFS' | grep -q 'rootfs 目录'"
# abox check 是「能不能跑 + 怎么跑」的结论层，退出码就是答案
check "check 判定这台机器可运行" "abox check | grep -q '结论：可以运行'"
check "check 退出码为 0" "abox check >/dev/null 2>&1"
check "check 覆盖命名空间结论" "abox check | grep -q '命名空间'"
check "check 给出可照抄的启动命令" "abox check | grep -q 'abox start'"
check "check -j 输出 JSON" "abox check -j | grep -q '\"runnable\": true'"
# 启动失败的根因大多在命名空间上，doctor 必须逐项给出结论
for k in mount net ipc uts pid user cgroup time; do
	check "doctor 探测 $k 命名空间" "abox doctor | grep -q \"命名空间 $k\""
done
check "doctor 标注内核空间需求分类" "abox doctor | grep -q '内核空间'"
check "doctor 区分需要/可忽略/不需要" "abox doctor | grep -q '需要｜' && abox doctor | grep -q '可忽略｜' && abox doctor | grep -q '不需要｜'"
check "cgroup 命名空间列为可退让（有就启用）" "abox doctor | grep '命名空间 cgroup' | grep -q '可忽略｜'"
check "check 输出内核空间结论" "abox check | grep -q '内核空间'"
check "check JSON 带内核空间明细" "abox check -j | grep -q '\"namespaces\"'"
check "doctor 探测进程隔离" "abox doctor | grep -q '进程隔离'"
check "doctor JSON 带进程隔离明细" "abox doctor -j | grep -q '\"cgroup_isolation\"'"
check "check 输出进程隔离结论" "abox check | grep -q '进程隔离'"
check "check JSON 带进程隔离明细" "abox check -j | grep -q '\"cgroup_isolation\"'"
check "doctor 探测 pKVM + AVF" "abox doctor | grep -q 'pKVM + AVF'"
check "doctor JSON 带 pKVM + AVF 明细" "abox doctor -j | grep -q '\"pkvm_avf\"'"
check "check 输出 pKVM + AVF 结论" "abox check | grep -q 'pKVM+AVF'"
check "check JSON 带 pKVM + AVF 明细" "abox check -j | grep -q '\"pkvm_avf\"'"
check "vm env JSON 带 pKVM + AVF 明细" "abox vm env -j | grep -q '\"pkvm_avf\"'"
check "命名空间可用（能拉起 holder）" "! abox doctor | grep -q '启动能力'"

say "1. 无网络启动"
check "start 成功" "abox start -r '$ROOTFS' -n '$NAME' >/dev/null"
check "ps 显示 running" "abox ps | grep -q '$NAME.*running'"
check "status 列出 rootfs 来源" "abox status -n '$NAME' | grep -q '^rootfs '"
check "exec 输出架构" "abox -n '$NAME' exec='uname -m' | grep -q aarch64"
check "读到发行版文件" "abox -n '$NAME' exec='cat /etc/alpine-release' | grep -q '[0-9]'"
check "JSON 接口" "abox -n '$NAME' exec='echo j' -j | grep -q '\"stdout\":\"j'"
check "大量输出不截断" "abox -n '$NAME' exec='seq 1 3000' | tail -1 | grep -qx 3000"
check "JSON 退出码" "abox -n '$NAME' exec='exit 9' -j | grep -q '\"code\":9'"
check "容器有自己的 proc 挂载" "abox -n '$NAME' exec='grep -q \"proc /proc\" /proc/mounts'"
check "容器仍能看见 Android 进程（/proc/1 存在）" "abox -n '$NAME' exec='test -e /proc/1'"
# 拦截层要真的装上才测：ready 只说明设备做得到，这条启动路径继承了 seccomp 链时
# 容器里不会装过滤器（跨 cgroup 的 kill 照旧放行），那种情况下测了也是假失败。
iso_json=$(abox doctor -j 2>/dev/null)
if printf '%s' "$iso_json" | grep -q '\"ready\": true' &&
   ! printf '%s' "$iso_json" | grep -q '\"inherited_seccomp\": true'; then
	check "进程隔离拦截容器 kill 宿主 init" "! abox -n '$NAME' exec='kill -0 1' >/dev/null 2>&1"
else
	sk "进程隔离未就绪或这条路径继承了 seccomp 链（保持原有行为，不拦截 kill）"
fi
check "enter 进 shell" "printf 'id\\nexit\\n' | abox -n '$NAME' enter | grep -q 'uid=0'"
check "shell 1 建立" "printf 'echo DEV-ALPHA\\n' | abox -n '$NAME' shell 1 | grep -q DEV-ALPHA"
check "shell 1 复用并回放" "printf 'echo DEV-BRAVO\\n' | abox -n '$NAME' shell 1 | grep -q DEV-ALPHA"
check "status 有会话" "abox status -n '$NAME' | grep -q '终端'"

say "1b. 规范写法（cobra 子命令形式）"
check "exec -n 别名 -- 命令" "abox exec -n '$NAME' -- uname -m | grep -q aarch64"
check "别名 e 可用" "abox e -n '$NAME' -- id -u | grep -qx 0"
abox ps -j >"$LOG" 2>&1
check "ps -j 输出 JSON" "grep -q name '$LOG'"
check "status 位置参数" "abox status '$NAME' | grep -q '别名'"
check "--help 有分组" "abox --help 2>&1 | grep -q '实例生命周期'"
check "未知命令被拒绝" "! abox statues 2>/dev/null"

say "2. 停止与回收"
check "stop 成功" "abox stop -n '$NAME' >/dev/null"
check "容器子挂载已回收" "! grep -q \"$ROOTFS/proc\" /proc/self/mountinfo"
check "停止后登记被清除" "! abox ps | grep -q '$NAME'"
check "停止后实例目录被删除" "! test -d \"$HOME_DIR/instances/$NAME\""
check "会话 socket 已关闭" "! abox -n '$NAME' exec=true >/dev/null 2>&1"
check "停止后 rootfs 目录内容还在" "test -e \"$ROOTFS/bin/sh\""

say "3. 共享 Android 存储 + 共享网络"
mkdir -p "$SHARE" 2>/dev/null
check "start -net -s 成功" "abox start -r '$ROOTFS' -n '$NAME' -net -s '$SHARE' >/dev/null"
check "容器内看到宿主目录" "abox -n '$NAME' exec='ls $SHARE' >/dev/null"
check "容器写入宿主可见" "abox -n '$NAME' exec='touch $SHARE/abox-from-container' && test -f '$SHARE/abox-from-container'"
check "共享网络能 ping 公网" "abox -n '$NAME' exec='ping -c1 -W3 1.1.1.1' | grep -q '0% packet loss'"
# rootfs 里自带的 resolv.conf 常常是空的，共享模式下必须由 abox 补上游，
# 否则容器里连域名都解析不了（ping: bad address）。
check "共享网络补齐容器 DNS" "abox -n '$NAME' exec='cat /etc/resolv.conf' | grep -q '^nameserver '"
check "共享网络 DNS 含 114 兜底" "abox -n '$NAME' exec='cat /etc/resolv.conf' | grep -q 114.114.114.114"
if abox -n "$NAME" exec='nslookup alpine.org' >>"$LOG" 2>&1; then
	ok "共享网络能解析域名"
else
	sk "共享网络能解析域名（该网络只允许路由器解析或掐公网 DNS）"
fi
check "发行版文件改动直接落在目录里" "abox -n '$NAME' exec='echo dev > /etc/abox-probe' && test \"\$(cat '$ROOTFS/etc/abox-probe')\" = dev"
check "stop 成功" "abox stop -n '$NAME' >/dev/null"
rm -f "$SHARE/abox-from-container" "$ROOTFS/etc/abox-probe" 2>/dev/null

say "4. 网络模式：只有 lo 与共享 Android 网络"
FWD_BEFORE=$(cat /proc/sys/net/ipv4/ip_forward)
# 设备上可能跑着别人的隔离实例（旧版本），所以「不碰转发」要按前后数量不变来断言，
# 不能数全局是否为零。
VETH_BEFORE=$(ip -o link 2>/dev/null | grep -c 'abx-h')
CHAIN_BEFORE=$(iptables -t nat -S 2>/dev/null | grep -c abox)
check "省略 --net 启动成功" "abox start -r '$ROOTFS' -n '$NAME' >/dev/null"
check "ps 显示无网络" "abox ps | grep -q '$NAME.*无网络'"
check "容器里只有 lo" "abox -n '$NAME' exec='cat /proc/net/dev' | grep -q 'lo:'"
check "容器里看不到宿主网卡" "! abox -n '$NAME' exec='cat /proc/net/dev' | grep -qE 'wlan0|rmnet'"
check "无网络模式没有默认路由" "! abox -n '$NAME' exec='cat /proc/net/route' | grep -q 00000000"
check "回环仍然可用" "abox -n '$NAME' exec='ping -c1 -W2 127.0.0.1' | grep -q '0% packet loss'"
check "无网络时不动发行版 resolv.conf" "! abox -n '$NAME' exec='cat /etc/resolv.conf' 2>/dev/null | grep -q '由 abox 生成'"
check "stop 成功" "abox stop -n '$NAME' >/dev/null"
# 网络隔离（veth + NAT + DNS 中继）已移除：老写法要给出看得懂的理由，而不是含糊报错
check "mode=nwic 被明确拒绝" "{ abox start -r '$ROOTFS' -n '${NAME}nwic' -net mode=nwic 2>&1 || true; } | grep -q 已移除"
check "PRD 单横线写法同样被拒" "{ abox start -r '$ROOTFS' -n '${NAME}nwic2' -net mode=nwic 2>&1 || true; } | grep -q 已移除"
check "拒绝后不留实例" "! abox ps -a | awk 'NR>1 {print \$1}' | grep -qx '${NAME}nwic'"
# 共享模式：容器直接用 Android 的网络栈，不建 veth、不下发 NAT、不碰 ip_forward
check "共享模式启动成功" "abox start -r '$ROOTFS' -n '$NAME' -net >/dev/null"
check "容器看到宿主网卡（共享栈）" "abox -n '$NAME' exec='cat /proc/net/dev' | grep -q wlan0"
check "共享模式有默认路由" "abox -n '$NAME' exec='cat /proc/net/route' | grep -q 00000000"
check "容器 resolv.conf 由 abox 补上" "abox -n '$NAME' exec='cat /etc/resolv.conf' | grep -q '^nameserver '"
check "resolv.conf 含 114 兜底" "abox -n '$NAME' exec='cat /etc/resolv.conf' | grep -q 114.114.114.114"
check "resolv.conf 有超时选项" "abox -n '$NAME' exec='cat /etc/resolv.conf' | grep -q 'options timeout:'"
if abox -n "$NAME" exec='nslookup alpine.org' >>"$LOG" 2>&1; then
	ok "共享模式能解析域名"
else
	sk "共享模式能解析域名（该网络只允许路由器解析或掐公网 DNS）"
fi
check "共享模式不新增 veth" "test \"$(ip -o link 2>/dev/null | grep -c 'abx-h')\" = $VETH_BEFORE"
check "共享模式不新增 NAT 链" "test \"$(iptables -t nat -S 2>/dev/null | grep -c abox)\" = $CHAIN_BEFORE"
check "status 里不再有 veth/网关 行" "! abox status -n '$NAME' | grep -qE 'veth|网关'"
check "共享模式不改 ip_forward" "test \"$(cat /proc/sys/net/ipv4/ip_forward)\" = $FWD_BEFORE"
check "共享模式停止成功" "abox stop -n '$NAME' >/dev/null"
# 自定义上游：--dns 写进 meta 并决定容器 resolv.conf 的内容
check "--dns 启动成功" "abox start -r '$ROOTFS' -n '${NAME}dns' -net --dns 114.114.114.114 >/dev/null"
check "--dns 写进容器 resolv.conf" "abox -n '${NAME}dns' exec='cat /etc/resolv.conf' | grep -q '^nameserver 114.114.114.114$'"
check "--dns 随元数据保存" "grep -q 114.114.114.114 '$HOME_DIR/instances/${NAME}dns/meta.json'"
check "--dns 非法值被拒绝" "{ abox start -r '$ROOTFS' -n '${NAME}dns2' --dns dns.google 2>&1 || true; } | grep -q 'IP 地址'"
check "停止 --dns 实例" "abox stop -n '${NAME}dns' >/dev/null"
check "停止后 ip_forward 与开始时一致" "test \"$(cat /proc/sys/net/ipv4/ip_forward)\" = $FWD_BEFORE"

say "5. 双实例并存与同一目录互斥"
check "先占住目录" "abox start -r '$ROOTFS' -n '${NAME}dup' >/dev/null"
check "同一目录拒绝被第二个实例使用" "{ abox start -r '$ROOTFS' -n '${NAME}dup2' 2>&1 || true; } | grep -q 已被实例"
check "释放后能再启动" "abox stop -n '${NAME}dup' >/dev/null && abox start -r '$ROOTFS' -n '${NAME}dup' >/dev/null"
check "再停一次" "abox stop -n '${NAME}dup' >/dev/null"
# 第二个实例要有自己的目录：复制一份（用 abox rootfs 直接解到别处也行）
ROOTFS2="$ROOTFS.2"
rm -rf "$ROOTFS2"
cp -a "$ROOTFS" "$ROOTFS2"
check "第二份 rootfs 复制成功" "test -e \"$ROOTFS2/bin/sh\""
check "实例 A 启动（第二份 rootfs）" "abox start -r '$ROOTFS2' -n '${NAME}a' >/dev/null"
check "实例 B 启动（主目录 + 共享网络）" "abox start -r '$ROOTFS' -n '${NAME}b' -net >/dev/null"
# 只统计本脚本自己的别名：设备上可能还跑着别人的实例
check "两个实例同时运行" "abox ps | grep '${NAME}a' | grep -q running && abox ps | grep '${NAME}b' | grep -q running"
check "A 能执行" "abox -n '${NAME}a' exec='echo AOK' | grep -q AOK"
check "B 能执行" "abox -n '${NAME}b' exec='echo BOK' | grep -q BOK"
check "B 有默认路由（共享栈）" "abox -n '${NAME}b' exec='cat /proc/net/route' | grep -q 00000000"
abox stop -n "${NAME}a" >>"$LOG" 2>&1
abox stop -n "${NAME}b" >>"$LOG" 2>&1
check "全部停止" "! abox ps | grep -E '${NAME}a|${NAME}b' | grep -q running"
# 只看本脚本自己的别名：设备上可能同时跑着别人的实例
check "本脚本无挂载残留" "! grep -q \"$ROOTFS/proc\" /proc/self/mountinfo"
# 角色进程残留必须按 exe 判断：ps|grep '__holder --name x' 会把检查命令自己的
# 命令行也匹配进去，永远「有残留」。
check "停止后没有角色进程残留" "for p in \$(ls /proc | grep -E '^[0-9]+\$'); do e=\$(readlink /proc/\$p/exe 2>/dev/null); case \"\$e\" in *abox) c=\$(tr '\\0' ' ' < /proc/\$p/cmdline 2>/dev/null); case \"\$c\" in *'__holder --name $NAME'*|*'__daemon --name $NAME'*) exit 1;; esac;; esac; done; exit 0"
check "停止后登记目录被删除" "! test -d \"$HOME_DIR/instances/$NAME\""
rm -rf "$ROOTFS2"

say "6. 来源写法与拒绝路径"
check "位置参数给目录等价于 -r" "abox start '$ROOTFS' -n '${NAME}dirp' >/dev/null"
check "目录实例能执行" "abox -n '${NAME}dirp' exec='echo ok' | grep -q ok"
check "ps 的来源列带尾斜杠" "abox ps | grep -q 'alpine-rootfs/'"
check "停止目录实例（位置参数）" "abox stop -n '${NAME}dirp' >/dev/null"
check "空目录被拒绝" "mkdir -p '$HOME_DIR/empty-dir'; { abox start -r '$HOME_DIR/empty-dir' -n '${NAME}empty' 2>&1 || true; } | grep -q 发行版"
check "不存在的目录报错清楚" "{ abox start -r '$HOME_DIR/nope-dir' -n '${NAME}miss' 2>&1 || true; } | grep -q 'rootfs 目录不可用'"
check "文件喂给 -r 会被拒" "{ abox start -r '$ROOTFS/etc/os-release' -n '${NAME}wrong' 2>&1 || true; } | grep -q '不是目录'"
check "旧 ext4 路径喂给 -r 也报目录不可用" "{ abox start -r '$HOME_DIR/legacy.ext4' -n '${NAME}img' 2>&1 || true; } | grep -q 'rootfs 目录不可用'"
rmdir "$HOME_DIR/empty-dir" 2>/dev/null
check "旧 img 命令组已下线" "! abox img list >/dev/null 2>&1"

say "6b. 自启（容器目录 / --exec 覆盖 / --no-init）"
INITD="$ROOTFS/etc/abox.init.d"
rm -rf "$INITD"; rm -f "$ROOTFS/abox-init.txt" "$ROOTFS/abox-cmd.txt"
mkdir -p "$INITD"
printf '#!/bin/sh\necho ABOX-INIT > /abox-init.txt\necho probe-started\n' > "$INITD/10-probe"
chmod +x "$INITD/10-probe"
abox start -r "$ROOTFS" -n "${NAME}ini" -net >"$HOME_DIR/log-ini.txt" 2>&1
check "自启横幅说明来源是容器目录" "grep -q '自启.*容器目录' '$HOME_DIR/log-ini.txt'"
check "status 说明用的是哪种来源" "abox status -n '${NAME}ini' | grep -q 'etc/abox.init.d'"
i=0
while [ $i -lt 20 ] && [ ! -f "$ROOTFS/abox-init.txt" ]; do sleep 1; i=$((i + 1)); done
check "容器目录的脚本跑起来了" "grep -q ABOX-INIT '$ROOTFS/abox-init.txt'"
check "自启输出落到实例目录的 init/" "grep -q probe-started '$HOME_DIR/instances/${NAME}ini/init/1-10-probe.log'"
check "sessions 列出自启项" "abox sessions -n '${NAME}ini' | grep -q 'init-1'"
abox stop -n "${NAME}ini" >/dev/null 2>&1
rm -f "$ROOTFS/abox-init.txt"
abox start -r "$ROOTFS" -n "${NAME}inic" -net -x 'echo ABOX-CMD > /abox-cmd.txt' >"$HOME_DIR/log-inic.txt" 2>&1
check "--exec 覆盖容器目录" "grep -q '覆盖容器目录' '$HOME_DIR/log-inic.txt'"
i=0
while [ $i -lt 20 ] && [ ! -f "$ROOTFS/abox-cmd.txt" ]; do sleep 1; i=$((i + 1)); done
check "--exec 的命令跑起来了" "grep -q ABOX-CMD '$ROOTFS/abox-cmd.txt'"
check "覆盖后容器目录脚本没跑" "! test -e '$ROOTFS/abox-init.txt'"
abox stop -n "${NAME}inic" >/dev/null 2>&1
abox start -r "$ROOTFS" -n "${NAME}inid" -net --no-init >"$HOME_DIR/log-inid.txt" 2>&1
check "--no-init 说明跳过了自启" "grep -q '已按 --no-init 跳过' '$HOME_DIR/log-inid.txt'"
check "--no-init 后确实没跑" "! test -e '$ROOTFS/abox-init.txt'"
abox stop -n "${NAME}inid" >/dev/null 2>&1
rm -rf "$INITD"; rm -f "$ROOTFS/abox-init.txt" "$ROOTFS/abox-cmd.txt" "$HOME_DIR/log-ini"*.txt

say "7. 残留回收与 stop all"
check "start 成功（供残留回收检查使用）" "abox start -r '$ROOTFS' -n '${NAME}rec' >/dev/null"
# 强杀角色进程，制造「实例已死但挂载还在」的残留：回收是 abox stop 的职责
for role in daemon holder; do
	P=$(abox status -n "${NAME}rec" | grep -o "$role=[0-9]*" | head -1 | tr -dc 0-9)
	case "$P" in ''|*[!0-9]*) : ;; (*) [ "$P" -gt 1 ] && kill -9 "$P" 2>/dev/null ;; esac
done
sleep 1
check "stop 回收残留挂载" "abox stop -n '${NAME}rec' >/dev/null"
check "回收后没有容器子挂载" "! grep -q \"$ROOTFS/proc\" /proc/self/mountinfo"
check "回收后状态是 stopped" "abox ps -a | grep -q '${NAME}rec.*stopped'"
# keep 相关的检查放在回收之后：残留没清干净时同一目录再起会被挡住，不是 abox 的问题。
check "stop --keep 保留登记与日志" "abox start -r '$ROOTFS' -n '${NAME}kp' >/dev/null && abox stop -n '${NAME}kp' --keep 2>&1 | grep -q 保留登记"
check "ps -a 能看到保留条目" "abox ps -a | grep -q '${NAME}kp.*stopped'"
check "默认 ps 不显示保留条目" "! abox ps | grep -q '${NAME}kp'"
check "再 stop 一次清除登记" "abox stop -n '${NAME}kp' >/dev/null 2>&1; ! abox ps -a | awk 'NR>1 {print \$1}' | grep -qx '${NAME}kp'"
check "keep 条目删除后目录也不在" "! test -d \"$HOME_DIR/instances/${NAME}kp\""
# 设备上可能同时跑着用户自己的实例，全局命令会动到它们：
# 只有当运行中的实例都属于本脚本时才试一次 stop all。
OTHER=$(abox ps 2>/dev/null | grep running | grep -v "^${NAME}" | wc -l)
if [ "$OTHER" = 0 ]; then
	check "stop all 一次停干净" "abox stop all 2>&1 | grep -qE '已停止|没有在运行'"
else
	sk "stop all：设备上有其它别名在运行，不做全局清理"
fi

say "汇总"
echo "  通过 $pass 项，失败 $fail 项，环境受限跳过 $skip 项"
echo "  完整日志：$LOG"
[ "$fail" -eq 0 ]
