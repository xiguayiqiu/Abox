#!/system/bin/sh
# abox 的 PATH 补链接脚本，装到 /data/adb/service.d/abox-path.sh。
#
# 为什么放这里：/data/adb/service.d 下的脚本由 Magisk / APatch / KernelSU 开机以 root 执行，
# 而它**不是模块**，所以不受管理器那道 metamodule 拦截（模块 module.prop 里有 metamodule=1
# 且处于停用/待重启状态时，apd/ksud 在解包之前就拒绝任何模块安装）。
# 本项目不再提供模块，开机重补链接这件事就交给这个脚本。
#
# 只做一件事：把唯一落点软链接进 root shell 的 PATH。
# 不检查 command -v abox——开机时 PATH 和登录 shell 不一样，那样会误判成「已经有了」。
# 已经是我们要的链接就跳过；别人的链接（指向别处）不抢。

BIN=/data/local/abox/bin/abox
[ -x "$BIN" ] || exit 0

for d in /data/adb/ap/bin /data/adb/ksu/bin; do
	[ -d "$d" ] || continue
	if [ -L "$d/abox" ] && [ "$(readlink "$d/abox")" = "$BIN" ]; then
		continue
	fi
	ln -sf "$BIN" "$d/abox" 2>/dev/null
done

exit 0
