#!/usr/bin/env bash
# 按设备 ABI 选对产物再推送，避免把 x86-64 或 32 位二进制推到 arm64 设备上
# （那只会得到 cannot execute binary file: Exec format error）。
#
# 用法：
#   scripts/push.sh              检测已连接设备并推送匹配的 abox
#   scripts/push.sh --check      只报告设备 ABI 与本地产物是否匹配
#   scripts/push.sh --dir DIR    推送到设备的其它目录
#     默认 /data/local/abox/bin —— abox 二进制在设备上的唯一落点（本项目不再提供模块）。
set -uo pipefail

OUT=dist
HOSTBIN=bin
TARGET_DIR=/data/local/abox/bin
CHECK_ONLY=0

while [ $# -gt 0 ]; do
	case "$1" in
	--check) CHECK_ONLY=1 ;;
	--dir) TARGET_DIR="$2"; shift ;;
	-h | --help)
		sed -n '2,8p' "$0"
		exit 0
		;;
	esac
shift
done

# elf_machine 读 ELF 第 18-19 字节（e_machine，小端）判断架构。
elf_machine() {
	local f=$1
	[ -f "$f" ] || { echo missing; return; }
	local hex
	hex=$(od -An -tx1 -j18 -N2 "$f" 2>/dev/null | tr -d ' \n')
	case "$hex" in
	3e00) echo x86-64 ;;
	b700) echo aarch64 ;;
	2800) echo arm ;;
	*) echo "unknown($hex)" ;;
	esac
}

abi_to_arch() {
	case "$1" in
	arm64-v8a | arm64) echo aarch64 ;;
	armeabi-v7a | armeabi | arm) echo arm ;;
	x86_64) echo x86-64 ;;
	*) echo unknown ;;
	esac
}

if ! command -v adb >/dev/null; then
	echo "本机没有 adb" >&2
	exit 1
fi
if ! adb get-state >/dev/null 2>&1; then
	echo "没有已连接的 adb 设备（adb devices 确认，并在手机上允许调试）" >&2
	exit 1
fi

ABI=$(adb shell getprop ro.product.cpu.abi 2>/dev/null | tr -d '\r')
[ -n "$ABI" ] || ABI=$(adb shell uname -m 2>/dev/null | tr -d '\r')
UNAME=$(adb shell uname -m 2>/dev/null | tr -d '\r')
MODEL=$(adb shell getprop ro.product.model 2>/dev/null | tr -d '\r')
WANT=$(abi_to_arch "$ABI")

echo "设备: ${MODEL:-未知}  ABI=${ABI}  uname=${UNAME:-未知}  -> 需要 ${WANT} 架构"

declare -A CANDIDATES=(
	[aarch64]="$OUT/abox-android-arm64"
	[arm]="$OUT/abox-android-arm"
	[x86-64]="$HOSTBIN/abox"
)
declare -A TARGETS=(
	[aarch64]=android-arm64
	[arm]=android-arm32
	[x86-64]=host
)

if [ "$WANT" = unknown ]; then
	echo "不支持的 ABI：${ABI}；需要为该架构编译（GOOS=linux GOARCH=<arch> CGO_ENABLED=0 make ...）" >&2
	exit 1
fi

BIN="${CANDIDATES[$WANT]}"
# 落点目录不存在就是第一次装：这里 mkdir 是正当的（它不是管理器的模块目录，
# 凭空建 /data/adb/modules/abox 才会让管理器列表里多出一个假模块）。
adb shell "su -c 'mkdir -p \"$TARGET_DIR\"'" >/dev/null 2>&1 || true

if [ ! -f "$BIN" ]; then
	if [ "$CHECK_ONLY" = 1 ]; then
		echo "本地缺少 $BIN，请执行 make ${TARGETS[$WANT]}"
		exit 1
	fi
	echo "本地缺少 $BIN，先 make ${TARGETS[$WANT]}"
	make "${TARGETS[$WANT]}" >/dev/null || exit 1
fi

HAVE=$(elf_machine "$BIN")
if [ "$HAVE" != "$WANT" ]; then
	echo "产物架构不对：$BIN 是 $HAVE，设备需要 $WANT" >&2
	echo "（这就是 Exec format error 的来源；确认 Makefile 里的 GOOS/GOARCH 没被改坏）" >&2
	exit 1
fi
echo "本地产物: $BIN ($HAVE) 匹配"

if [ "$CHECK_ONLY" = 1 ]; then
	echo "--check 模式：不推送"
	# 设备上如果已经有旧文件，顺便报告它的架构，方便定位历史遗留
	adb shell "test -f $TARGET_DIR/abox && od -An -tx1 -j18 -N2 $TARGET_DIR/abox" 2>/dev/null |
		tr -d ' \r' | sed 's/^/设备上现有文件 e_machine 字节: /'
	exit 0
fi

LOCAL_MD5=$(md5sum "$BIN" 2>/dev/null | cut -d' ' -f1)

# 直接 adb push 到目标路径有两个坑，必须绕开：
#   1) 很多 ROM 上 /data/local/tmp 是 root:root 0771，adbd(shell) 建不了文件，
#      而 adb 有时照样打印 “1 file pushed, 0 skipped”——二进制其实没换，
#      下一次排查就会拿着旧版本的行为猜新版本的 bug。
#   2) 目标文件正被实例的常驻进程执行时，覆盖会 ETXTBSY（Text file busy）；
#      先写到同目录的临时文件再 rename，换的是目录项，老进程继续跑自己的 inode。
stage_and_install() {
	local stage=/sdcard/Download/abox-push.$$.tmp
	adb push "$BIN" "$stage" >/dev/null || return 1
	adb shell "su -c 'mkdir -p \"$TARGET_DIR\" && cp \"$stage\" \"$TARGET_DIR/.abox.new\" &&
		chmod 0755 \"$TARGET_DIR/.abox.new\" && mv -f \"$TARGET_DIR/.abox.new\" \"$TARGET_DIR/abox\"'" >/dev/null
	local rc=$?
	adb shell "rm -f \"$stage\"" >/dev/null 2>&1
	return $rc
}

if ! stage_and_install; then
	echo "su 安装失败，退回直接 adb push（设备可能没有 root）" >&2
	adb shell "mkdir -p $TARGET_DIR" >/dev/null 2>&1
	adb push "$BIN" "$TARGET_DIR/abox" || exit 1
	adb shell "chmod 0755 $TARGET_DIR/abox" || exit 1
fi

REMOTE_MD5=$(adb shell "su -c 'md5sum $TARGET_DIR/abox' 2>/dev/null || md5sum $TARGET_DIR/abox" 2>/dev/null |
	tr -d '\r' | cut -d' ' -f1)
if [ -n "$LOCAL_MD5" ] && [ "$LOCAL_MD5" != "$REMOTE_MD5" ]; then
	echo "推送后校验不一致：本地 $LOCAL_MD5，设备 ${REMOTE_MD5:-读不到}" >&2
	echo "多半是目标文件正被运行中的实例执行（Text file busy）：先 abox stop 停掉所有实例再推" >&2
	exit 1
fi

# 状态目录通常是 root:root 0700，shell 直接执行会被拒；能 su 就用 su 验证。
VER=$(adb shell "su -c '$TARGET_DIR/abox version'" 2>/dev/null | tr -d '\r' | tail -1)
[ -n "$VER" ] || VER=$(adb shell "$TARGET_DIR/abox version" 2>&1 | tr -d '\r' | tail -1)
echo "设备上执行验证: ${VER:-没有输出（检查目录权限与 SELinux 上下文）}"
if adb shell "su -c '$TARGET_DIR/abox ps'" 2>/dev/null | grep -qE 'running|starting'; then
	echo "提示：还有实例在运行，它们的 __daemon/__holder 仍是旧进程；"
	echo "      要执行新代码必须 abox stop 后重新启动（abox ps 看别名）"
fi
echo "完成：$TARGET_DIR/abox (${LOCAL_MD5:-未校验})"

# root shell 里能直接敲 abox 靠 PATH 软链接。没有模块就没有开机脚本，所以把
# scripts/abox-path.sh 装到 /data/adb/service.d：三家管理器开机都会以 root 跑那里面的脚本，
# 而它不是模块，不受 metamodule 的安装拦截。脚本里只挑 /data 上的持久目录建链接
# （/sbin 是 tmpfs、/debug_ramdisk 会被 SELinux 拒）。
adb push "$(dirname "$0")/abox-path.sh" /data/local/tmp/abox-path.sh >/dev/null 2>&1 &&
	adb shell "su -c 'mkdir -p /data/adb/service.d && cp /data/local/tmp/abox-path.sh /data/adb/service.d/abox-path.sh && chmod 755 /data/adb/service.d/abox-path.sh && rm -f /data/local/tmp/abox-path.sh && sh /data/adb/service.d/abox-path.sh'" 2>/dev/null &&
	echo "开机补链接脚本: /data/adb/service.d/abox-path.sh"
adb shell "su -c 'command -v abox'" 2>/dev/null | tr -d '\r' | sed 's/^/PATH 命中: /'

# 旧版是 Magisk 模块；留着会和新落点互相冒充「已装」，管理器列表里也多一个空转模块。
if adb shell "su -c '[ -d /data/adb/modules/abox ]'" >/dev/null 2>&1; then
	adb shell "su -c 'rm -rf /data/adb/modules/abox'" >/dev/null 2>&1 &&
		echo "已移除旧模块 /data/adb/modules/abox"
fi
# 模块删掉后，/system/bin/abox 是它留下的孤儿 bind mount（APatch 11289 实测：逐个文件
# mount 上来，直接 rm 报 Device or resource busy；umount 后露出 tmpfs 的 0 字节占位文件）。
# 它排在 root shell PATH 的最前面，不删就永远敲到旧副本，新落点反而被挡住。
adb shell "su -c 'if [ -e /system/bin/abox ] && [ ! -d /data/adb/modules/abox ]; then
	umount /system/bin/abox 2>/dev/null; rm -f /system/bin/abox 2>/dev/null
	[ -e /system/bin/abox ] && echo \"挂载副本删不掉，重启后自己消失\" || echo \"已卸载 /system/bin/abox\"
fi'" 2>/dev/null | tr -d '\r'
