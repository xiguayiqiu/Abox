#!/system/bin/sh
# abox 设备端状态清零：停掉所有实例、杀掉残留进程、卸载泄漏的挂载。
#
# 磁盘模式（ext4 + loop）已整体删除，本脚本不再碰 loop 设备；
# 老版本留下的绑定用 losetup -d /dev/block/loopN 手工解。
#
# 用法（PC）：adb push scripts/device-reset.sh /data/local/tmp/
#            adb shell su -c sh /data/local/tmp/device-reset.sh
# 正常停止实例请用 abox stop -n <别名>；这个脚本只用于崩溃/断电后的兜底。
BIN_DIR=${ABOX_BIN_DIR:-/data/adb/abox/bin}
PATH="$BIN_DIR:$PATH"

echo "== 现有实例 =="
abox ps
for n in $(abox ps | awk '$2=="running"||$2=="starting" {print $1}'); do
	echo "-- stop $n"
	abox stop -n "$n"
done
echo "== 残留进程 =="
ps -A -o PID,ARGS 2>/dev/null | grep -E "__daemon|__holder" | grep -v grep
for p in $(ps -A -o PID,ARGS 2>/dev/null | grep -E "__daemon|__holder" | grep -v grep | awk '{print $1}'); do
	echo "-- kill $p"
	case "$p" in (*[!0-9]* | "") : ;; (*) [ "$p" -gt 1 ] && kill -9 "$p" 2>/dev/null ;; esac
done
echo "== 挂载残留 =="
grep abox /proc/self/mountinfo | awk '{print $5}' | while read -r m; do
	echo "-- umount $m"
	umount -l "$m" 2>&1
done
echo "== 清理后 =="
abox ps
grep -c abox /proc/self/mountinfo
