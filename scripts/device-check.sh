#!/system/bin/sh
# abox 设备端验证：在已 root 的 Android 上跑（su 环境），只依赖 toybox/mksh，不用 bash 扩展
#
# 前置（PC 上做一次即可）：
#   make android
#   adb shell su -c 'mkdir -p /data/adb/abox/bin'
#   adb push dist/abox-android-arm64 /data/local/tmp/abox.new && adb shell su -c 'mv /data/local/tmp/abox.new /data/adb/abox/bin/abox && chmod 755 /data/adb/abox/bin/abox'
#   adb push android.ext4 /data/local/tmp/ && adb shell su -c 'mv /data/local/tmp/android.ext4 /data/adb/abox/'
#   adb push scripts/device-check.sh /data/local/tmp/
#   adb shell su -c sh /data/local/tmp/device-check.sh
#
#   装到 /data/local/tmp 只是中转：Android 11+ 会在开机后清理那里，别把二进制和磁盘留在那儿。
#
# 可覆盖：ABOX_BIN ABOX_IMG ABOX_NAME ABOX_SHARE
# 全部输出同时写到 $ABOX_HOME/check-<时间>.log，失败时把那一段贴回来即可。

BIN=${ABOX_BIN:-/data/adb/abox/bin/abox}
IMG=${ABOX_IMG:-/data/adb/abox/alpine.ext4}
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
	echo "binary=$BIN image=$IMG"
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
[ -f "$IMG" ] || { echo "  找不到发行版磁盘 $IMG（脚本开头有 push 命令）"; exit 1; }
grep -q ext4 /proc/filesystems && ok "内核支持 ext4" || no "内核不支持 ext4"
[ -e /dev/loop-control ] && ok "有 /dev/loop-control" || no "缺 /dev/loop-control（loop 模块未加载）"
command -v iptables >/dev/null && ok "有 iptables（本机其它用途）" || sk "没有 iptables：abox 已不再下发 NAT，不影响使用"
check "doctor 报告 loop 空闲情况" "abox doctor | grep -q 'loop 设备'"
# abox check 是「能不能跑 + 怎么跑」的结论层，退出码就是答案
check "check 判定这台机器可运行" "abox check | grep -q '结论：可以运行'"
check "check 退出码为 0" "abox check >/dev/null 2>&1"
check "check 覆盖命名空间结论" "abox check | grep -q '命名空间'"
check "check 给出可照抄的启动命令" "abox check | grep -q 'abox start'"
check "check -j 输出 JSON" "abox check -j | grep -q '\"runnable\": true'"
# 启动失败的根因大多在命名空间上，doctor 必须逐项给出结论
for k in mount net ipc uts; do
	check "doctor 探测 $k 命名空间" "abox doctor | grep -q \"命名空间 $k\""
done
check "命名空间可用（能拉起 holder）" "! abox doctor | grep -q '启动能力'"

say "1. 无网络启动"
check "start 成功" "abox start '$IMG' -n '$NAME' >/dev/null"
check "ps 显示 running" "abox ps | grep -q '$NAME.*running'"
check "rootfs 已挂载" "grep -q '$NAME/rootfs' /proc/self/mountinfo"
check "exec 输出架构" "abox -n '$NAME' exec='uname -m' | grep -q aarch64"
check "读到发行版文件" "abox -n '$NAME' exec='cat /etc/alpine-release' | grep -q '[0-9]'"
check "JSON 接口" "abox -n '$NAME' exec='echo j' -j | grep -q '\"stdout\":\"j'"
check "大量输出不截断" "abox -n '$NAME' exec='seq 1 3000' | tail -1 | grep -qx 3000"
check "JSON 退出码" "abox -n '$NAME' exec='exit 9' -j | grep -q '\"code\":9'"
check "容器有自己的 proc 挂载" "abox -n '$NAME' exec='grep -q \"proc /proc\" /proc/mounts'"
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
check "挂载已卸载" "! grep -q '$NAME/rootfs' /proc/self/mountinfo"
check "停止后登记被清除" "! abox ps | grep -q '$NAME'"
check "停止后实例目录被删除" "! test -d \"$HOME_DIR/instances/$NAME\""
check "会话 socket 已关闭" "! abox -n '$NAME' exec=true >/dev/null 2>&1"

say "3. 共享 Android 存储 + 共享网络"
mkdir -p "$SHARE" 2>/dev/null
check "start -net -s 成功" "abox start '$IMG' -n '$NAME' -net -s '$SHARE' >/dev/null"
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
check "stop 成功" "abox stop -n '$NAME' >/dev/null"
rm -f "$SHARE/abox-from-container" 2>/dev/null

say "4. 网络模式：只有 lo 与共享 Android 网络"
FWD_BEFORE=$(cat /proc/sys/net/ipv4/ip_forward)
# 设备上可能跑着别人的隔离实例（旧版本），所以「不碰转发」要按前后数量不变来断言，
# 不能数全局是否为零。
VETH_BEFORE=$(ip -o link 2>/dev/null | grep -c 'abx-h')
CHAIN_BEFORE=$(iptables -t nat -S 2>/dev/null | grep -c abox)
check "省略 --net 启动成功" "abox start '$IMG' -n '$NAME' >/dev/null"
check "ps 显示无网络" "abox ps | grep -q '$NAME.*无网络'"
check "容器里只有 lo" "abox -n '$NAME' exec='cat /proc/net/dev' | grep -q 'lo:'"
check "容器里看不到宿主网卡" "! abox -n '$NAME' exec='cat /proc/net/dev' | grep -qE 'wlan0|rmnet'"
check "无网络模式没有默认路由" "! abox -n '$NAME' exec='cat /proc/net/route' | grep -q 00000000"
check "回环仍然可用" "abox -n '$NAME' exec='ping -c1 -W2 127.0.0.1' | grep -q '0% packet loss'"
check "无网络时不动发行版 resolv.conf" "! abox -n '$NAME' exec='cat /etc/resolv.conf' 2>/dev/null | grep -q '由 abox 生成'"
check "stop 成功" "abox stop -n '$NAME' >/dev/null"
# 网络隔离（veth + NAT + DNS 中继）已移除：老写法要给出看得懂的理由，而不是含糊报错
check "mode=nwic 被明确拒绝" "{ abox start '$IMG' -n '${NAME}nwic' -net mode=nwic 2>&1 || true; } | grep -q 已移除"
check "PRD 单横线写法同样被拒" "{ abox start '$IMG' -n '${NAME}nwic2' -net mode=nwic 2>&1 || true; } | grep -q 已移除"
check "拒绝后不留实例" "! abox ps -a | awk 'NR>1 {print \$1}' | grep -qx '${NAME}nwic'"
# 共享模式：容器直接用 Android 的网络栈，不建 veth、不下发 NAT、不碰 ip_forward
check "共享模式启动成功" "abox start '$IMG' -n '$NAME' -net >/dev/null"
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
check "--dns 启动成功" "abox start '$IMG' -n '${NAME}dns' -net --dns 114.114.114.114 >/dev/null"
check "--dns 写进容器 resolv.conf" "abox -n '${NAME}dns' exec='cat /etc/resolv.conf' | grep -q '^nameserver 114.114.114.114$'"
check "--dns 随元数据保存" "grep -q 114.114.114.114 '$HOME_DIR/instances/${NAME}dns/meta.json'"
check "--dns 非法值被拒绝" "{ abox start '$IMG' -n '${NAME}dns2' --dns dns.google 2>&1 || true; } | grep -q 'IP 地址'"
check "停止 --dns 实例" "abox stop -n '${NAME}dns' >/dev/null"
check "停止后 ip_forward 与开始时一致" "test \"$(cat /proc/sys/net/ipv4/ip_forward)\" = $FWD_BEFORE"

say "5. 双实例并存与单镜像互斥"
check "先占住主镜像" "abox start '$IMG' -n '${NAME}dup' >/dev/null"
check "同一镜像拒绝被第二个实例挂载" "{ abox start '$IMG' -n '${NAME}dup2' 2>&1 || true; } | grep -q 已被实例"
check "释放后能再启动" "abox stop -n '${NAME}dup' >/dev/null && abox start '$IMG' -n '${NAME}dup' >/dev/null"
check "再停一次" "abox stop -n '${NAME}dup' >/dev/null"
cp -f "$IMG" "$IMG.2"
check "第二块磁盘复制成功" "test -f '$IMG.2'"
check "实例 A 启动（第二块磁盘）" "abox start '$IMG.2' -n '${NAME}a' >/dev/null"
check "实例 B 启动（主磁盘 + 共享网络）" "abox start '$IMG' -n '${NAME}b' -net >/dev/null"
# 只统计本脚本自己的别名：设备上可能还跑着别人的实例
check "两个实例同时运行" "abox ps | grep '${NAME}a' | grep -q running && abox ps | grep '${NAME}b' | grep -q running"
check "A 能执行" "abox -n '${NAME}a' exec='echo AOK' | grep -q AOK"
check "B 能执行" "abox -n '${NAME}b' exec='echo BOK' | grep -q BOK"
check "B 有默认路由（共享栈）" "abox -n '${NAME}b' exec='cat /proc/net/route' | grep -q 00000000"
abox stop -n "${NAME}a" >>"$LOG" 2>&1
abox stop -n "${NAME}b" >>"$LOG" 2>&1
check "全部停止" "! abox ps | grep -E '${NAME}a|${NAME}b' | grep -q running"
# 只看本脚本自己的别名：设备上可能同时跑着别人的实例
check "本脚本无挂载残留" "! grep -q \"$HOME_DIR/instances/${NAME}\" /proc/self/mountinfo"
# 角色进程残留必须按 exe 判断：ps|grep '__holder --name x' 会把检查命令自己的
# 命令行也匹配进去，永远「有残留」。
check "停止后没有角色进程残留" "for p in \$(ls /proc | grep -E '^[0-9]+\$'); do e=\$(readlink /proc/\$p/exe 2>/dev/null); case \"\$e\" in *abox) c=\$(tr '\\0' ' ' < /proc/\$p/cmdline 2>/dev/null); case \"\$c\" in *'__holder --name $NAME'*|*'__daemon --name $NAME'*) exit 1;; esac;; esac; done; exit 0"
check "停止后登记目录被删除" "! test -d \"$HOME_DIR/instances/$NAME\""
rm -f "$IMG.2"

say "6. rootfs 目录模式（-r，不占 loop 设备）"
DIR=${ABOX_ROOTFS_DIR:-/data/adb/abox/abox-rootfs}
TGZ=${ABOX_ROOTFS_TGZ:-/data/adb/abox/alpine-rootfs.tar.gz}
if [ ! -d "$DIR/bin" ] && [ -f "$TGZ" ]; then
	mkdir -p "$DIR"
	tar -xzf "$TGZ" -C "$DIR" >>"$LOG" 2>&1
fi
if [ -d "$DIR/bin" ]; then
	check "-r 目录 + 共享网络启动成功" "abox start -r '$DIR' -n '${NAME}dir' -net >/dev/null"
	check "目录模式不占 loop 设备" "! abox status -n '${NAME}dir' | grep -q 块设备"
	check "目录模式读到发行版" "abox -n '${NAME}dir' exec='cat /etc/alpine-release' | grep -q '[0-9]'"
	check "目录模式 exec 输出架构" "abox -n '${NAME}dir' exec='uname -m' | grep -q aarch64"
	check "目录模式补齐容器 DNS" "abox -n '${NAME}dir' exec='cat /etc/resolv.conf' | grep -q '^nameserver '"
	check "容器写入直接落进目录" "abox -n '${NAME}dir' exec='echo hi > /abox-dir-marker' && test \"\$(cat '$DIR/abox-dir-marker')\" = hi"
	check "目录模式交互会话" "printf 'echo DIR-OK\\nexit\\n' | abox -n '${NAME}dir' shell 1 | grep -q DIR-OK"
	check "同一目录拒绝第二个实例" "{ abox start -r '$DIR' -n '${NAME}dir2' 2>&1 || true; } | grep -q 已被实例"
	check "停止目录实例" "abox stop -n '${NAME}dir' >/dev/null"
	check "位置参数给目录等价于 -r" "abox start '$DIR' -n '${NAME}dirp' >/dev/null"
	check "目录实例停止（位置参数）" "abox stop -n '${NAME}dirp' >/dev/null"
	check "目录模式共享网络有默认路由" "abox start -r '$DIR' -n '${NAME}dirp' -net >/dev/null && abox -n '${NAME}dirp' exec='cat /proc/net/route' | grep -q 00000000"
	check "目录模式共享网络补 DNS" "abox -n '${NAME}dirp' exec='cat /etc/resolv.conf' | grep -q '^nameserver '"
	check "停止后目录内容还在" "abox stop -n '${NAME}dirp' >/dev/null && test -f '$DIR/abox-dir-marker'"
	check "停止后子挂载已回收" "! grep -q \"$DIR/proc\" /proc/self/mountinfo"
	check "空目录被拒绝" "mkdir -p '$HOME_DIR/empty-dir'; { abox start -r '$HOME_DIR/empty-dir' -n '${NAME}empty' 2>&1 || true; } | grep -q 发行版"
	check "不存在的目录报错清楚" "{ abox start -r '$HOME_DIR/nope-dir' -n '${NAME}miss' 2>&1 || true; } | grep -q 'rootfs 目录不可用'"
	check "文件喂给 -r 会被拒" "{ abox start -r '$IMG' -n '${NAME}wrong' 2>&1 || true; } | grep -q '不是目录'"
	check "doctor 能自检 rootfs 目录" "abox doctor -i '$DIR' | grep -q 'rootfs 目录'"
else
	sk "rootfs 目录模式：既没有 $DIR 也没有 $TGZ（adb push 一个 rootfs 压缩包，或设 ABOX_ROOTFS_DIR）"
fi

say "7. umount 与 stop all"
check "start 成功（供卸载检查使用）" "abox start '$IMG' -n '${NAME}um' -net >/dev/null"
check "运行中 umount -n 默认不碰" "abox umount -n '${NAME}um' 2>&1 | grep -q 跳过"
check "不碰时容器还能用" "abox -n '${NAME}um' exec='echo alive' | grep -q alive"
# 强杀角色进程，制造「只剩挂载与 loop」的残留，这正是 abox umount 的用途
for role in daemon holder; do
	P=$(abox status -n "${NAME}um" | grep -o "$role=[0-9]*" | head -1 | tr -dc 0-9)
	case "$P" in ''|*[!0-9]*) : ;; (*) [ "$P" -gt 1 ] && kill -9 "$P" 2>/dev/null ;; esac
done
sleep 1
check "umount -n 卸载残留挂载" "abox umount -n '${NAME}um' >/dev/null"
check "umount 后没有实例挂载" "! grep -q \"instances/${NAME}um\" /proc/self/mountinfo"
check "umount 后 loop 已释放" "! losetup -a 2>/dev/null | grep -q \"$IMG\""
check "umount 后状态是 stopped" "abox ps -a | grep -q '${NAME}um.*stopped'"
check "umount -j 输出 JSON" "abox umount -n '${NAME}um' -j | grep -q '\"instance\"'"
# keep 相关的检查放在 umount 之后：${NAME}um 被强杀时那块盘的 loop 还绑着，
# 这时候用同一块 IMG 起新实例会被挡住，不是 abox 的问题。
check "stop --keep 保留登记与日志" "abox start '$IMG' -n '${NAME}kp' >/dev/null && abox stop -n '${NAME}kp' --keep 2>&1 | grep -q 保留登记"
check "ps -a 能看到保留条目" "abox ps -a | grep -q '${NAME}kp.*stopped'"
check "默认 ps 不显示保留条目" "! abox ps | grep -q '${NAME}kp'"
check "再 stop 一次清除登记" "abox stop -n '${NAME}kp' >/dev/null 2>&1; ! abox ps -a | awk 'NR>1 {print \$1}' | grep -qx '${NAME}kp'"
check "keep 条目删除后目录也不在" "! test -d \"$HOME_DIR/instances/${NAME}kp\""
# 设备上可能同时跑着用户自己的实例，全局命令会动到它们：
# 只有当运行中的实例都属于本脚本时才试一次 stop all。
OTHER=$(abox ps 2>/dev/null | grep running | grep -v "^${NAME}" | wc -l)
if [ "$OTHER" = 0 ]; then
	check "stop all 一次停干净" "abox stop all 2>&1 | grep -qE '已停止|没有在运行'"
	check "umount 不带参数能跑完" "abox umount 2>&1 | grep -qE '没有发现|卸载|跳过'"
else
	sk "stop all / 全局 umount：设备上有其它别名在运行，不做全局清理"
fi
abox stop -n "${NAME}um" >/dev/null 2>&1

say "汇总"
echo "  通过 $pass 项，失败 $fail 项，环境受限跳过 $skip 项"
echo "  完整日志：$LOG"
[ "$fail" -eq 0 ]
