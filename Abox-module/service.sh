#!/system/bin/sh
# Magisk / APatch / KernelSU 开机后以 root 执行一次本脚本。
#
# 模块自带 system/bin/abox，由 magic mount 挂进 /system/bin，正常情况本来就在 PATH 里。
# 这里只补 magic mount 覆盖不到的两种情况：
#   1. 模块被禁用或移除，但 App 的「快速安装」把二进制放在 /data/adb/abox/bin/abox；
#   2. root shell 的 PATH 里没有 /system/bin（个别 ROM 的 su 域）。
# 两种情况都是「abox 装好了但敲不到」，所以先问一句 command -v，能敲到就什么都不做，
# 避免和 magic mount 的版本互相覆盖。
#
# 链接目标 /sbin、/debug_ramdisk 都是 tmpfs，重启后本来就没有；
# 这个脚本每次开机重跑，正是为了把链接补回来。

PERSIST=/data/adb/abox/bin/abox

[ -x "$PERSIST" ] || exit 0
command -v abox >/dev/null 2>&1 && exit 0

for d in /sbin /debug_ramdisk; do
  [ -d "$d" ] || continue
  if ln -sf "$PERSIST" "$d/abox" 2>/dev/null; then break; fi
done

exit 0
