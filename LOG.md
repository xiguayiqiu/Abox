# 更新日志

本文件记录 abox 每个版本的变化。只列用户可感知的变化与影响使用/构建的决策，
实现细节请看代码与提交历史。abox 二进制的版本唯一来源是 `cmd/abox/main.go` 的 `const VERSION`；
App 的 `+pN`（如 `0.3+p1`）只是 App 自己的修订号，不参与 abox 版本判断。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

---
# 2026-12-11 v0.3.5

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

### 移除
- **App 磁盘工具的「新建」入口**（连同 rootfs 注入与创建阶段进度条）：系统改由 ISO 安装，
  磁盘工具只保留扩容与格式化。

---
# 2026-12-11 v0.3.4

### 新增
- **`abox vm`：用 QEMU 跑一台无 GUI 的标准 Linux 虚拟机**。与容器（共享 Android 内核）不同，
  虚拟机里是独立的内核与发行版；交互面只有串口控制台（`abox vm console`，Ctrl-] 脱离），
  不提供图形界面。命令：`abox vm env / start / stop / ps / status / console / seed`。
- **独立网络 + 端口映射**：客户机跑在 QEMU 用户态网络（SLIRP，10.0.2.0/24）里，
  宿主与局域网只能通过 `-p 宿主端口:客户机端口[:tcp|udp]` 访问虚拟机内部服务；
  映射默认只绑 `127.0.0.1`，`--lan` 才绑 `0.0.0.0`。
- **cloud-init 种子盘**：`--root-password`（可选 `--ssh-key`）会自动生成卷标 `cidata` 的
  ISO 种子盘并挂成第二块盘，官方云镜像第一次开机即可用 root 登录；也可以
  `abox vm seed -o seed.iso ...` 单独生成。种子盘是 ISO9660 + Rock Ridge，
  文件名保持精确的 `user-data` / `meta-data`（普通 ISO 会变大写，cloud-init 不认）。
- **双客户机架构**：x86_64 与 aarch64 都支持，`--arch auto` 按镜像文件名判定；
  宿主架构与客户机一致且 `/dev/kvm` 可用时自动用 KVM，否则 TCG 全模拟。
  x86_64 走随包的 SeaBIOS，aarch64 走随包的 edk2 UEFI 固件（官方 aarch64 云镜像都是 UEFI 引导）。
- **App「虚拟机」页**：底部导航新增第四个页签，可安装 QEMU 运行时、选镜像、
  填端口映射/内存/CPU/架构、启停虚拟机；`make app` 会把 `make qemu` 的产物打进 APK。
- **磁盘工具（`abox vm disk`）**：在设备上直接创建 qcow2/raw 镜像，支持 ext4 格式化、
  rootfs 注入（目录或 tar 包，mke2fs -d）、扩容（qcow2 会先转 raw 扩文件系统再转回）与信息查看。
  运行时里随包带 mke2fs/e2fsck/resize2fs/dumpe2fs（NDK 交叉编译，动态链接 bionic），全程用户态，不需要 loop。
- **随时编辑虚拟机**：`abox vm edit` 可改内存/CPU/架构/镜像/端口映射/局域网开关；
  运行中的改动下次启动生效。App 的虚拟机卡片新增「编辑」，端口对局域网开放时直接显示 `IP:端口`。
- **创建磁盘显示阶段进度**：`abox vm disk create --progress` 输出 `ABOX_STAGE=create/format/inject/convert/done`，
  App 的磁盘工具按「创建磁盘 → 格式化 → 注入系统」高亮当前步骤并显示进度条，长任务不再像卡死。
- **修复偶发的「QEMU 进程已退出」**：启动后进程在 fork 与 exec 之间有一小段 `/proc/<pid>/cmdline` 为空，
  旧的就绪等待会把这段当成进程退出；改为先探存活、再等归属标记出现。
- **虚拟机删除对齐容器**：删除时三选一——彻底删除（登记+镜像）/ 只删登记 / 取消；
  镜像只在 abox 管理目录内允许删除，且被其它虚拟机登记使用时禁用并写明占用者。
- **QEMU 运行时安装入口移到「状态」页**：运行时状态/安装/重装与 abox 二进制安装放在一起，
  「虚拟机」页只保留虚拟机本身。
- **虚拟机列表默认显示全部**：新建的方案是「已停止」，之前默认标签是「运行中」，会出现
  「点了刷新说没有、建完又全冒出来」的错觉；现在默认「全部」，`运行中` 只是过滤。
- **只建方案不启动**：`abox vm create` 只写登记（stopped），App 的「新建虚拟机」不再
  顺手启动——建完出现在「已停止」，点「启动」才跑。
- **VNC 默认关闭**：`--vnc` 显式开启；开启「局域网可访问」时 VNC 一并绑 0.0.0.0。
- **VNC 桌面 + 自带客户端**：`abox vm start --vnc` 给虚拟机挂 GPU 并在 127.0.0.1:5900 起 VNC
  （x86_64 用标准 VGA，aarch64 用 virtio-gpu；运行时补齐 vgabios 与 keymaps）；App 卡片新增「桌面」，
  用新的独立 `:vnc` 模块里的 RFB 3.8 客户端直接打开，支持鼠标与键盘。VNC 只绑回环，
  PC 侧可 `adb forward tcp:5900 tcp:5900` 接入。`vm edit --vnc=false` 可随时关闭。
- **停止不再丢登记**：`abox vm stop` 默认保留别名与配置（种子盘、端口映射都在），
  在 `abox vm ps -a` / App 的「已停止」里一键再启动；要清理登记用 `--forget`（镜像文件不删），
  App 卡片对应一个带确认的「删除」。
- **版本号**：abox 二进制升到 `v0.3.4`（唯一来源 `cmd/abox/main.go` 的 `const VERSION`），
  APK 内置的那份与 `abox.version` 标记跟着一起升。旧二进制上没有 `abox vm`，
  升级 App 后按安装卡片提示重装二进制。**App 自身版本未动**（仍是 `0.3.1+p2`，
  versionCode 304）；要发版时再决定是否升 `+pN` 基线。

### 构建
- **`make qemu`**：用 NDK 把 QEMU 11.1.4 交叉编译成 Android arm64 运行时
  （只含 x86_64/aarch64 两个 system 目标），产物 `dist/qemu-android-arm64.tar.gz`。
  依赖（glib/libffi/pcre2/pixman/libfdt/libslirp 等）全部从源码静态编入；QEMU 自身
  动态链接 bionic 的 libc/libm——实测 Android 17 上静态 bionic 二进制会被
  `TLS segment is underaligned` 拒绝，即使补齐对齐也会在启动时崩溃，所以只能走动态。
  另有两处无 GUI 相关参数：`-vga none`（q35 默认显卡要加载 vgabios ROM）、
  网卡 `romfile=` 关掉 PXE option ROM，这样运行时只需 SeaBIOS 与 edk2 两个固件。
  Android 适配补丁与 aarch64 setjmp 垫片来自 Termux 的 qemu 配方。`make qemu-clean` 清中间产物。
- **`make vm-e2e`**：本机用「假 QEMU」跑通 start/ps/status/console/stop 与种子盘校验（21 项）。

### 已知限制
- x86_64 客户机在手机上只能 TCG 全模拟，速度约原生 1/10；多数 Android 内核没有 `/dev/kvm`。
- 种子盘依赖镜像里的 cloud-init；不带 cloud-init 的镜像要自己准备账号，或用直接引导。
- 串口只有一个客户端，第二个 `abox vm console` 要等前一个断开。

---
# 2026-12-10 v0.3.3
### 修复
- **App 启动的容器里 glibc 程序被 SIGSYS 杀掉（退出码 159）**：App 用 `su -c` 拉起 abox 时，Android 应用级的 seccomp 过滤器链会一路带进容器；su 之后它处于「链还在、`Seccomp: 0`」的休眠状态，glibc 本来不受影响。v0.3.2 在会话入口再装一层过滤器，`prctl(PR_SET_SECCOMP)` 会把这条继承链一起激活，Kali 的 bash/dash、coreutils 这类 glibc 程序一启动就踩到应用白名单外的 syscall 收到 SIGSYS；Alpine/busybox（musl）和 adb/root 直启的实例不受影响。现在入口检测到已有继承过滤器（`Seccomp_filters > 0`）就**跳过本层黑名单并写入日志**，容器恢复可运行；adb、root 终端、开机服务这类干净起点仍在入口安装黑名单。
- **跳过黑名单不会放过 reboot/kexec/模块加载**：会话入口无条件从 capability bounding set 丢掉 `CAP_SYS_BOOT`（`reboot`、`kexec_load`/`kexec_file_load`）与 `CAP_SYS_MODULE`（`init_module`/`finit_module`/`delete_module`）。这层不依赖 seccomp，App 启动的容器里照样生效，bset 只能缩小，容器内 setuid-root 也加不回来。`CAP_SYS_ADMIN` 保留给容器内 mount，所以 `swapon`/`swapoff` 只在能装黑名单的干净起点上被拦。
- **版本号**：abox 二进制升到 `v0.3.3`（唯一来源 `cmd/abox/main.go` 的 `const VERSION`），APK 内置的那份与 `abox.version` 标记跟着一起升。

# 2026-12-10 v0.3.2
### 修改
- **容器加固**：会话入口 `__entry` 安装 seccomp 黑名单（拒绝 `reboot`、`kexec_load`/`kexec_file_load`、`init_module`/`finit_module`/`delete_module`、`swapon`/`swapoff`），交互/exec/自启三类会话实测 `Seccomp: 2`；cgroup 给容器留 90% 内存（`memory.max`，写在 `/sys/fs/cgroup/apps/abox-<别名>`）；CPU 组在测试机上被 SELinux 拒绝写，日志明确降级；holder 设 `RLIMIT_CORE=0`。seccomp 是 per-thread 的，所以不在 holder 里装，而是装在每个被 exec 替换的会话进程里。
- **版本号**：abox 二进制升到 `v0.3.2`（唯一来源 `cmd/abox/main.go` 的 `const VERSION`），APK 内置的那份与 `abox.version` 标记跟着一起升。

# 2026-12-10 v0.3.1+p2
### 修复
- **特殊按键长按不能连发**：方向键、翻页、Home/End、Ins/Del/退格按住后到长按阈值开始连发（60ms 一颗）；ESC/Enter/Tab 不连发，避免误执行。
- **CTRL/SHIFT 粘键不会一次性熄灭**：带粘键按特殊按键（文本或功能键）或外接键盘按键后自动清掉修饰；文本 payload 也会套用 Shift/Ctrl/Alt（如 `a` 变 `^A`、加 ESC 前缀）。
### 修改
- **版本号**：App 升到 `0.3.1+p2`（versionCode 304，APK 叫 `Aboxapp-v0.3.1+p2.apk`）；本版只动 App/终端，基线仍是 `0.3.1`，内置二进制已随上面的 `v0.3.2` 升级。

# 2026-12-10 v0.3.1+p1
### 修改
- **全新安装补齐用户目录**：拿到存储权限后同时创建 `Abox/Fonts` 与 `Abox/Background`——以前只会在下载字体时长出 Fonts，背景目录要用户自己建。
- **App 版本对齐二进制**：App 升到 `0.3.1+p1`（versionCode 303，APK 叫 `Aboxapp-v0.3.1+p1.apk`），基线跟 abox 二进制 `v0.3.1` 一致；本版 App 随带下面 v0.3.1 的二进制改动。

# 2026-12-10 v0.3.1
### 修复
- **容器里的 locale 被客户端 LANG 盖住**：App 终端进程的 `LANG=C.UTF-8` 曾随会话请求压过容器配置，导致 `/etc/environment` 里设了 `zh_CN.UTF-8` 也不生效。现在优先级是：身份/终端底线 < 客户端语言兜底 < `/etc/environment` < 登录 profile/rc < `--env` 显式值，容器自己的配置优先。
### 修改
- **新建/编辑容器显示解包进度**：`abox rootfs` 按压缩包已读字节上报百分比，浮窗里是确定进度条加「已解包 xx%」；源是目录时没有总字节数，仍显示不确定进度。
- **容器启动按标准 Linux 登录链路加载环境**：容器就绪后先按登录流程抓一次环境（`/etc/environment` + 登录 shell 的 `/etc/profile`、`/etc/profile.d`、`~/.profile`，bash 另补 `~/.bashrc`），`abox exec`、`/etc/abox.init.d` 自启脚本与 arun 服务都在这份环境上运行；交互式 shell 本来就会自己读 profile/rc，保持只读一次、不重复加载。改完 profile 后需重启实例，exec/自启才会拿到新变量。

# 2026-12-10 v0.3+p3
### 修改
- **终端会话改用侧边栏**：会话按纵列排在左侧抽屉里（点一行切换、右侧 × 结束、底部「新建会话」），点标题栏会话按钮、按音量下键或从左边缘向内滑即可开关。抽屉四边都让开系统栏与摄像头挖孔，横屏时镜头不会压住第一行会话。手势导航下终端会以 IMMERSIVE_STICKY 收起导航栏（上滑可临时唤出），这样左边缘整条都能用来拉抽屉而不会被系统返回手势抢走；三键导航保持原样。
- **终端会话条的 × 与 exit 行为**：`exit` 后的死号立即从会话条消失；× 只结束活着的会话，没有别的会话时停在「已断开」，不再自动开新号；被杀掉的号在 abox 回收完之前也不会重新冒出来。

# 2026-12-10 v0.3+p2
### 修改
- 修复app已知bug

# 2026-12-10 v0.3

> **本版都是「用起来更方便」：终端字号可调到 2–40、能换自定义字体、能放图片或视频当背景；
> 容器多了「服务」和「网络」两页，启动时能声明端口；容器里的服务管家 arun 由 App 自动装好，
> 只用命令行的人也能一条命令装齐。旧版 App 与独立终端 App 已下线，磁盘模式删除，安装包小了一半。**

### 新增
- **终端字号可调到 2–40**：设置 → 终端设置 → 字号，或者在终端里双指捏合。
- **特殊按键振动有档位**：关 / 轻 / 标准 / 强，选完会当场震一下，方便比手感。
- **自定义字体**：把 ttf / otf / ttc 放进 `/storage/emulated/0/Abox/Fonts/`，到 终端设置 → 字体 里选，切回终端立刻生效。文件被删或存储权限被收回时会自动回退到默认等宽字体，选项上也会标出来。
- **下载字体**：内置 25 款精选等宽字体（含中文等宽），没下过的也能先看样张再决定。
- **终端背景**：`/storage/emulated/0/Abox/Background/` 里的图片（png / jpg）或视频（mp4 / mkv / webm / mov）都能当背景，配一条透明度滑杆，设置页里有实时预览；图片和视频一次选一种。
- **特殊按键默认表更新**：出厂是两行 14 颗，屏幕上的位置和表里一致；想要 SHIFT / INS / DEL 可以到「特殊按键」编辑页自己加。
- **帮助页改版**：先列问题，点进去看完整说明，命令可以长按复制；新增「终端背景支持什么」「如何管理容器里的程序」等条目。
- **容器新增「服务」页**：看每个服务的状态、运行时长、重启次数，直接启动 / 停止 / 重启 / 看日志；没装 arun 的容器，这里有一键「装入 arun」。
- **容器新增「网络」页**：局域网地址、容器里真正在监听哪些端口、你声明过的端口都列出来，并标清「局域网可达」还是「仅本机」。
- **`abox start -fd <端口,…>` 声明对外暴露的端口**：共享网络时容器里的服务 `bind 0.0.0.0` 就已经能被局域网直连，这个开关只负责记录与展示，不做端口映射。App 里是端口输入框加小标签，粘贴 `8080,3000` 可以一次加两个。
- **共享目录默认出现在 `/storage`**：选中目录的内容直接挂在容器 `/storage` 下，不用再敲一长串路径；两个共享抢同一个位置会自动错开并说明原因。
- **App 建/改方案可以直接选共享目录**：输入框 + 「选择」打开目录浏览器，已添加的排成小标签，点 × 删除。
- **自启更好用**：新建方案的自启命令默认已是 `arun init`；每个容器都可以带自己的启动脚本，输出与失败原因会记在实例目录里。
- **arun 随 App 自动装进容器**：新建容器就装好，所以方案里的自启留空也自带服务管理；容器卡片上有「装入 arun」，随时可以补装或重装。
- **`arun install`（只用命令行时）**：把 arun 拷进容器后跑一次，它会把程序、目录和开机自启都补齐；同版本再跑一次也没关系，会顺手修复缺失的目录。
- **arun 更完整**：服务可以指定普通账号运行；支持「按需拉起」（有人连进来才启动）；崩溃会自动按 1s→2s→5s→10s→30s 重试；日志按大小自动轮转；中英文文档随 App 装进容器（`man arun` 或 `/usr/share/doc/arun/arun.zh.txt`）。
- **窗口尺寸同步**：`abox resize -n <别名> --rows <行> --cols <列>`，以及 `abox shell/enter/exec` 的 `--rows/--cols`，让 vim 这类全屏程序按正确尺寸排版。
- **终端支持同步输出**：程序整屏刷新时不再撕裂闪动。
- **编辑方案可以改别名**：改名不会动已解包的 rootfs，也不影响正在跑的实例；名字太长或格式不对会当场拦下。
- **旧版 abox 提醒**：App 发现设备上的 abox 版本过旧会弹窗要求重装——覆盖安装 App 并不会顺带换掉设备上的 abox，旧版没有新命令。
- **存储权限**：首次打开会引导授予「所有文件访问」，只问一次；没授权时字体与背景目录会被系统读成空的，设置页会直接说明原因。

### 修复
- **终端会话条的 × 把退出过的会话又开回来**：`exit` 之后那个死号不再留在条上；× 只结束活着的会话，当前会话关掉且没有别的会话时停在「已断开」，不再自动开新号；被杀掉的号在 abox 回收完之前也不会重新冒出来。
- **改了系统语言，容器里的程序还是旧语言**：现在打开新会话会把当前语言带进容器。
- **vim / vi 画面错位**：容器里的窗口尺寸一直停在 80x24，状态行画在屏幕中间、退出后满屏残影；现在按真实尺寸排版。
- **转屏或弹键盘会向 vim 里敲进 `stty` 命令**：这条「往程序里打字」的做法已彻底删除。
- **多行粘贴在 vim 里被自动缩进串成楼梯**：粘贴改为按程序声明的方式处理换行。
- **检查更新判断错版本**：以前可能把旧版当成新版，或者明明没有 APK 也提示可更新；现在只认真正带 APK 的最新发布。
- **下载卡在一个慢镜像上、点下载又重新查一遍**：调整了镜像顺序与超时，刚查到的结果直接复用。
- **从容器卡片重启会丢掉设置**：DNS、共享目录、默认用户、shell、声明的端口都会原样带回。
- **停用的服务不能临时启动**：现在 `arun start` 可以手动跑起来，也不会悄悄把「停用」改回「启用」。
- **存过旧特殊按键表的人升级后还是旧表**：内容恰好是旧默认时会自动换成新默认，自己改过的表不受影响。
- **版本过旧弹窗点「立即重装」后不消失**：现在 APK 里带 `abox.version` 标记，重装写下去的就是内置那份；装完会重新探测、把解析路径钉回落点，安装卡片上的版本也当场刷新，不再停在旧号。
- **检查更新下载有进度条**：下载 APK 时显示百分比；下载完成后不再拉起系统安装器，而是提示用 MT 管理器打开 `Download/Abox/` 下的 APK——部分 ROM 的系统安装器会把经 root 写入的包报成「安装包损坏」。
- **`arun ls` 表格错位**：列现在按中英文实际宽度对齐，并补上了漏掉的「日志」表头。
- **帮助页第 1 条改写**：把「其它终端里为什么没有 abox 命令」写成可以照抄的三步。

### 移除
- **旧版 App（Wails 版）下线**：功能已全部搬到当前 App，从此只维护一个。
- **独立终端 App 下线**：内置终端已具备同样能力，入口是 设置 → 内置终端 → 打开终端。
- **磁盘模式（ext4）删除**：它早已没有入口，部分机型上也根本用不了，删掉后 Android 端程序从 13MB 降到 6.4MB。**升级后请对旧实例执行一次 `abox stop -n <别名>`**，之后统一用 rootfs 目录。
- **「转屏后自动 stty」开关删除**：尺寸同步已经是自动的。

### 变更
- **终端会话改用侧边栏**：会话按纵列排在左侧抽屉里（点一行切换、右侧 × 结束、底部「新建会话」），点标题栏会话按钮、按音量下键或从左边缘向内滑即可开关。抽屉四边都让开系统栏与摄像头挖孔，横屏时镜头不会压住第一行会话。手势导航下终端会以 IMMERSIVE_STICKY 收起导航栏（上滑可临时唤出），这样左边缘整条都能用来拉抽屉而不会被系统返回手势抢走；三键导航保持原样。
- **版本号分两条线**：abox 二进制为 `v0.3.1`（永远只带具体版本号）；App 为 `0.3.1+p1`（App 内部版本号 303，APK 叫 `Aboxapp-v0.3.1+p1.apk`）。`+pN` 只在「只改 App、不动二进制」时才 +1，检查 abox 版本时忽略它，App 自更新比较时才认它。
- **`-s` 的默认落点**：内部存储里的子目录不带容器路径时挂到 `/storage`，其余路径保持原样；`/sdcard` 统一成 `/storage/emulated/0`。
- **容器卡片精简**：端口与自启不再重复显示，分别到「网络」页与「服务」页看。
- **arun 的常驻命令改名**：`arun supervise` 改为 `arun init`；装过旧版的容器用卡片上的「装入 arun」升级一次即可，它不会碰你自己改过的自启脚本。
- **新建/编辑方案的浮窗更干净**：去掉字段下的说明文字，规则统一在帮助页；端口框只在填错时才提示。
- **「检查更新」搬到关于页**：就在版本号下面，看完版本顺手就能查。

## [0.2.2] - 2026-12-08

> **本版概要：终端会话管理与特殊按键自定义；`abox start -u` 指定实例的默认用户。**
> 三条版本线继续同号：abox 本体 `v0.2.2`、Abox App 随本体版本号出包、Abox-Terminal `0.2.2`
> （`versionCode` 202，大于 0.2.1 的 201）。
> 本版没有破坏性变更：不带 `-u` 仍是 root，`-s`/`--net`/`--dns` 与 0.2.1 的写法完全一致。
> 伴侣应用的变更见 [Abox-app-android/README.md](Abox-app-android/README.md) 的「更新记录」。

### 新增

- **`abox sessions -n <别名> [-j] [--kill <会话号>] [--force]`**：列出实例里活着的 shell 会话
  （会话号、pid、终端/管道、客户端数、缓冲、命令），并按会话号结束它们；`-j` 给 App 和脚本当接口。
  老写法 `abox -n <别名> sessions` 等价。此前 holder 里已经有 `opKill`，但没有任何命令能打进去，
  想收掉一个卡住的会话只能 `abox stop` 把整个实例带走。
- **两端终端顶部新增会话条**（Abox App 内置终端与 Abox-Terminal 同步），一行可横滑：
  `[实例名 ▾] [0 ×] [1 ×] … [＋]`。点会话号＝切过去——只换本地这条管道，容器里的会话继续跑；
  点号上的 ×＝**直接结束**那个会话（不弹窗，× 本身就是意图）；点实例名＝在**运行中的实例**之间切换，
  已停止的不列（连不上占位置没用）；「＋」开下一个空闲号；当前会话高亮。
  杀掉眼前这台会自动落到还活着的会话上，一个不剩就开新号，不停在已消失的号上。
  每个实例记住上次用的会话号：从实例列表点进终端回到那一台，桌面快捷方式与 `abox://` 深链仍按给定的号进。
- **终端底部那排特殊按键可以自定义了**：终端设置里新增「特殊按键」编辑页（主 App 与 Abox-Terminal
  各一份实现），可添加、删除、上下移，每 7 颗自动换一行，顺序就是屏上的顺序；每颗键＝标签 + 发送内容
  +（可选）长按内容，改一次落盘一次，切回终端立即生效（终端页在 `onResume` 重跑按键行，两边只共用
  SharedPreferences、没有回调通道）。发送内容三种形态：`@ctrl`/`@alt`/`@shift` 是粘键开关，
  `@esc`/`@up`/`@ins`… 走终端自己的功能键派发，其余按文本处理、转义写 `\e` `\n` `\r` `\t` `\\` 与
  `\NNN` 八进制（`\003` 就是 Ctrl-C）。**方向键请用 `@up` 而不是写死 `\e[A`**：终端在 cursor-app 模式
  （vim、less）里要的是 `\eOA`，写死转义在那类程序里是坏的——这条写在编辑弹窗的说明里。
  表存坏了或偏好里没有这一项（老版本升上来）一律回落出厂 14 颗，不会把按键行清空；
  「—」长按发「|」这个老行为变成「长按内容」字段，没丢。
- **特殊按键编辑页加了「键盘映射」帮助页**（两端 toolbar 右上角的问号）：标准 108 键在 Linux 终端里
  到底发什么的对照表——粘键 `@ctrl/@alt/@shift`、14 个有 @ 名的键、Ctrl+A…Ctrl+Z 的八进制、
  Ctrl + 符号与其他控制字符（`Ctrl-[` 就是 ESC）、Alt 组合、F1–F12、编辑区、方向键的两种模式、
  小键盘 NumLock 两侧、哪些键根本不进容器、以及转义写法本身。
  表放在两端共用的 `Keymap` 里：转义序列不是文案，不该各翻一遍，两端只翻标题与注释。
  方向键那节写清为什么别写死 `\e[A`：普通模式发 `\e[*`，cursor-app 模式（vim、less）发 `\eO*`。
- **`abox start -u <用户>`：实例的默认用户**。`enter` / `shell` / `exec` 起来的会话都以这个账号运行：
  `setgroups → setgid → setuid` 在 chroot 之后、exec 之前完成（顺序反了就没权限改组了），
  `HOME` / `USER` / `LOGNAME` 按容器里的 `/etc/passwd` 给，附加组从 `/etc/group` 补。
  查的是 **容器** 的 passwd——静态二进制用不了容器的 NSS，所以自己解析那两个文件，数字 uid 也认。
  容器里没这个人就在启动前直接拒绝并写清原因（`容器里没有用户 "x"`），不会留下登记，
  也不会等会话报一句「执行 /bin/sh 失败」才发现。留空或不写就是 root（现有行为不变）。
  `abox status` 多一行「用户」；App 侧新建/编辑方案都有「用户」输入框（占位 root（默认）），
  只有改过才在方案卡片上显示这一行。

### 变更

- **设置页的说明文字全部删掉**（终端设置与主程序设置，两端两份）：主题、字号字体、光标样式、
  回滚上限那几条「什么时候生效」的段落，以及开关下面的副标题，全清了——页面只剩标题、
  候选项和当前值。主程序设置页同时把开关行统一成「标题靠左、开关靠右」（原来开关在文字左边，
  和终端设置页反着）；「测试 su」只剩一个按钮就不再包一层 Row；更新卡片在没点过「检查更新」之前
  不再放一段占位说明。字段标签里的括号说明也收成纯字段名——「abox 路径（留空 = 自动探测）」「su 路径
  （留空 = 自动探测 su、/system/bin/su、/data/adb/ap/bin/su 等）」「ABOX_HOME（状态目录，留空用默认）」
  「默认 DNS（可选）」，「留空自动探测」只留在输入框的占位符里。随之失效的字符串与样式一并删掉
  （`SettingSub`、`SettingRowText`、`SettingTitleV`、Compose 侧的 `Hint`，以及 `settings_use_su_sub`、
  `settings_default_net_sub`、`terminal_entry_section_desc`、`update_check_exception`、
  `settings_default_dns_help`），不留没人引用的定义。
- **新建/编辑按键的弹窗里不再有描述**：三种写法的说明表、字段下面的提示文字全删了，只剩三个输入框
  和一行校验错误——写法参考挪到 toolbar 的帮助页（四十多行映射表塞对话框里既滚不动也读不完）。
  校验报错的措辞跟着改成指向帮助页；随之失效的字符串与样式（`key_help_*`、`key_label_hint`、
  `key_long_payload_hint`、`special_keys_help_*`、`KeyFieldNote`、`KeyHelp*`）一并删掉。
- **终端设置页重排成「标题 + 当前值」行**：主题、字体、光标样式、响铃四组原来是胶囊 chips，
  字体五个换四排、每组行数还不一样，整页节奏乱。现在每行都是「标题靠左、当前值靠右」，点开是单选弹窗
  （点外面不关，选中即落盘并关闭）；开关行统一成标题左、开关右，与主程序设置页同款；
  字号与回滚上限保持「标题 + 值 + 滑杆」。形状对齐独立终端 App 的 `pickTheme/pickFont/pickCursor/pickBell`，
  两端从此是同一个交互。代价是改选项多一次点击，换来的是每行形状一致、页面矮了一截。
- **「特殊按键」入口做成看得懂能点的行**：以前是一行标题加一行灰字，看着像说明文字；
  现在状态短值进胶囊气泡（默认（14 颗）/ 已自定义（N 颗）），动作交给右侧「编辑」按钮，整行照旧可点。

### 修复

- **结束会话的 SIGTERM 根本叫不动 shell**：交互式 shell 按惯例忽略 SIGTERM（防误杀），
  实测手工 `kill -TERM` 也一样，会话原样留在列表里。现在按「把那台终端关掉」的语义走：
  先 SIGHUP，1.5 秒内没走再 SIGKILL，`--force` 直接跳到 SIGKILL；
  客户端在连接里发的 kill 请求也从 SIGTERM 改成 SIGHUP。
- **会话的子进程逃过结束**：开了作业控制的 shell 会把前台命令放进**另一个进程组**，
  `kill(-pid)` 只打到 shell 自己，`sleep`、`top` 变成孤儿继续跑。现在按 session id 扫 `/proc`
  把整棵会话树一起收（`__entry` 里 `setsid` 过，会话进程就是组长），扫不到才退回按进程组打。
- **`abox sessions` 会报已经死掉的会话**：holder 只在 attach 前巡检死会话，列表读到的还是没更新的表，
  界面就留着一个再也接不回去的号。现在 `opList` 先巡检再列。

---

## [0.2.1] - 2026-12-08

> **本版概要：新增 Android APP 使用 Abox；删除 img 与 umount 模块。**
> 本版是一次**破坏性变更**：不再发布 Magisk / APatch / KernelSU 模块，二进制落点从
> 模块目录换到 `/data/local/abox/bin/abox`。装过旧模块的设备由 App 或 `make push` 自动迁移。
> 三条版本线并到一个号：abox 本体 `v0.2.1`、Abox App 随本体版本号出包、Abox-Terminal 从自走的
> `0.1.x` 对齐到 `0.2.1`（`versionCode` 201，大于 `v0.2-beta` 的 200）。
> 伴侣应用的变更见 [Abox-app-android/README.md](Abox-app-android/README.md) 的「更新记录」。

## [0.1.0] - 2026-12-05

首个版本：按 `prd.md` 实现磁盘管理、发行版制作、三种网络模式的类 chroot 启动，
以及启动后的外部调用与 Shell 会话。PC 与一加 9 Pro（Android，root）均已完成端到端验证。

### 新增

- **Cobra 命令行**：命令按「磁盘与 rootfs / 实例生命周期 / 进入已启动的实例 / 其它」分组，
  每个命令带 `Examples:`，`abox completion bash|zsh` 直接生成补全脚本，`--name` 会补全已有别名，
  拼错命令时给出相近建议。PRD 的老写法（`abox -n 别名 exec=命令`、`-net mode=nwic`、单横线长开关）
  由兼容层翻译成规范形式，两种写法等价；`abox exec -n 别名 -- ls -la` 这类带开关的命令不再被误吞。
- **`abox doctor` 环境自检**：逐项检查 root 与 SELinux 上下文、内核 ext4/loop、空闲 loop 设备数与
  节点位置（`/dev/block/loopN` 还是 `/dev/loopN`）、磁盘与状态目录所在文件系统（tmpfs/fuse 直接判不通过）、
  `ABOX_HOME` 可写性与 unix socket 路径长度、iptables/nft、`ip_forward`、DNS 上游、已登记实例与残留挂载；
  `-j` 输出 JSON 给外部程序。换一台设备不确定能不能用时先跑它。
- **loop 分配失败会说明原因**：区分「这块镜像已经挂在某设备上」「没有空闲 loop 设备（原厂系统常见，
  APEX 占满）」「权限/SELinux」三种情况，并各自给出下一步。
- **全局开关**：`--home <目录>` 覆盖 `ABOX_HOME`，`-q/--quiet` 只要结果；提示行只在交互式终端输出，
  脚本与 `-j` 的 JSON 不再被干扰。
- **Ext4 磁盘管理**：`abox img create <名称> <大小> [-o 路径] [--mkfs] [--force]`、
  `abox img mkfs`、`abox img resize`、`abox img info`。磁盘是稀疏文件，最小 50MB，
  大小支持 `50M` / `2G` / `1.5G` / 裸数字（按 MB）；名称不带后缀自动补 `.ext4`；
  扩容走 `e2fsck -fy` + `resize2fs`，只增不减。
- **发行版磁盘制作**：`abox img rootfs <目录或压缩包> <磁盘> [-o 输出路径] [--reformat]`。
  `-o` 指向别处会先做一次稀疏复制，写 `.` 或省略表示原地制作。走 `mke2fs -d` 灌盘，
  不需要 loop 也不需要 root，因此可以在 PC 上做好再 push 到设备；支持
  `.tar/.tar.gz/.tgz/.tar.xz/.tar.zst` 与裸目录，保留权限与符号链接，跳过设备节点
  （容器 `/dev` 由启动时 bind 宿主提供）；归档里的越界路径直接拒绝。
- **实例启动**：`abox start <rootfs.ext4> -n <别名> [-net [mode=nwic]] [-s <目录>] [shell]`。
  挂载 ext4 → 在 `unshare` 出的 mount/net/ipc/uts 命名空间里准备
  `/dev`(bind 宿主) + `devpts` + `proc` + `sysfs` + `tmpfs(/tmp,/run,/dev/shm)` →
  按容器内 PATH 起 shell。`-s` 可重复，支持 `宿主路径:容器路径`。
- **三种网络模式**：省略 `-net` 为独立 netns 且只有 `lo`；`-net` 直接共享 Android 网络栈；
  `-net mode=nwic` 建独立网络空间——veth 双端 + `10.99.<i>.0/24` +
  `iptables`/`nft` 的 MASQUERADE（走默认路由出口），停止时整链删除规则与 veth，
  不污染宿主既有规则。
- **启动后的外部调用**：`abox -n <别名> exec=<命令> [-j]`，另支持 `exec <命令> [<参数>...]`
  的空格写法；后续 token 并入命令，整体被引号包成一段或含管道/重定向时交给容器
  `/bin/sh -c`；退出码原样透传。`-j` 输出单行 JSON
  （`ok/code/stdout/stderr/duration_ms/session/message`），给网站和 App 做适配接口。
- **Shell 会话**：`abox -n <别名> enter`（会话 0）与 `abox -n <别名> shell [会话号]`（默认 1）。
  客户端断开后会话继续存活，重连同一会话号会接回去并回放最近 256KB 输出；
  伪终端设置了控制终端，shell 的作业控制可用，窗口尺寸变化实时同步进容器。
- **实例管理与状态**：`abox ps` / `abox status -n <别名>` / `abox stop -n <别名>`。
  状态落在 `$ABOX_HOME`（Android 默认 `/data/local/tmp/abox`，PC 默认 `~/.abox`），
  每实例一个目录，含 `meta.json`、两个 socket、`daemon.log` 与 `holder.log`。
- **异常恢复**：实例目录里的 `lock` 做排他锁，即使 `meta.json` 被删掉也不会让两个守护进程
  抢同一个别名；守护进程被 `kill -9` 后 `abox stop` 会手工回收挂载、loop 设备与 NAT 规则；
  挂载前会回收仍绑定在该镜像上的残留 loop 设备。
- **单镜像互斥**：同一个 ext4 只能被一个实例读写挂载，第二个别名会直接得到
  「镜像已被实例 X 使用」，而不是含糊的 loop `EBUSY`。
- **DNS 上游可指定与自动发现（默认 114.114.114.114）**：`abox start ... --dns 114.114.114.114,223.5.5.5`
  （存进 `meta.json`）> `ABOX_DNS` > 默认路由网关 > 公共 DNS > 宿主 `/etc/resolv.conf` >
  Android `net.dns1/2`。**公共兜底默认顺序改为 `114.114.114.114`、`223.5.5.5`、`8.8.8.8`、
  `1.1.1.1`**：国内网络里直连 8.8.8.8/1.1.1.1 的 UDP/53 经常被掐，排前面等于每次解析先撞几秒。
  非法值（域名、错 IP）直接拒绝而不是静默忽略。容器 `resolv.conf` 写「2 条可达上游 + 1 条网关中继」
  （glibc 只认前 3 条 `nameserver`），并带 `options timeout:2 attempts:1 rotate`；
  回环与链路本地地址不写进容器；中继在全部上游都不通时回 `RCODE=2` 而不是让容器干等；
  `daemon.log` 会记录实际使用的上游列表。
- **构建默认产出 Android 可执行文件**：`make` → `dist/abox-android-arm64`，
  `make android-arm32` 覆盖 32 位老设备，`make push` 直接 adb 推送并打印设备上的 version；
  PC 本机二进制改成显式的 `make host`，只给 `make test` / `make e2e` 用。
  每个 Android 目标构建后校验 ELF 架构，漏写 `GOOS/GOARCH` 时立刻报错。
- **验证脚本**：`scripts/e2e.sh`（PC，66 项）与 `scripts/device-check.sh`
  （设备端，50 项，POSIX sh，输出同时落 `$ABOX_HOME/check-<时间>.log`）、
  `scripts/device-reset.sh`（崩溃后兜底清理）。设备脚本会把 ROM 防火墙造成的出网失败
  单独归为 SKIP 并写清原因，不会算成 abox 失败。

### 变更

- 单二进制承担 CLI、守护进程 `__daemon`、容器会话进程 `__holder`、命名空间入口 `__entry`
  四种角色，push 一个文件到设备即可用；必须 `CGO_ENABLED=0` 构建。
- 容器会话客户端直连 `__holder`，字节不经过守护进程中转；生命周期请求才走 `__daemon`。


- **mknod 用了错误的次设备号，在 /dev 里留下打不开的垃圾节点**：内核给 loop 分配的设备号
  不是 `(7, 序号)`，而是按 `index*8` 之类递增（实测 loop116 是 `7:928`）。之前 `ensureNode`
  直接 `mknod(7, 序号)`，节点能建出来但打开必然 `ENXIO`，而且永久留在 `/dev/block/` 里；
  之后每次分配都会优先撞上这些假设备，表现为
  `分配 loop 设备失败: open /dev/block/loop131: no such device or address`。
  现在设备号一律从 `/sys/class/block/loopN/dev` 读，节点设备号不符时删掉重建，
  内核里不存在的序号绝不再建节点。
- **loop 设备存在性与空闲判断改以内核为准**：`/sys/class/block/loopN` 目录才是设备是否存在的事实来源，
  设备节点可能是残留；占用判断用 `LOOP_GET_STATUS64`（`losetup -a` 同源），
  不再被 sysfs 滞后的 `size=0` / 读不到的 `backing_file` 骗成"空闲"。
- **loop 设备"僵尸空闲"导致 `分配 loop 设备失败: device or resource busy`**：
  一加 NE2210（Android 12，5.10.236-android12）上 49 个 loop 设备里 48 个被 APEX 占着，
  最后一个 `loop48` 的 sysfs `size` 是 0、`backing_file` 读不到（SELinux 拒绝），
  但内核里它还绑着一个已消失的 /data inode —— `losetup -f` 也把它报成空闲。
  只信 sysfs 的判据会选中这个假空闲设备，`LOOP_CONFIGURE` 直接 EBUSY。
  现在占用判定改问 `LOOP_GET_STATUS64`（和 `losetup -a` 同源），假空闲不再被选中。
- **loop 池被系统占满时自己扩容**：候选设备全部失败后，用 `LOOP_CTL_ADD` 请求内核新建
  `loopN`（`max_loop=0` 的动态分配内核都支持），节点缺失时补 mknod，成功时打印新分配的设备名。
  仍然失败才报「没有空闲 loop 设备」，并列出当前占用者举例。
- **别名被残留状态锁死（断电/重启/pid 复用后必现）**：`meta.json` 里留下的 `daemon_pid` 可能已经被
  完全无关的进程复用，此时 `start` 误判「已在运行」而 `stop` 按状态字段说「已停止」，两边口径不一致
  导致别名再也动不了（在一加 NE2210 上实测复现）。判活改为读 `/proc/<pid>/cmdline` 确认
  确实是本别名的 `__daemon`/`__holder`，不再依赖裸 pid；`Cleanup` 也只杀确认归属的进程。
- **别名被残留状态锁死（断电/重启后必现）**：`meta.json` 里的 `state` 停在 `running` 而进程早已不在时，
  `abox start` 说「已在运行」、`abox stop` 说「已处于停止状态」，用户没有任何出路。
  现在两处都改成按进程真实存活情况判断：`abox ps` 会显示 `stale`，`start` 自动回收残留资源后继续启动，
  `stop` 会把状态纠正回来；e2e 加了篡改 meta.json 模拟断电的回归用例。
- **holder 被强杀后残留的会话进程让下一次 `start` 报 `EBUSY`**：延迟卸载（`MNT_DETACH`）下，
  还活着且 root 指向挂载点的进程会让超级块一直不释放。现在守护进程除了按 mount namespace 清场外，
  还会按 `/proc/<pid>/root|cwd|exe` 找出这些进程回收，并在仍失败时打印占用者 pid。
- **`abox doctor` 输出混入 NUL**：`/proc/self/attr/current` 结尾带 `\0`，管道下游会当成二进制文件。
- **loop 设备的 ioctl 编号写错**：`0x4c81` 是 `LOOP_CTL_REMOVE`，`LOOP_CTL_GET_FREE` 是
  `0x4c82`；此前 GET_FREE 实际在删设备，Android 上表现为「没有可用的 /dev/loopN」。
- **Android 上的设备节点路径**：`/dev/loopN` 不存在且手建的节点打开会 `ENXIO`，
  改用 devtmpfs 建的 `/dev/block/loopN`；`CONFIG_BLK_DEV_LOOP_MIN_COUNT=0` 的内核
  拿不到空闲号时自己 `LOOP_CTL_ADD`。
- **loop 不使用 `LO_FLAGS_AUTOCLEAR`**：自动清理在内核真正放开之前仍会被 `GET_FREE`
  发回来，下一次挂载随即 `EBUSY`；改为守护进程显式 `LOOP_CLR_FD` 并重试。
- **exec 输出被截断**：子进程退出事件可能先于管道里剩余数据到达客户端，现在等输出泵
  收尾（上限 400ms）再发 exit 事件，并补了 3000 行 stdout/stderr 的回归检查。
- **`mke2fs -d` 护栏误判**：`debugfs` 即使「File not found」也返回 0，导致刚 mkfs 的
  空盘被当成已装过发行版而要求 `--reformat`；改为看输出内容，并只按 `/bin/sh`、
  `/etc/os-release`、`/usr/bin` 这些真实标志判断。
- **`img resize` 的单位**：`resize2fs` 的裸数字是文件系统块数，补上 `K` 之后扩容才会
  落在期望大小上。
- **tmpfs/sysfs 挂载参数**：`nosuid/nodev/noexec` 属于 VFS flag，写进 data 字符串会 `EINVAL`。
- **容器 mount namespace 里的残留进程**：holder 退出后仍存活的会话进程会把 ext4 挂载占住，
  现在守护进程按 mount namespace id 清场后再卸载。
- **`netlink.Veth.PeerNamespace` 传错类型**：只接受 `NsFd`/`NsPid`，传 `netns.NsHandle`
  会被静默忽略，veth 对端留在宿主 netns，容器里找不到网卡。
- **停止实例留下系统级改动**：`ip_forward` 记住原值，并在最后一个隔离实例停止时恢复。
- **`unshare(CLONE_NEWPID)` 导致 Go 进程崩溃**：`runtime: failed to create new OS thread
  (errno=22)`；容器改为共享内核 PID 视图（见已知限制）。

### 已知限制

- **部分 ROM 会拦掉容器转发的 TCP/UDP**（实测：一加 9 Pro，ColorOS，`5.4.254-qgki`）：
  `-net mode=nwic` 下容器能 ping 通网关与局域网网关，但 TCP/UDP（包括 53 端口，
  无论走 NAT 还是打到宿主侧中继）被 `oplus-netd` 的 eBPF 丢弃，导致隔离模式无法解析域名
  与上网。需要联网请用 `-net` 共享模式（实测可用），或在 root 管理器里放行 root 的网络。
- **不做 PID namespace 隔离**：`unshare(CLONE_NEWPID)` 之后进程处于待激活的 PID 命名空间，
  Go 运行时创建线程会 `EINVAL`。因此容器内 `ps` 能看到宿主进程、`/proc/1` 是 Android init。
- **容器内即 root**：没有做 uid 映射（`CLONE_NEWUSER` 在这类内核上通常被禁），
  别把不受信任的东西跑在里面。
- 隔离网络需要 `iptables` 或 `nft` 之一；两个都没有时明确报错并建议改用 `-net` 共享模式。
- 状态目录必须落在真实存储上：放在 `tmpfs`（某些机型的 `/tmp`）时 loop 挂载会 `ENOTBLK`。
- 升级 `abox` 二进制后要重启实例：常驻的 `__daemon` / `__holder` 仍是旧进程。
- 缩容不在范围内：`resize2fs` 缩 ext4 需要 loop 挂载 + `e2fsck -f`，请手动执行。
