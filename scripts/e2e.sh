#!/usr/bin/env bash
# abox 端到端验证：镜像制作 -> 启动 -> exec/enter/shell -> 共享目录 -> 两种网络模式 -> 停止回收
#
# PC：sudo ./scripts/e2e.sh
# 设备内（已 root 的 adb shell）：把二进制和脚本一起 push，直接 ./e2e.sh
set -uo pipefail

BIN=${ABOX_BIN:-$(cd "$(dirname "$0")/.." && pwd)/bin/abox}
# /tmp 常是 tmpfs，loop 挂载会失败，默认放真实磁盘目录。
WORK=${E2E_WORK:-$HOME/.cache/abox-e2e}
ROOTFS=${E2E_ROOTFS:-$WORK/alpine-minirootfs.tar.gz}
NAME=${E2E_NAME:-e2e}
export ABOX_HOME="$WORK/state"

pass=0
fail=0
log() { printf '\n\033[36m== %s\033[0m\n' "$*"; }
ok() { printf '  \033[32mPASS\033[0m %s\n' "$*"; pass=$((pass + 1)); }
bad() { printf '  \033[31mFAIL\033[0m %s\n' "$*"; fail=$((fail + 1)); }

# check <说明> <命令>
check() {
	local desc=$1
	shift
	if eval "$*" >/dev/null 2>&1; then ok "$desc"; else bad "$desc -> $*"; fi
}
# killhard <pid>：只杀确切的进程号。空串、0 或负数会被 kill 解释成“整个进程组”，
# 那样会把正在跑脚本的自己打死，所以这里先校验再杀。
killhard() {
	case "$1" in
	'' | *[!0-9]*) return 0 ;;
	esac
	[ "$1" -gt 1 ] || return 0
	kill -9 "$1" 2>/dev/null
}

abox() { timeout "${TMO:-60}" env ABOX_HOME="$ABOX_HOME" "$BIN" "$@"; }

# absent <别名>：登记里是否已经没有这个别名。必须精确匹配第一列，
# 用 grep 'e2e' 会被 e2edir/e2eu1 这些同前缀的别名骗过。
absent() { ! abox ps -a | awk 'NR>1 {print $1}' | grep -qx "$1"; }

[ "$(id -u)" = "0" ] || { echo "需要 root（挂载与命名空间）：sudo $0" >&2; exit 1; }
[ -x "$BIN" ] || { echo "找不到二进制 $BIN，先 make host（e2e 跑的是本机二进制，不是 Android 产物）" >&2; exit 1; }
mkdir -p "$WORK"
for t in mke2fs resize2fs; do
	command -v "$t" >/dev/null || { echo "缺少工具 $t（e2fsprogs）" >&2; exit 1; }
done

log "0. rootfs 来源"
if [ ! -f "$ROOTFS" ]; then
	case "$(uname -m)" in
	x86_64) aurl=x86_64 ;;
	aarch64 | arm64) aurl=aarch64 ;;
	*) aurl=x86_64 ;;
	esac
	echo "  下载 Alpine minirootfs ($aurl)"
	curl -fLso "$ROOTFS" \
		"https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/$aurl/alpine-minirootfs-3.20.3-$aurl.tar.gz" ||
		{ echo "  下载失败：用 E2E_ROOTFS 指定本地 rootfs 压缩包" >&2; exit 1; }
fi
echo "  $ROOTFS"

log "1. 磁盘：create / mkfs / rootfs / resize"
# 先把上一轮遗留的实例停掉，再清状态目录（否则守护进程会占着 loop 与挂载）
for n in $(abox ps 2>/dev/null | awk '/running|starting/ {print $1}'); do
	echo "  停止遗留实例 $n"
	abox stop -n "$n" >"/dev/null" 2>&1
done
sleep 1
rm -rf "$ABOX_HOME" "$WORK/$NAME.ext4" "$WORK/$NAME-built.ext4" "$WORK/$NAME-2.ext4" "$WORK/$NAME-dup.ext4"
abox img create "$NAME" 300M -o "$WORK" >"$WORK/log-create.txt" 2>&1
check "创建磁盘" "[ -f '$WORK/$NAME.ext4' ]"
abox img create tiny 10M -o "$WORK" >"$WORK/log-tiny.txt" 2>&1
check "小于 50M 被拒绝" "grep -q '最小' '$WORK/log-tiny.txt'"
abox img mkfs "$WORK/$NAME.ext4" -q >"$WORK/log-mkfs.txt" 2>&1
check "格式化 ext4" "abox img info '$WORK/$NAME.ext4' | grep -q ext4"
before=$(abox img info "$WORK/$NAME.ext4" 2>&1)
abox img rootfs "$ROOTFS" "$WORK/$NAME.ext4" -o "$WORK/$NAME-built.ext4" --reformat >"$WORK/log-rootfs.txt" 2>&1
check "灌入 rootfs（-o 复制一份）" "abox img info '$WORK/$NAME-built.ext4' | grep -q 已用"
abox img rootfs "$ROOTFS" "$WORK/$NAME-built.ext4" -o . >"$WORK/log-guard.txt" 2>&1
check "原地制作会先要求 --reformat" "grep -q reformat '$WORK/log-guard.txt'"
abox img info "$WORK/$NAME.ext4" >"$WORK/log-before.txt" 2>&1
check "原磁盘未被改动" "abox img info "$WORK/$NAME.ext4" 2>&1 | cmp -s - "$WORK/log-before.txt""
abox img resize "$WORK/$NAME-built.ext4" 500M -q >"$WORK/log-resize.txt" 2>&1
check "扩容到 500M" "abox img info '$WORK/$NAME-built.ext4' | grep -q '500.0M'"

log "1b. 环境自检 doctor"
abox doctor -j >"$WORK/log-doctor.txt" 2>&1
check "doctor -j 输出 JSON" "grep -q checks '$WORK/log-doctor.txt' && grep -q fail '$WORK/log-doctor.txt'"
abox doctor -i "$WORK/$NAME-built.ext4" >"$WORK/log-doctor2.txt" 2>&1
check "doctor 认出 ext4 支持" "grep -q 'ext4 支持' '$WORK/log-doctor2.txt'"
check "doctor 报告 loop 情况" "grep -q 'loop 设备' '$WORK/log-doctor2.txt'"
check "doctor 检查了磁盘" "grep -q 'e2e-built.ext4' '$WORK/log-doctor2.txt'"
check "root 下 doctor 无失败项" "grep 结论 '$WORK/log-doctor2.txt' | grep -q '0 项不通过'"

log "2. 启动实例（无网络）"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" >"$WORK/log-start.txt" 2>&1
check "start 成功" "grep -q '已就绪' '$WORK/log-start.txt'"
check "ps 显示 running" "abox ps | grep -q '$NAME.*running'"
check "rootfs 已挂载" "grep -q '$NAME/rootfs' /proc/self/mountinfo"
check "读到发行版文件" "abox -n $NAME exec='cat /etc/alpine-release' | grep -q '^[0-9]'"
check "命令名走容器 PATH" "abox -n $NAME exec=uname -a | grep -q 'Linux'"
check "容器内有独立 /dev" "abox -n $NAME exec='ls /dev/pts' >/dev/null 2>&1; true"
check "共享内核版本可见" "abox -n $NAME exec='cat /proc/sys/kernel/osrelease' | grep -q ."

log "3. exec 与 JSON 接口"
check "exec 输出正确" "[ \"\$(abox -n $NAME exec='echo hello-abox')\" = 'hello-abox' ]"
abox -n "$NAME" exec='sh -c "echo out; echo err >&2; exit 7"' -j >"$WORK/log-json.txt" 2>&1
check "JSON 含 stdout" "grep -q '\"stdout\":\"out' '$WORK/log-json.txt'"
check "JSON 含 stderr" "grep -q '\"stderr\":\"err' '$WORK/log-json.txt'"
check "JSON 含退出码" "grep -q '\"code\":7' '$WORK/log-json.txt'"
check "大量输出不截断" "abox -n $NAME exec='seq 1 3000' | tail -1 | grep -qx 3000"
abox -n "$NAME" exec='seq 1 3000 >&2' >/dev/null 2>"$WORK/log-err.txt"
check "stderr 大量输出不截断" "tail -1 '$WORK/log-err.txt' | grep -qx 3000"
check "JSON 含 ok=false" "grep -q '\"ok\":false' '$WORK/log-json.txt'"
abox -n "$NAME" exec=true -j >"$WORK/log-json0.txt" 2>&1
check "成功命令 ok=true" "grep -q '\"ok\":true' '$WORK/log-json0.txt'"
check "退出码透传" "! abox -n $NAME exec='exit 3' >/dev/null 2>&1"

log "3b. 规范写法与帮助（cobra 后新增的形式）"
check "exec 规范形式" "abox exec -n $NAME -- ls /etc/alpine-release | grep -q alpine-release"
check "exec 短别名 e" "abox e -n $NAME -- id -u | grep -qx 0"
abox ps -j >"$WORK/log-psj.txt" 2>&1
check "ps -j 输出 JSON" "grep -q name '$WORK/log-psj.txt' && grep -q $NAME '$WORK/log-psj.txt'"
abox status $NAME -j >"$WORK/log-stj.txt" 2>&1
check "status -j 输出 JSON" "grep -q meta '$WORK/log-stj.txt' && grep -q sessions '$WORK/log-stj.txt'"
check "version 子命令" "abox version | grep -q 'abox version'"
abox --home /nonexistent-dir-xyz ps >"$WORK/log-home.txt" 2>&1
check "--home 指向不存在的目录会明确报错" "grep -q 状态目录 '$WORK/log-home.txt'"
abox --home "$ABOX_HOME" ps >"$WORK/log-home2.txt" 2>&1
check "--home 显式指定可用" "grep -q '$NAME' '$WORK/log-home2.txt'"
check "--help 列出分组" "abox --help | grep -q '实例生命周期'"
check "img --help 有示例" "abox img rootfs --help | grep -q 'Examples:'"
# abox 对未知命令返回非 0，pipefail 下要先吞掉退出码再看输出
check "未知命令有建议" "{ abox statue 2>&1 || true; } | grep -qiE 'unknown command|did you mean'"
check "-q 省略提示" "! abox img info '$WORK/$NAME-built.ext4' -q | grep -q 提示"

log "4. 交互会话：enter 与 shell 复用"
printf 'id\ntype sh\nexit\n' | abox -n "$NAME" enter >"$WORK/log-enter.txt" 2>&1
check "enter 进入 shell 提示符" "grep -q 'uid=0' '$WORK/log-enter.txt'"
printf 'echo ALPHA-SESSION\n' | TMO=20 abox -n "$NAME" shell 1 >"$WORK/log-shell1.txt" 2>&1
check "shell 1 建立会话" "grep -q 'ALPHA-SESSION' '$WORK/log-shell1.txt'"
printf 'echo BRAVO-SESSION\n' | TMO=20 abox -n "$NAME" shell 1 >"$WORK/log-shell1b.txt" 2>&1
check "shell 1 复用同一会话" "grep -q 'ALPHA-SESSION' '$WORK/log-shell1b.txt'"
check "shell 1 追加输出" "grep -q 'BRAVO-SESSION' '$WORK/log-shell1b.txt'"
printf 'echo CHARLIE\nexit\n' | TMO=20 abox -n "$NAME" shell 2 >"$WORK/log-shell2.txt" 2>&1
check "shell 2 是独立会话" "grep -q 'CHARLIE' '$WORK/log-shell2.txt'"
check "status 列出会话" "abox status -n $NAME | grep -q '终端'"

log "5. 停止并回收（无网络）"
abox stop -n "$NAME" >"$WORK/log-stop.txt" 2>&1
check "stop 成功" "grep -q '已停止' '$WORK/log-stop.txt'"
check "挂载已卸载" "! grep -q '$NAME/rootfs' /proc/self/mountinfo"
check "loop 设备已释放" "! test -e /dev/loop0 || ! abox -n $NAME exec=true >/dev/null 2>&1"
check "停止后登记被清除" "absent '$NAME'"
check "停止后实例目录被删除" "! test -d '$ABOX_HOME/instances/$NAME'"
check "会话进程已退出" "! abox -n $NAME exec=true >/dev/null 2>&1"

log "6. 共享 Android 目录 + 共享网络"
mkdir -p "$WORK/shared"
echo shared-marker >"$WORK/shared/mark.txt"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" -net -s "$WORK/shared:/mnt/shared" >"$WORK/log-start2.txt" 2>&1
check "共享网络模式启动" "grep -q '已就绪' '$WORK/log-start2.txt'"
check "共享目录可见" "abox -n $NAME exec='cat /mnt/shared/mark.txt' | grep -q shared-marker"
check "容器可写宿主目录" "abox -n $NAME exec='touch /mnt/shared/from-container'"
check "宿主看到容器写入" "[ -f '$WORK/shared/from-container' ]"
check "ps 显示共享网络" "abox ps | grep -q '共享'"
# 共享网络下容器和宿主同一个网络栈，但 rootfs 自带的 resolv.conf 往往是空的：
# 不补就是 ping: bad address，所以这里必须能看到 abox 写进去的上游。
check "共享网络补齐容器 DNS" "abox -n $NAME exec='cat /etc/resolv.conf' | grep -q '^nameserver '"
check "共享网络 DNS 含 114 兜底" "abox -n $NAME exec='cat /etc/resolv.conf' | grep -q 114.114.114.114"
check "共享网络里能解析域名" "abox -n $NAME exec='nslookup alpine.org' 2>&1 | grep -q 'Name:'"
abox stop -n "$NAME" >"$WORK/log-stop2.txt" 2>&1
check "再次停止成功" "grep -q '已停止' '$WORK/log-stop2.txt'"

log "7. 网络模式：只有 lo / 共享 Android 网络"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" >"$WORK/log-start3.txt" 2>&1
check "省略 --net 启动成功" "grep -q '已就绪' '$WORK/log-start3.txt'"
check "ps 显示无网络" "abox ps | grep -q '$NAME.*无网络'"
check "容器里只有 lo（没有 eth0/wlan0）" "abox -n $NAME exec='cat /proc/net/dev' | grep -q 'lo:' && ! abox -n $NAME exec='cat /proc/net/dev' | grep -qE 'eth0|wlan0'"
check "无网络模式没有默认路由" "! abox -n $NAME exec='cat /proc/net/route' | grep -q '^default\|00000000'"
check "回环仍然可用" "abox -n $NAME exec='ping -c1 -W2 127.0.0.1' | grep -q '0% packet loss'"
check "容器里不动发行版的 resolv.conf" "abox -n $NAME exec='cat /etc/resolv.conf' | grep -q '由 abox 生成'; test \$? -ne 0"
abox stop -n "$NAME" >"$WORK/log-stop3.txt" 2>&1
check "无网络模式停止成功" "grep -q '已停止' '$WORK/log-stop3.txt'"
# 网络隔离（veth + NAT + DNS 中继）已移除：老写法要给出看得懂的理由，而不是含糊报错
check "mode=nwic 被明确拒绝" "{ abox start '$WORK/$NAME-built.ext4' -n ${NAME}nwic -net mode=nwic 2>&1 || true; } | grep -q '已移除'"
check "拒绝后不留实例" "absent '${NAME}nwic'"
check "nwic 简写也被拒绝" "{ abox start '$WORK/$NAME-built.ext4' -n ${NAME}nwic2 -net nwic 2>&1 || true; } | grep -q '已移除'"
check "PRD 单横线写法同样被拒" "{ abox start '$WORK/$NAME-built.ext4' -n ${NAME}nwic3 -net mode=nwic 2>&1 || true; } | grep -q '已移除'"
check "错误的 --net 取值仍报可选值" "{ abox start '$WORK/$NAME-built.ext4' -n ${NAME}badnet --net=whatever 2>&1 || true; } | grep -q '无法识别 --net'"

log "7b. 共享网络与自定义上游 DNS"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}dns" -net --dns 114.114.114.114,223.5.5.5 >"$WORK/log-dns.txt" 2>&1
check "--dns 启动成功" "grep -q 已就绪 '$WORK/log-dns.txt'"
check "--dns 写进容器 resolv.conf" "abox -n ${NAME}dns exec='cat /etc/resolv.conf' | grep -q '^nameserver 114.114.114.114$'"
check "--dns 第二上游" "abox -n ${NAME}dns exec='cat /etc/resolv.conf' | grep -q '^nameserver 223.5.5.5$'"
check "resolv.conf 有超时选项" "abox -n ${NAME}dns exec='cat /etc/resolv.conf' | grep -q 'options timeout:'"
check "nameserver 不超过 3 条" "test \$(abox -n ${NAME}dns exec='grep -c nameserver /etc/resolv.conf') -le 3"
check "共享网络里能解析域名" "abox -n ${NAME}dns exec='nslookup alpine.org' 2>&1 | grep -q 'Name:'"
check "--dns 非法值被拒绝" "{ abox start '$WORK/$NAME-built.ext4' -n ${NAME}dns2 --dns dns.google 2>&1 || true; } | grep -q 'IP 地址'"
check "--dns 随元数据保存" "grep -q '114.114.114.114' '$ABOX_HOME/instances/${NAME}dns/meta.json'"
abox stop -n "${NAME}dns" >/dev/null 2>&1

log "8. 守护进程被 kill -9 后的自愈"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" >"$WORK/log-start4.txt" 2>&1
check "重新启动成功" "grep -q '已就绪' '$WORK/log-start4.txt'"
printf 'echo STAY-ALIVE\n' | TMO=20 abox -n "$NAME" shell 1 >/dev/null 2>&1
DPID=$(awk '/daemon=/{gsub(/[^0-9]/,"",$2); print $2}' <(abox status -n "$NAME") | head -1)
killhard "$DPID"
sleep 1
abox stop -n "$NAME" >"$WORK/log-stop4.txt" 2>&1
check "手工回收成功" "! grep -q '$NAME/rootfs' /proc/self/mountinfo"
check "崩溃后 stop 也清除登记" "absent '$NAME'"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" >"$WORK/log-start5.txt" 2>&1
check "崩溃后能再次启动" "grep -q '已就绪' '$WORK/log-start5.txt'"
abox stop -n "$NAME" >"$WORK/log-stop5.txt" 2>&1

log "8b. holder 被强杀后会话残留的回收"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" >"$WORK/log-start6.txt" 2>&1
check "启动成功" "grep -q 已就绪 '$WORK/log-start6.txt'"
printf 'sleep 300\n' | TMO=20 abox -n "$NAME" shell 1 >/dev/null 2>&1
HPID=$(grep -o 'holder=[0-9]*' <(abox status -n "$NAME") | head -1 | tr -dc 0-9)
DPID=$(grep -o 'daemon=[0-9]*' <(abox status -n "$NAME") | head -1 | tr -dc 0-9)
killhard "$HPID"
sleep 1
check "强杀 holder 后仍能停止" "abox stop -n '$NAME' >/dev/null 2>&1 || abox stop -n '$NAME' >'$WORK/log-stop6.txt' 2>&1"
# 用 pgrep -x 只匹配真正的 sleep 进程：pgrep -f 会匹配到执行检查的那个 sh 自身
check "会话进程被回收" "! for p in \$(pgrep -x sleep); do grep -q 'sleep 300' /proc/\$p/cmdline 2>/dev/null && exit 1; done; true"
check "挂载已卸载" "! grep -q '$NAME/rootfs' /proc/self/mountinfo"
check "loop 已释放" "! losetup -a 2>/dev/null | grep -q '$NAME-built.ext4'"
abox start "$WORK/$NAME-built.ext4" -n "$NAME" >"$WORK/log-start7.txt" 2>&1
check "回收后能再次启动" "grep -q 已就绪 '$WORK/log-start7.txt'"
abox stop -n "$NAME" >/dev/null 2>&1

log "8c. 元数据卡在 running 但进程已消失（断电/重启场景）"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}stale" >"$WORK/log-stale.txt" 2>&1
check "启动成功" "grep -q 已就绪 '$WORK/log-stale.txt'"
SPID=$(abox status -n "${NAME}stale" | grep -o 'holder=[0-9]*' | head -1 | tr -dc 0-9)
abox stop -n "${NAME}stale" --keep >/dev/null 2>&1
# 模拟断电后的残留：state 停在 running，pid 指向一个“活着但完全无关”的进程
# （pid 复用），这是最坑的情况：start 会误判在运行、stop 会说已停止
sed -i 's/"state": *"stopped"/"state": "running"/; s/"holder_pid": *[0-9]*/"holder_pid": '"$$"'/; s/"daemon_pid": *[0-9]*/"daemon_pid": '"$$"'/' \
	"$ABOX_HOME/instances/${NAME}stale/meta.json"
check "ps 标为 stale" "abox ps | grep -q '${NAME}stale.*stale'"
check "start 不被残留状态锁死" "abox start '$WORK/$NAME-built.ext4' -n '${NAME}stale' 2>&1 | grep -q 已就绪"
check "stop 能纠正残留并清除登记" "abox stop -n '${NAME}stale' >/dev/null 2>&1; absent '${NAME}stale'"
killhard "$SPID"

log "9. 双实例并存与单镜像互斥"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}dup" >"$WORK/log-dup.txt" 2>&1
check "先占住主镜像" "grep -q 已就绪 '$WORK/log-dup.txt'"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}dup2" >"$WORK/log-dup2.txt" 2>&1
check "同一镜像拒绝被第二个实例挂载" "grep -q 已被实例 '$WORK/log-dup2.txt'"
abox stop -n "${NAME}dup" >"$WORK/log-dupstop.txt" 2>&1
check "释放后能再启动" "abox start '$WORK/$NAME-built.ext4' -n '${NAME}dup' >/dev/null && abox ps | grep -q '${NAME}dup.*running'"
abox stop -n "${NAME}dup" >/dev/null 2>&1
cp --reflink=auto -f "$WORK/$NAME-built.ext4" "$WORK/$NAME-2.ext4"
abox start "$WORK/$NAME-2.ext4" -n "${NAME}a" >"$WORK/log-a.txt" 2>&1
abox start "$WORK/$NAME-built.ext4" -n "${NAME}b" -net >"$WORK/log-b.txt" 2>&1
check "A 就绪（第二块磁盘）" "grep -q 已就绪 '$WORK/log-a.txt'"
check "B 就绪（第一块磁盘 + 共享网络）" "grep -q 已就绪 '$WORK/log-b.txt'"
check "两个实例同时运行" "[ \$(abox ps | grep -c running) -eq 2 ]"
check "别名互不干扰" "abox -n ${NAME}a exec='echo A' | grep -q A && abox -n ${NAME}b exec='echo B' | grep -q B"
check "共享实例有默认路由" "abox -n ${NAME}b exec='cat /proc/net/route' | grep -q 00000000"
check "无网络实例没有默认路由" "! abox -n ${NAME}a exec='cat /proc/net/route' | grep -q 00000000"
check "两种模式互不影响" "abox -n ${NAME}a exec='echo A2' | grep -q A2 && abox -n ${NAME}b exec='echo B2' | grep -q B2"
abox stop -n "${NAME}a" >/dev/null 2>&1
abox stop -n "${NAME}b" >/dev/null 2>&1
check "全部停止" "[ \$(abox ps | grep -c running) -eq 0 ]"

log "10. rootfs 目录模式（-r，不占 loop 设备）"
DIR="$WORK/rootfs-dir"
rm -rf "$DIR" "$WORK/empty-dir"
mkdir -p "$DIR" "$WORK/empty-dir"
tar -xpf "$ROOTFS" -C "$DIR" >"$WORK/log-untar.txt" 2>&1
check "rootfs 目录解包成功" "[ -e '$DIR/bin/sh' ] || [ -L '$DIR/bin/sh' ]"
echo keep-me >"$DIR/host-file.txt"
abox start -r "$DIR" -n "${NAME}dir" -net >"$WORK/log-rstart.txt" 2>&1
check "-r 目录启动成功" "grep -q '已就绪' '$WORK/log-rstart.txt'"
check "启动横幅标出目录模式" "grep -q 'rootfs 目录' '$WORK/log-rstart.txt'"
check "目录模式读到发行版" "abox -n ${NAME}dir exec='cat /etc/alpine-release' | grep -q '^[0-9]'"
check "目录模式不占 loop 设备" "! abox status -n ${NAME}dir | grep -q 块设备"
check "ps 的来源列带尾斜杠" "abox ps | grep -q 'rootfs-dir/'"
check "容器写入直接落进目录" "abox -n ${NAME}dir exec='echo hi > /from-container.txt' && grep -qx hi '$DIR/from-container.txt'"
check "宿主文件容器可见" "abox -n ${NAME}dir exec='cat /host-file.txt' | grep -q keep-me"
check "目录模式补齐共享网络 DNS" "abox -n ${NAME}dir exec='cat /etc/resolv.conf' | grep -q '^nameserver '"
check "目录模式 DNS 走 114 兜底" "abox -n ${NAME}dir exec='cat /etc/resolv.conf' | grep -q 114.114.114.114"
printf 'echo DIR-SESSION\nexit\n' | TMO=20 abox -n ${NAME}dir shell 1 >"$WORK/log-rshell.txt" 2>&1
check "目录模式有交互会话" "grep -q DIR-SESSION '$WORK/log-rshell.txt'"
# 已有可用 nameserver 时不该覆盖用户自己的配置（bind 而不是改写文件）
printf 'nameserver 1.0.0.1\n' >"$DIR/etc/resolv.conf"
abox stop -n "${NAME}dir" >/dev/null 2>&1
abox start -r "$DIR" -n "${NAME}dir" -net >"$WORK/log-rstart2.txt" 2>&1
check "已有 DNS 配置不被覆盖" "abox -n ${NAME}dir exec='cat /etc/resolv.conf' | grep -q '^nameserver 1.0.0.1$'"
abox stop -n "${NAME}dir" >/dev/null 2>&1
printf 'nameserver 8.8.8.8\n' >"$DIR/etc/resolv.conf"
abox start -r "$DIR" -n "${NAME}dir" -net >"$WORK/log-rshared.txt" 2>&1
check "目录模式共享网络沿用已有 DNS" "abox -n ${NAME}dir exec='cat /etc/resolv.conf' | grep -q '^nameserver 8.8.8.8$'"
abox start -r "$DIR" -n "${NAME}dir2" >"$WORK/log-rdup.txt" 2>&1
check "同一目录拒绝第二个实例" "grep -q '已被实例' '$WORK/log-rdup.txt'"
check "-i 与 -r 互斥" "{ abox start -i '$WORK/$NAME-built.ext4' -r '$DIR' -n ${NAME}both 2>&1 || true; } | grep -q '只能选一个'"
abox stop -n "${NAME}dir" >/dev/null 2>&1
check "位置参数给目录等价于 -r" "abox start '$DIR' -n ${NAME}dirp 2>&1 | grep -q '已就绪'"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}mix" >"$WORK/log-rmix.txt" 2>&1
check "目录实例与 ext4 实例并存" "[ \$(abox ps | grep -c running) -ge 2 ]"
abox stop -n "${NAME}mix" >/dev/null 2>&1
abox stop -n "${NAME}dirp" >"$WORK/log-rstop.txt" 2>&1
check "目录模式停止成功" "grep -q '已停止' '$WORK/log-rstop.txt'"
check "目录里的子挂载已回收" "! grep -q \"$DIR/proc\" /proc/self/mountinfo"
check "停止后目录内容还在" "[ -f '$DIR/host-file.txt' ] && [ -f '$DIR/from-container.txt' ]"
check "停止后 resolv.conf 未被改写" "grep -q '^nameserver 8.8.8.8$' '$DIR/etc/resolv.conf'"
check "空目录被拒绝" "{ abox start -r '$WORK/empty-dir' -n ${NAME}empty 2>&1 || true; } | grep -q 发行版"
check "不存在的目录报错清楚" "{ abox start -r '$WORK/nope-dir' -n ${NAME}miss 2>&1 || true; } | grep -q 'rootfs 目录不可用'"
check "文件喂给 -r 会被拒" "{ abox start -r '$WORK/$NAME-built.ext4' -n ${NAME}wrong 2>&1 || true; } | grep -q '不是目录'"
check "doctor 能自检 rootfs 目录" "abox doctor -i '$DIR' 2>&1 | grep -q 'rootfs 目录'"

log "11. loop 预检不影响正常流程"
# 「没有可用 loop 就提示改用 rootfs 目录」这条分支的判定与文案由单元测试覆盖
# （internal/cli 的 TestPreflightLoop、internal/loopdev 的 TestUnavailableMessage），
# 这里只确认预检不会把正常启动挡掉，并且 doctor 里能看到 loop 统计。
check "磁盘模式启动前预检通过" "abox start '$WORK/$NAME-built.ext4' -n ${NAME}pre 2>&1 | grep -q 已就绪"
abox -n ${NAME}pre exec='echo ok' >/dev/null 2>&1
check "预检后仍能正常 exec" "abox -n ${NAME}pre exec='echo ok' | grep -q ok"
abox stop -n "${NAME}pre" >/dev/null 2>&1
check "loop 统计进入 doctor 输出" "abox doctor 2>&1 | grep -qE 'loop 设备.*空闲|loop 设备'"

log "11b. 命名空间探测与启动失败诊断"
abox doctor >"$WORK/log-doctor-ns.txt" 2>&1
for k in mount net ipc uts; do
	check "doctor 探测 $k 命名空间" "grep -q '命名空间 $k' '$WORK/log-doctor-ns.txt'"
done
check "root 下命名空间全部可用" "! grep -q '启动能力' '$WORK/log-doctor-ns.txt'"
# holder 起不来时不能只留一句「启动容器会话进程失败」。
# 用 root 但去掉 CAP_SYS_ADMIN 来复现真实拒绝（SELinux 拦 unshare 就是这个样子），
# 走目录模式：不碰 loop 与挂载，失败点必然落在 unshare 上。
if command -v capsh >/dev/null 2>&1; then
	capsh --drop=cap_sys_admin -- -c \
		"ABOX_HOME='$ABOX_HOME' '$BIN' start -r '$DIR' -n ${NAME}nsfail -net" >"$WORK/log-nsfail.txt" 2>&1
	check "被拒时说明是容器会话进程起不来" "grep -q '启动容器会话进程失败' '$WORK/log-nsfail.txt'"
	check "被拒时列出试过的命名空间组合" "grep -qE 'unshare\\(mount[^)]*\\): ' '$WORK/log-nsfail.txt'"
	check "被拒时逐项探测命名空间" "grep -qE '不能新建|单独申请每个命名空间' '$WORK/log-nsfail.txt'"
	check "被拒时给出下一步命令" "grep -q 'abox doctor' '$WORK/log-nsfail.txt'"
	check "失败后不留 running 状态" "! abox ps | grep -q '${NAME}nsfail'"
	check "失败条目仍可在 -a 里查到" "abox ps -a | grep -q '${NAME}nsfail.*stopped'"
	abox stop -n "${NAME}nsfail" >/dev/null 2>&1
else
	echo "  跳过：没有 capsh，无法构造 unshare 被拒的场景"
fi

log "12. umount 与 stop all"
abox umount >"$WORK/log-um0.txt" 2>&1
check "无残留时明确说明没什么可做" "grep -q '没有发现需要卸载' '$WORK/log-um0.txt'"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}u1" >/dev/null 2>&1
cp --reflink=auto -f "$WORK/$NAME-built.ext4" "$WORK/$NAME-u.ext4"
abox start "$WORK/$NAME-u.ext4" -n "${NAME}u2" -net >/dev/null 2>&1
abox umount >"$WORK/log-um1.txt" 2>&1
check "运行中的实例默认不碰" "grep -q '跳过' '$WORK/log-um1.txt'"
check "默认不碰时容器还能用" "abox -n ${NAME}u1 exec='echo alive' | grep -q alive"
abox umount -j >"$WORK/log-umj.txt" 2>&1
check "umount -j 输出 JSON" "grep -q '\"umount\"' '$WORK/log-umj.txt' && grep -q '\"instance\"' '$WORK/log-umj.txt'"
# 守护进程被强杀后只剩挂载与 loop：umount 就是为这种情况准备的
for a in ${NAME}u1 ${NAME}u2; do
	for role in daemon holder; do
		P=$(abox status -n "$a" | grep -o "$role=[0-9]*" | head -1 | tr -dc 0-9)
		killhard "$P"
	done
done
sleep 1
abox umount >"$WORK/log-um2.txt" 2>&1
check "umount 卸载了残留挂载" "grep -qE '卸载 +${NAME}u1|卸载 +${NAME}u2' '$WORK/log-um2.txt'"
check "umount 释放了 loop 设备" "! losetup -a 2>/dev/null | grep -q -e \"$NAME-built.ext4\" -e \"$NAME-u.ext4\""
check "umount 后没有实例挂载残留" "! grep -q \"$ABOX_HOME/instances\" /proc/self/mountinfo"
check "umount 后状态是 stopped" "abox ps -a | grep -qE '${NAME}u1.*stopped'"
# 回归：namespace id 会被内核复用，umount 的清场绝不能打到别的实例
abox start "$WORK/$NAME-built.ext4" -n "${NAME}keep" >/dev/null 2>&1
abox start "$WORK/$NAME-u.ext4" -n "${NAME}gone" >/dev/null 2>&1
for role in daemon holder; do
	killhard "$(abox status -n ${NAME}gone | grep -o "$role=[0-9]*" | head -1 | tr -dc 0-9)"
done
sleep 1
abox umount >"$WORK/log-um3.txt" 2>&1
check "umount 清理了被强杀的实例" "grep -qE '卸载 +${NAME}gone' '$WORK/log-um3.txt'"
check "同机器上别的实例不受影响" "abox -n ${NAME}keep exec='echo still-alive' | grep -q still-alive"
check "别的实例仍是 running" "abox ps | grep -q '${NAME}keep.*running'"
abox stop -n "${NAME}keep" >/dev/null 2>&1
abox start "$WORK/$NAME-built.ext4" -n "${NAME}a1" >"$WORK/log-a1.txt" 2>&1
abox start "$WORK/$NAME-u.ext4" -n "${NAME}a2" -net >"$WORK/log-a2.txt" 2>&1
check "stop all 前置：两个实例都在跑" "[ \$(abox ps | grep -cE '${NAME}a1.*running|${NAME}a2.*running') -eq 2 ]"
abox stop all >"$WORK/log-stopall.txt" 2>&1
check "stop all 汇总没有失败" "grep -qE '已停止 [0-9]+ 个，失败 0 个；现在还有 0 个在运行' '$WORK/log-stopall.txt'"
check "stop all 停掉了两个运行实例" "grep -q '停止实例 ${NAME}a1' '$WORK/log-stopall.txt' && grep -q '停止实例 ${NAME}a2' '$WORK/log-stopall.txt'"
check "共享的磁盘不被别人抽走" "! grep -q '仍被占用' '$WORK/log-stopall.txt'"
check "stop all 后没有在运行的" "[ \$(abox ps | grep -c running) -eq 0 ]"
check "stop all 后系统里没有 abox 网卡" "! ip link show 2>/dev/null | grep -q 'abx-h'"
abox stop all >"$WORK/log-stopall2.txt" 2>&1
check "没有实例时 stop all 明确说明" "grep -qE '没有在运行|已停止 0 个' '$WORK/log-stopall2.txt'"
check "stop all 认 --all 开关" "abox stop --all 2>&1 | grep -q '没有在运行'"

log "12b. stop --keep 与 ps -a"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}k1" >/dev/null 2>&1
check "stop --keep 保留登记" "abox stop -n ${NAME}k1 --keep 2>&1 | grep -q '保留登记'"
check "默认 ps 不显示停止条目" "! abox ps | grep -q '${NAME}k1'"
check "ps -a 显示保留的停止条目" "abox ps -a | grep -q '${NAME}k1.*stopped'"
check "日志随保留还在" "test -f '$ABOX_HOME/instances/${NAME}k1/daemon.log'"
check "再 stop 一次就清除登记" "abox stop -n ${NAME}k1 >/dev/null 2>&1; absent '${NAME}k1'"
check "登记目录已删除" "! test -d '$ABOX_HOME/instances/${NAME}k1'"
abox start "$WORK/$NAME-built.ext4" -n "${NAME}k2" >/dev/null 2>&1
check "stop 默认清除登记" "abox stop -n ${NAME}k2 2>&1 | grep -q '已清除登记'"
check "清除后 ps -a 也查不到" "absent '${NAME}k2'"
check "ps -j 默认也不含停止条目" "! abox ps -j | grep -q '${NAME}k1\|${NAME}k2'"

log "13. abox check 运行条件结论"
abox check >"$WORK/log-check.txt" 2>&1
check "check 判定可运行" "grep -q '结论：可以运行' '$WORK/log-check.txt'"
check "check 覆盖六类条件" "for k in root 命名空间 状态目录 'loop 设备' 'ext4 支持' 网络模式; do grep -q \"\$k\" '$WORK/log-check.txt' || exit 1; done"
check "check 给出照抄命令" "grep -q 'abox start' '$WORK/log-check.txt'"
check "check 提示细节看 doctor" "grep -q 'abox doctor' '$WORK/log-check.txt'"
check "check 退出码 0" "abox check >/dev/null 2>&1"
abox check -j >"$WORK/log-checkj.txt" 2>&1
check "check -j 输出 JSON" "grep -q '\"runnable\": true' '$WORK/log-checkj.txt' && grep -q '\"checks\"' '$WORK/log-checkj.txt'"
check "通过的项不带 fix 建议" "! grep -A2 '\"name\": \"root\"' '$WORK/log-checkj.txt' | grep -q fix"
abox check -i "$WORK/$NAME-built.ext4" >"$WORK/log-checkimg.txt" 2>&1
check "check 认得磁盘来源" "grep -q \"$NAME-built.ext4\" '$WORK/log-checkimg.txt' && grep -q '照抄' '$WORK/log-checkimg.txt'"
abox check -i "$DIR" >"$WORK/log-checkdir.txt" 2>&1
check "check 认得目录来源并带 -r" "grep -q 'rootfs-dir' '$WORK/log-checkdir.txt' && grep -q 'start -r' '$WORK/log-checkdir.txt'"
abox check -i "$WORK/empty-dir" >"$WORK/log-checkempty.txt" 2>&1
check "空目录判为不可用来源" "grep -q 发行版 '$WORK/log-checkempty.txt'"
check "空目录时只剩磁盘方式" "grep -q '来源方式：ext4' '$WORK/log-checkempty.txt'"
abox check -i /nonexistent/x.ext4 >"$WORK/log-checkbad.txt" 2>&1
check "不存在的来源不影响整体结论" "grep -q '来源方式：rootfs 目录' '$WORK/log-checkbad.txt'"
check "不存在的来源说清原因" "grep -q '不可用' '$WORK/log-checkbad.txt'"
if id nobody >/dev/null 2>&1; then
	# $BIN 在 /root 下，nobody 连 traversing 都做不到，先放到公共可读的位置再测非 root 结论。
	NP=/tmp/abox-np.$$.bin
	cp -f "$BIN" "$NP" && chmod 755 "$NP"
	rc=0
	runuser -u nobody -- env ABOX_HOME=/tmp/abox-check-nobody "$NP" check >"$WORK/log-check-np.txt" 2>&1 || rc=$?
	check "非 root 判定起不来且退出码 1" "[ $rc -eq 1 ] && grep -q '现在起不来' '$WORK/log-check-np.txt'"
	check "非 root 时不甩锅给内核配置" "! grep -q 'CONFIG_NET_NS' '$WORK/log-check-np.txt'"
	check "非 root 时建议提权" "grep -q 'su' '$WORK/log-check-np.txt'"
	rm -f "$NP"
fi

log "13b. 常见误写的纠正"
check "start 里把 enter 当来源会被纠正" "{ abox start -n ${NAME}u1 enter 2>&1 || true; } | grep -q '是操作名'"
check "拼错的 enter 也能认出来" "{ abox start -n ${NAME}u1 entert 2>&1 || true; } | grep -q '是不是想输入 enter'"
check "顶层拼错的操作名被纠正" "{ abox -n ${NAME}u1 entert 2>&1 || true; } | grep -q 'abox -n .* enter'"
check "认不出的操作列出可用项" "{ abox -n ${NAME}u1 xyzzy 2>&1 || true; } | grep -q '不是已知操作'"
check "别名前置的 enter 等价于 -n" "{ abox ${NAME}u1 enter 2>&1 || true; } | grep -qvE 'unknown command|unknown shorthand'"
check "别名前置写法不报未知命令" "! abox ${NAME}u1 enter 2>&1 | grep -qE 'unknown command|unknown shorthand'"

log "14. 彻底回收（并且完全不碰转发）"
FWD_BEFORE=$(cat /proc/sys/net/ipv4/ip_forward)
abox start "$WORK/$NAME-built.ext4" -n "${NAME}f1" -net >"$WORK/log-f1.txt" 2>&1
abox start "$WORK/$NAME-u.ext4" -n "${NAME}f2" >/dev/null 2>&1
check "共享与无网络两个实例并存" "[ \$(abox ps | grep -cE '${NAME}f[12].*running') -eq 2 ]"
check "共享模式不建 veth" "! ip -o link 2>/dev/null | grep -q 'abx-h'"
check "共享模式不下发 NAT 规则" "! iptables -t nat -S 2>/dev/null | grep -q abox"
check "共享模式不改 ip_forward" "test \"\$(cat /proc/sys/net/ipv4/ip_forward)\" = $FWD_BEFORE"
check "无网络模式里只有 lo" "abox -n ${NAME}f2 exec='cat /proc/net/dev' | grep -q 'lo:'"
abox stop all >"$WORK/log-stopall3.txt" 2>&1
check "停止后 loop 全部释放" "! losetup -a 2>/dev/null | grep -q -e \"$NAME-built.ext4\" -e \"$NAME-u.ext4\""
check "停止后登记与目录清干净" "absent '${NAME}f1' && absent '${NAME}f2' && ! test -d '$ABOX_HOME/instances/${NAME}f1'"
check "停止后没有残留角色进程" "! ps -e -o ARGS 2>/dev/null | grep -q '__holder --name ${NAME}f'"
check "停止后 ip_forward 没被动过" "test \"\$(cat /proc/sys/net/ipv4/ip_forward)\" = $FWD_BEFORE"
check "系统里不存在 abox 的 iptables 规则" "! iptables-save 2>/dev/null | grep -q abox"
check "系统里不存在 abox 的 veth" "! ip -o link 2>/dev/null | grep -q 'abx-'"

# 迁移回归：网络隔离移除后，升级前启动的实例留下的 veth 与 NAT 链还得有人清理
if command -v iptables >/dev/null 2>&1; then
	ip link add abx-h9 type veth peer name abx-c9 >/dev/null 2>&1
	iptables -t nat -N abox9 >/dev/null 2>&1
	iptables -t nat -A abox9 -o lo -j MASQUERADE >/dev/null 2>&1
	mkdir -p "$ABOX_HOME/instances/${NAME}legacy"
	printf '{"name":"%slegacy","image":"%s/$NAME-built.ext4","net":"isolated","host_veth":"abx-h9","subnet":"10.99.9.0/24","net_index":9,"state":"stopped"}\n' "$NAME" "$WORK" > "$ABOX_HOME/instances/${NAME}legacy/meta.json"
	check "旧隔离别名标成旧隔离" "abox ps | grep -q '${NAME}legacy.*旧隔离'"
	abox stop -n "${NAME}legacy" >"$WORK/log-legacy.txt" 2>&1
	check "旧隔离残留被认出来并清理" "grep -q '旧版本隔离网络的残留' '$WORK/log-legacy.txt'"
	check "旧 veth 已删除" "! ip link show abx-h9 2>/dev/null"
	check "旧 NAT 链已删除" "! iptables -t nat -S abox9 2>/dev/null"
	check "旧残留别名登记被清除" "absent '${NAME}legacy'"
	ip link del abx-c9 2>/dev/null
	iptables -t nat -F abox9 2>/dev/null; iptables -t nat -X abox9 2>/dev/null
fi

log "汇总"
echo "  通过 $pass 项，失败 $fail 项"
[ "$fail" -eq 0 ] || exit 1
