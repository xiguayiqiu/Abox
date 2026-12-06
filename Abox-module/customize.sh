#!/system/bin/sh
# 由 update-binary 在解压后 source（不是独立执行），所以这里能直接用
# ui_print / abort / $MODPATH。
#
# 打包时同时放了 arm64 与 armv7 两个二进制，这里按设备 ABI 只留一个：
# 32 位设备执行 arm64 文件的表现是 "cannot execute binary file"，
# 与其让人去猜，不如在刷模块这一步就选对。

ABI=$(getprop ro.product.cpu.abi 2>/dev/null)
[ -n "$ABI" ] || ABI=$(uname -m 2>/dev/null)
ui_print "- 设备 ABI: ${ABI:-未知}"

case "$ABI" in
  *arm64* | *aarch64*)
    rm -f "$MODPATH/system/bin/abox.armv7"
    ui_print "- 安装 arm64 二进制"
    ;;
  *armeabi* | *arm*)
    if [ -f "$MODPATH/system/bin/abox.armv7" ]; then
      mv -f "$MODPATH/system/bin/abox.armv7" "$MODPATH/system/bin/abox"
      ui_print "- 安装 armv7 二进制"
    else
      abort "这个包里没有 armv7 产物（PC 上执行 make android-arm32 后重新 make module）"
    fi
    ;;
  *x86_64*)
    abort "模拟器/x86 设备需要 GOARCH=amd64 的产物：make host 后把它放进 system/bin/abox 再打包"
    ;;
  *)
    # 认不出来的 ABI 保留 arm64（主流设备），并说明怎么确认装对了
    rm -f "$MODPATH/system/bin/abox.armv7"
    ui_print "! 认不出 ABI，按 arm64 安装"
    ui_print "! 刷完请执行：su -c '/system/bin/abox version'"
    ;;
esac

rm -f "$MODPATH/system/bin/abox.armv7"

# 状态目录放 /data/adb：Magisk/APatch/KernelSU 都认这个目录，重启保留。
# 旧版默认 /data/local/tmp/abox，而 Android 11+ 会在开机后清理那里（实例状态和
# ext4 磁盘一起没）。这里只提示，不创建目录：创建会改变设备状态，交给第一次 abox start 去做。
ui_print "- 状态目录默认 /data/adb/abox（可用 ABOX_HOME 覆盖）"
if [ -d /data/local/tmp/abox ]; then
  ui_print "! 检测到旧状态目录 /data/local/tmp/abox：重启会被系统清理"
  ui_print "! 需要保留的话搬过来：mv /data/local/tmp/abox/* /data/adb/abox/"
fi
ui_print "- 需要 root：abox start / stop 会挂载 ext4、建命名空间"

# 自检：二进制必须真的能执行，否则当场失败比刷完再报错好。
if [ -x "$MODPATH/system/bin/abox" ]; then
  "$MODPATH/system/bin/abox" version >/dev/null 2>&1 ||
    ui_print "! 提示：当前上下文无法直接执行该二进制，刷完后请在 su 里验证"
fi
