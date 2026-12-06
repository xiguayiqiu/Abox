# Abox-module —— 把 abox 装进系统的 Magisk 模块

刷完这个模块后，`abox` 就是 `/system/bin/abox`：任何 root shell、`adb shell su -c`、
以及用 root 调命令的 App 都能直接执行，不需要再记 `/data/adb/abox/bin/abox` 这种路径。

## 目录结构

```
Abox-module/
  module.prop                              模块元信息（版本由 make module 注入）
  customize.sh                             按设备 ABI 选二进制、说明与自检
  service.sh                               开机兜底：PATH 里没有 abox 时补软链接（见下）
  sepolicy.rule                            默认只有注释（见下）
  system/bin/                              打包时由 make 放入二进制
  META-INF/com/google/android/update-binary 最小安装器（只依赖 sh + unzip）
  META-INF/com/google/android/updater-script #MAGISK
```

打包产物在 `dist/abox-magisk-v<版本>.zip`，**不入库**（`.gitignore` 已忽略 `dist/`）。

## 构建与安装

```bash
make module            # → dist/abox-magisk-v0.2-beta.zip（内含 arm64 与 armv7 两个产物）
make module-install    # 推到设备并调用 magisk --install-module，之后重启
```

也可以手动：Magisk App → 模块 → 从本地安装 → 选那个 zip → 重启。
APatch / KernelSU 用各自管理器的模块安装入口，zip 通用——`make module-install` 走的是
`magisk --install-module`，在 APatch/KernelSU 设备上会失败并打印手动安装指引，这是预期行为。

安装器解压优先用管理器注入的 `BB`（内建 busybox），退回系统 `unzip`、`busybox unzip`。
实测一加设备的 `toybox` 没有 `unzip`，所以裸 recovery 里刷可能报「找不到可用的 unzip」——
从 Magisk/APatch/KernelSU 的模块入口刷就不会遇到。

## 为什么能进 PATH

Magisk 的 magic mount 会把模块里的 `system/bin/abox` 叠加挂载到 `/system/bin`，
`/system/bin` 本来就在所有进程的 PATH 里，所以 `abox` 直接可用；文件上下文是
`system_file`，shell 与 su 域都能执行。**不注册服务、不开机自启**：abox 是按需启动实例的
CLI，常驻的 `__daemon` / `__holder` 由 `abox start` 自己拉起，模块不该额外造一个后台进程。

## SELinux

`sepolicy.rule` 默认全是注释。原因：`abox start` 需要 root 域里的 mount 与 unshare 权限，
Magisk/APatch/KernelSU 给的 `su` 域本来就允许；额外规则反而容易把设备策略搞乱。
只有当刷完模块后 `su -c 'abox start ...'` 仍然报 `operation not permitted` 时，
才按注释里对应的行打开规则并重新打包。

## 验证与卸载

```bash
adb shell su -c 'abox version'                 # 应该打印版本号，而不是 "not found"
adb shell su -c 'command -v abox'              # /system/bin/abox
adb shell su -c 'abox start -r /data/adb/abox/alpine-rootfs -n alpine -net'
```

App 的「快速安装」不落在这里，它写 `/data/adb/abox/bin/abox`（同样是持久目录，
`/data/local/tmp` 会被开机清理，所以不用那儿）；模块被禁用时由 `service.sh` 把它补进 PATH。

卸载：Magisk App 里删掉模块并重启即可。模块只往 `/system/bin` 叠加了一个二进制，
不改动系统分区，也不碰 `/data`；实例状态目录（默认 `/data/adb/abox`）与你的
磁盘 / rootfs 目录都不归模块管，删掉不会丢数据。

## 常见问题

- **`abox: command not found`**：没重启，或模块被 Magisk 标记为 disabled；
  `su -c 'ls -Z /system/bin/abox'` 看它到底挂上没有。
- **`cannot execute binary file`**：ABI 不匹配。`customize.sh` 按
  `ro.product.cpu.abi` 选二进制，认不出来时会保留 arm64；老 32 位设备需要
  `make android-arm32` 后重新 `make module`。
- **`Permission denied` 执行 abox**：文件权限或上下文没设上（多数是手工塞 zip 绕过了
  `customize.sh`）；`su -c 'chmod 0755 /data/adb/modules/abox/system/bin/abox'` 后重启。
- **状态目录**：模块版和裸二进制行为一致，`ABOX_HOME` 优先级仍是
  `ABOX_HOME` > `/data/adb/abox`（有 root 管理器的 /data/adb）> `/data/local/tmp/abox` > `~/.abox`。
`/data/local/tmp` 会被 Android 开机清理，所以不再作为默认位置。
