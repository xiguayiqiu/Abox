# 更新日志

本文件记录 abox 每个版本的变化。只列用户可感知的变化与影响使用/构建的决策，
实现细节请看代码与提交历史。abox 二进制的版本唯一来源是 `cmd/abox/main.go` 的 `const VERSION`；
App 的 `+pN`（如 `0.3+p1`）只是 App 自己的修订号，不参与 abox 版本判断。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。
---
# 2026-12-16 v0.3.6（App 0.3.2 / arun 0.2.1）

### 变更
- **容器 exec 环境不再泄漏 Android 宿主变量**：登录 shell 从父进程继承的
  `BOOTCLASSPATH` / `DEX2OATBOOTCLASSPATH` / `LD_LIBRARY_PATH` / `ANDROID_*` 等宿主
  变量会被滤掉；PATH 强制为容器标准目录（滤掉 `/system`、`/apex`、`/vendor`、
  `/product`、`/odm`、`/data/` 宿主段）。此前容器里的工具可能选到宿主 `/system/bin`
  版本、动态库指向宿主 `/system/lib`，行为不可预期。
- **服务管理页**：新增 enable/disable 按钮（三种模式统一走 arun 的 SetEnabled）、
  日志查看拆成独立整页 Activity（顶部可刷新）；toolbar 标题去掉「(arun)」字样。
- **帮助新增两条**：「为什么 Wi-Fi 无法进入监听模式」与「为什么硬件接管会失效」。
- **独立 netns 启动提示**说明无线设备（wlan0）在独立网络空间里不可见。

### 修复
- **arun 0.2.1**：修复 `kBackoffUp` 文案缺失（backing off 状态的 UP 列显示
  `arun:i18n-missing-39`）；systemd 单元 `-` 前缀剥离、RuntimeDirectory 创建、
  ExecStart `$VAR` 展开、模板实例化等解析问题。
- **容器无线/硬件可见性**：`/dev` 与共享网络栈本就透传，配合环境净化后
  wifite/airmon-ng 能正常枚举无线接口；内置 Wi-Fi 芯片普遍只支持 managed 模式，
  监听模式需外接 USB 网卡（见帮助）。

---
# 2026-12-11 v0.3.1+p3

### 变更
- **虚拟机安装改为标准 Linux ISO 安装**：`abox vm create/start --iso <安装盘>` 把安装 ISO
  挂成光驱并从光盘优先引导。x86_64 走 IDE 光驱，aarch64 的 `virt` 机型走 USB 光驱
  （edk2 带 USB 驱动）；装进磁盘后 `abox vm edit --clear-iso` 收回光盘，改从磁盘引导。
- **已有系统的磁盘不用 ISO**：不传 `--iso` 就直接从磁盘引导；App 的安装 ISO 字段可留空。
- **挂 ISO 自动开 VNC**：安装器的 boot menu 在视频控制台上，没有画面装不了系统；
  启动时检测到 ISO 会自动启用 VNC（App 的「桌面」直接打开）。平时 VNC 仍然默认关闭。
- **修 aarch64 ISO 的 VNC “Display output is not active.”**：Alpine 等 aarch64 ISO 的 GRUB
  不给 `console=tty0`，内核输出全在串口，VNC 只剩 QEMU 的占位提示。现在 aarch64 + ISO
  启动时从 ISO 里解析 GRUB 配置，提取内核/initramfs 直接引导，补上 `console=tty0`
  （串口仍在，App 的「控制台」照常可用）；解析失败才回退固件引导。
- **新建虚拟机只填容量**：`abox vm create -n <别名> --size 8G` 自动在
  `/data/local/Abox/Images/<别名>.qcow2` 建盘并直接使用；同名盘已存在时沿用、不覆盖
  （里面可能已装好系统），不需要单独创建磁盘或手填镜像路径。`-i` 仍可显式指定别的镜像。
- **App 新建虚拟机表单**：只填别名与磁盘容量（安装 ISO 可选），磁盘路径由 abox 按别名生成；
  挂 ISO 时 VNC 开关自动打开，编辑表单可改/清除 ISO。
- **VNC 输入支持触摸鼠标与物理鼠标**：触摸下点按=左键、长按=右键、拖动=左键拖拽、
  双指上下=滚轮、双指轻点=右键；工具条可切换「触摸板」模式（滑动移动光标、本地光标指示）。
  USB/蓝牙鼠标接上 Android 后，悬停移动、左右中键、滚轮都直接转成 RFB 指针事件；
  USB/蓝牙键盘的字符、方向键、功能键与 Shift/Ctrl/Alt/Meta 等修饰键都按按下/抬起成对
  发给客户机（不再出现按键卡住），实体键鼠可以直接装机、操作桌面。
- **VNC 断线自动重连**：内置客户端在连接被意外断开时按 0.3/0.6/1.2/2.4/3 秒退避重连，
  最多 5 次；旧连接的迟到回调不会再覆盖新连接状态；Raw 帧解码改为整字读取，
  大画面更新时读线程不容易积压。断线原因写入 logcat（tag `abox-vnc`）。
- **设备模拟可选**：新建/编辑虚拟机窗口与 CLI 都可选芯片组（q35/pc/virt）、
  网卡（virtio/e1000/e1000e/rtl8139/none）、声卡（none/hda/ac97/virtio）、
  USB 平板（usb-tablet 绝对坐标，默认开）与 Android 目录共享（virtio-9p，
  挂载标签 hostshare）。共享目录需要新版运行时（构建时 `--enable-virtfs --enable-attr`，
  运行时带 `share/abox/capabilities` 标记；旧运行时会明确拒绝并提示重装）。

---
# 2026-12-10 v0.3.1+p2
### 修复
- **App 启动的容器里 glibc 程序被 SIGSYS 杀掉（退出码 159）**：App 用 `su -c` 拉起 abox 时，Android 应用级的 seccomp 过滤器链会一路带进容器；su 之后它处于「链还在、`Seccomp: 0`」的休眠状态，glibc 本来不受影响。v0.3.2 在会话入口再装一层过滤器，`prctl(PR_SET_SECCOMP)` 会把这条继承链一起激活，Kali 的 bash/dash、coreutils 这类 glibc 程序一启动就踩到应用白名单外的 syscall 收到 SIGSYS；Alpine/busybox（musl）和 adb/root 直启的实例不受影响。现在入口检测到已有继承过滤器（`Seccomp_filters > 0`）就**跳过本层黑名单并写入日志**，容器恢复可运行；adb、root 终端、开机服务这类干净起点仍在入口安装黑名单。
- **跳过黑名单不会放过 reboot/kexec/模块加载**：会话入口无条件从 capability bounding set 丢掉 `CAP_SYS_BOOT`（`reboot`、`kexec_load`/`kexec_file_load`）与 `CAP_SYS_MODULE`（`init_module`/`finit_module`/`delete_module`）。这层不依赖 seccomp，App 启动的容器里照样生效，bset 只能缩小，容器内 setuid-root 也加不回来。`CAP_SYS_ADMIN` 保留给容器内 mount，所以 `swapon`/`swapoff` 只在能装黑名单的干净起点上被拦。
- **版本号**：abox 二进制升到 `v0.3.3`（唯一来源 `cmd/abox/main.go` 的 `const VERSION`），APK 内置的那份与 `abox.version` 标记跟着一起升。

### 修复
- **特殊按键长按不能连发**：方向键、翻页、Home/End、Ins/Del/退格按住后到长按阈值开始连发（60ms 一颗）；ESC/Enter/Tab 不连发，避免误执行。
- **CTRL/SHIFT 粘键不会一次性熄灭**：带粘键按特殊按键（文本或功能键）或外接键盘按键后自动清掉修饰；文本 payload 也会套用 Shift/Ctrl/Alt（如 `a` 变 `^A`、加 ESC 前缀）。
### 修改
- **版本号**：App 升到 `0.3.1+p2`（versionCode 304，APK 叫 `Aboxapp-v0.3.1+p2.apk`）；本版只动 App/终端，基线仍是 `0.3.1`，内置二进制已随上面的 `v0.3.2` 升级。