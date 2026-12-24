# 更新日志

本文件记录 abox 每个版本的变化。只列用户可感知的变化与影响使用/构建的决策，
实现细节请看代码与提交历史。abox 二进制的版本唯一来源是 `cmd/abox/main.go` 的 `const VERSION`；
App 的 `+pN`（如 `0.3+p1`）只是 App 自己的修订号，不参与 abox 版本判断。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。
---
# 2026-12-24（App 0.3.4+p12：宽屏导航栏移到右侧）

### 调整
- `AboxApp.kt`：宽屏（平板/横屏）下的 `NavigationRail` 从内容左侧移到右侧；窄屏仍为底部 `NavigationBar`。

---
# 2026-12-24（Abox v0.3.8.4 / App 0.3.4+p11：交互 shell 自动加载登录环境与 dotfiles）

### 修复
- **交互 shell 自动加载 profile / .bashrc / .zshrc**：
  - 选择交互 shell 时新增「容器账号 `/etc/passwd` 里的登录 shell」这一级（`--shell` > 实例元数据 >
    `/etc/passwd` > 探测 bash/zsh/sh），`chsh` 改成 zsh 的账号不再被强行拉回 bash；
    `/sbin/nologin`、`/bin/false` 这类不可登录 shell 会被跳过。
  - **bash 的 `~/.bashrc` 以前不会被读**：旧实现以 `bash -l` 启动（登录 bash 只读
    `~/.bash_profile`/`~/.bash_login`/`~/.profile`，Alpine、极简 rootfs 等不在 profile 里
    source `~/.bashrc`，别名、PATH、提示符就全不生效）。现在由 abox 在容器 `/run/abox-bashrc`
    生成只读启动脚本，改用 `bash --rcfile /run/abox-bashrc -i` 启动：按登录顺序读
    `/etc/profile`、`/etc/bash.bashrc`、`~/.bash_profile`/`~/.bash_login`/`~/.profile`，
    最后补 `~/.bashrc`；profile 已经 source 过就不重复读，每个文件只读一次。
  - zsh 登录交互依次读 `.zshenv`/`.zprofile`/`.zshrc`/`.zlogin`；POSIX sh/dash/ash 登录读
    `/etc/profile` 与 `~/.profile`；fish 读自己的配置。会话的 `SHELL` 与 `HOME` 均按容器账号的
    `/etc/passwd` 给，vim 据此加载 `~/.vimrc`。
  - 登录环境抓取（供 `exec`/自启/arun 使用）同样优先使用账号的登录 shell（仅限可兼容抓取的
    POSIX 类 shell）。
  - 新增 `internal/daemon/shellinit_test.go`：覆盖 passwd 登录 shell 选择、`--shell` 覆盖、
    nologin 跳过、bash 启动脚本单次加载。
- **版本号**：abox 二进制 `v0.3.8.4`，App `0.3.4+p11`（versionCode 323），`MIN_ABOX_VERSION` 同步到 `v0.3.8.4`。

---
# 2026-12-24（Abox v0.3.8.3 / App 0.3.4+p10：终端软件源边栏、容器备份与导入）

### 新增
- **终端右侧边栏：检测发行版并切换软件源**：终端顶栏新增地球图标按钮，从右侧滑出面板；
  自动读取容器 `/etc/os-release` 并按可用命令识别包管理器（apt / apk / pacman / dnf / xbps），
  列出 TUNA、USTC、阿里云、腾讯云、华为云等镜像源，点击即可改写对应配置（apt 支持
  `*.list` 与 deb822 `*.sources`，apk 改 `/etc/apk/repositories`，pacman 重写 mirrorlist，
  dnf 注释 mirrorlist/metalink 改 baseurl，xbps 改 voidlinux 源）。首次切换前把原始配置备份到
  容器内 `/etc/abox/mirror-backup/`，面板底部「恢复默认软件源」可一键拷回并清理备份目录；
  检测与替换均忽略注释行，避免把被注释的地址误判成当前源。返回手势优先关闭右侧边栏。
- **容器备份（`abox backup`）**：停止状态的容器卡片新增「备份」按钮，可选 `tar.xz` 或 `tar.gz`
  格式，默认输出到手机存储 `Abox/Backups/<别名>.tar.xz`。CLI 子命令为
  `abox backup -n <别名> [-r <rootfs>] [-o <输出>] [--gz]`，打包时在压缩包内第一个条目写入
  `backup.txt`，记录格式版本、别名、来源路径、创建时间、`fingerprint`
  （sha256(格式+版本+别名+来源+创建时间)）、目录树内容 `sha256`、条目数与总字节数；
  归档先写临时文件再原子改名，打包过程中内容变化会直接报错。
- **容器导入（`abox import`）**：容器页顶部新增「导入」，选择压缩包并输入目标别名；导入前先只读
  扫描 `backup.txt` 校验格式与指纹，缺少该文件或指纹不匹配（普通 rootfs 压缩包、被篡改的备份）
  直接拒绝；解包到 `<目标>.importing` 临时目录并重算目录树哈希与 `backup.txt` 比对（常量时间），
  校验通过才原子改名为正式 rootfs，失败清理临时目录不留下半成品。成功后自动保存为同名方案。
- **备份/导入进度与后台运行**：两个操作都在 dataSync 前台服务中执行，弹出不可点击空白关闭的
  进度对话框；按返回手势不取消任务，而是转入通知栏继续显示实时进度，完成后弹出结果通知
  （成功/失败），通知栏点击可回到 App。任务期间容器列表会自动刷新，导入完成的方案会立即出现。
- **备份/导入对话框精简与导入目录修复**：去掉两个确认框里的说明段落；目录选择器打开时若起始目录
  还不存在（如尚未备份过，`Abox/Backups` 未创建），自动回退到最近一个存在的上级目录，不再直接
  显示 `ls: ... No such file or directory`。
- **修复设备上旧二进制导致备份报 `unknown shorthand flag: 'r' in -r`**：App 不会随覆盖安装自动替换
  已装的 `abox` 二进制，旧版没有 `backup`/`import` 子命令时 cobra 会把参数当根命令选项解析，报出
  难以理解的一句 flag 错误。现在把 abox 二进制版本升到 `v0.3.8.2`，并把 App 要求的
  `MIN_ABOX_VERSION` 抬到 `v0.3.8.2`，启动时会明确提示升级内置二进制；备份/导入执行前也会先探测
  `backup -r` 能力，缺命令时直接提示到「设置 → 安装」升级，不再暴露原始 flag 报错。
- **终端音量键可配置**：终端设置新增「音量键」分组，可选「功能键」（上音量键开关左侧会话边栏，
  下音量键开关右侧工具边栏，不再调系统音量，沿用旧默认行为）或「还原音量调节」（按键交还系统音量）；
  切回终端即生效，无需重连。
- **右侧边栏改为折叠分组**：软件源面板改成可折叠的「组头 + 组体」结构（点标题行收起/展开，箭头
  旋转提示状态），面板标题改为「工具」，后续新功能按同一结构往下追加；本地 shell / 虚拟机控制台
  下打开右侧栏会直接显示不可用提示。
- **导入失败提示不再暴露校验细节**：错误信息去掉校验文件名及字段、指纹、SHA-256 等细节，缺失时统一提示
  「没有校验文件，无法导入」，其余失败统一提示「备份校验失败…无法导入」，CLI 帮助文案同步隐去校验格式。
- **备份/导入前自动升级旧二进制**：覆盖安装 App 不会替换设备上已装的 abox，用户点了「暂不升级」后旧版仍会
  给出旧提示。现在执行备份/导入前先探测设备二进制版本，低于要求时自动用 APK 内置版本重装一次再继续。
- **首页、容器、虚拟机支持下拉刷新**：三个页面接入 Material 3 PullToRefreshBox，下拉即可重新探测环境/实例/虚拟机状态并显示刷新指示。
- **容器详情页样式优化**：头部改为带主色渐变的突出主卡（大徽标 + 别名 + 登录身份 + 发行版），CPU/运行时间/软件包数/占用改为大号指标块，内存增加使用率进度条，系统信息改为标签在上、值在下的分组卡片，路径单独以等宽卡片展示。
- **容器详情页实时刷新**：打开详情页后每 2 秒自动轮询容器内指标（CPU、内存、运行时间、软件包数等），无需手动点刷新；目录占用等慢数据只在进入/手动刷新时重算。
- **容器详情页去掉运行时间**：该值取自 Android 系统，并非容器自身运行时间，避免误导；CPU 与软件包数量并排，占用改为独立信息行。
- **软件源切换覆盖云仓库全部发行版与五家内置镜像**：内置清华 TUNA、中科大 USTC、上海交大 SJTUG、
  阿里云、腾讯云五家镜像，按每个发行版在各站的真实仓库路径逐个核对后配置（如各站 Rocky 目录名不同、
  SJTUG 的 Fedora 在 /fedora/linux、阿里云 Mint 在 /linuxmint-packages、openSUSE Tumbleweed 阿里云
  未同步等），只显示该发行版实际可用的镜像；新增对 openSUSE（zypper）、Gentoo（portage）、
  OpenWrt（opkg 与新版 apk）、Slackware（slackpkg）、NixOS（substituters）以及 ARM 版 Arch Linux
  （archlinuxarm）、Devuan、Linux Mint、CachyOS 等的检测与改写支持。
- **修复 Rocky Linux 等 DNF 发行版换源后 404**：Rocky 仓库的 `$contentdir` 会展开成 `pub/rocky`，各镜像站目录又不同（USTC 为 `/rocky`，阿里云/华为云为 `/rockylinux`）；现在按目标镜像站整体改写为正确前缀，并修复已被改坏的 `/rockylinux/pub/rocky` 配置；ROCKY 下隐藏没有同步的 TUNA 源。
- **界面不写功能描述**：设置项只保留名称与控件，不再附带说明/提示文案；终端设置「音量键」的映射提示已删除。
- **版本号**：abox 二进制 `v0.3.8.3`，App `0.3.4+p10`（versionCode 322）。

---
# 2026-12-24（Abox v0.3.8.1 / App 0.3.4+p1）

### 变更
- **修复设置页弹出软键盘后内容与键盘之间的大片空白**：主界面 Scaffold 已为底部导航栏预留内边距，设置页的 imePadding 又叠加了完整键盘高度，导致多出一截底栏高度的空白；在 AboxApp 内容容器上增加 consumeWindowInsets(insets)，使 imePadding 只补足差额。
- **容器详情新增软件包管理系统信息**：详情页原先把包数量与包管理器拼成一个字符串，现拆成「软件包管理器」与「软件包数量」两行；`ContainerInfo` 改为独立字段 `pkgManager` / `pkgCount`，采集脚本依次探测 dpkg / apk / pacman / rpm / xbps / opkg / eopkg 并统计已安装数量。
- **全应用适配平板 / 折叠屏 / 高 DPI 设备**：新增 `ui/Adaptive.kt`（基于 LocalConfiguration 的窗口宽度三档分级，无需新依赖），手机/平板/折叠屏按 <600 / 600-840 / >=840dp 响应；主界面宽屏改左侧 NavigationRail、窄屏保留底部 NavigationBar；容器与虚拟机列表在宽屏改自适应多列网格（270dp 最小列宽，底部留 88dp 避开 FAB）；所有页面统一限宽居中（表单 760、常规 840、列表/日志 1120dp）并按宽屏放宽页边距至 24dp；欢迎页 640dp、同意页 680dp 居中；开关选项芯片高度改为 heightIn 以适配大字体；终端特殊按键行在宽屏上限宽 560dp 居中、会话抽屉放宽至 320dp；Manifest 显式声明 resizeableActivity。
- **全应用选项控件升级为 Android 17（Material 3 Expressive）样式**：开关改为 52×32 胶囊轨道 + 弹性形变滑块（16/24/28dp，开/关显示 ✓/✕）；复选框/单选框改为 20dp 主色填充 + ✓；滑块改为 16dp 粗轨道 + 44×4dp 竖向胶囊把手；语言/主题/配色/虚拟机参数等互斥选项统一为带 ✓ 的选项芯片；所有开关统一「名称在左、开关在右」；全局形状层级调整为更圆润的 16/20/28dp，按压反馈改用 M3 弹性弹簧。
- **默认不再把 Android 的 `/dev` 绑定进容器**：此前容器启动时总是把宿主 `/dev` 整棵 bind
  进容器，容器里的 root 能看到块设备、loop/dm、`/dev/bus/usb`、蓝牙与无线网卡等全部 Android
  设备节点。现在默认改为在容器 `/dev` 挂一份独立 tmpfs，只创建最小标准字符设备集
  （null/zero/full/random/urandom/tty/console/ptmx 及 stdin/stdout/stderr/fd 链接，
  devpts 与 tmpfs /dev/shm 照旧独立挂载）；mknod 被 ROM 的 SELinux 拦住时自动退回绑定同名单个
  宿主设备节点。容器看不到 Android 的块设备与硬件节点，降低误刷分区/接管硬件的风险。
- **`abox start --open-dev` 显式打开硬件连接**：只有传了这个参数，才恢复旧行为——把 Android
  系统的 `/dev` 绑定到容器 `/dev`。开关状态写进实例 `meta.json` 的 `open_dev`，`ps -j`/`status`
  可直接读到，重启实例时按记录保留。
- **App 同步支持硬件连接开关**：新建/编辑容器浮窗新增「硬件连接 (--open-dev)」开关，随方案
  存进 `profiles.json`，启动与重启时透传 `--open-dev`；设置页「容器」组新增「默认开启硬件连接」
  （`defaultOpenDev`），只影响新建容器的默认值。`InstanceRow` 解析 `open_dev`，重启容器保留原值。
- **App 新建/编辑容器改为独立 Activity**：原来的 `CreateProfileDialog` / `EditProfileDialog`
  两个 AlertDialog 拆成 `CreateContainerActivity` / `EditContainerActivity` 整页表单，字段可以
  正常滚动、键盘不被弹窗高度挤压；保存成功通过 Activity Result 回传消息并刷新容器页，失败在
  页内 snackbar 提示；解包/复制进行中按返回会被拦住，避免半截操作被丢掉。
- **硬件连接开关增加风险确认**：在新建/编辑页与设置页的默认值开关里，只要从关切换到开，先弹出
  确认浮窗（提示会 bind Android 的 `/dev` 到容器 `/dev`、不可信程序不要打开、有黑砖风险），
  确认后才真正打开，取消保持关闭；从开切换到关不拦。两处共用 `HardwareDevSwitch` 组件。
- **首页 QEMU 运行时卡片去掉「Android 虚拟化（pKVM + AVF）」一行**：不再在运行时卡片展示 pKVM + AVF 支持状态与详情，对应字符串一并删除。
- **首页 QEMU 运行时卡片重排**：标题右侧直接显示「已就绪 / 未安装」状态；正文改为与安装卡片一致的「标签靠左 + 胶囊靠右」逐行布局：加速方式（KVM/TCG）、宿主架构（必要时带默认兜底架构）、客户机架构、目录共享（9p）、安装目录（等宽路径单独占行）；重装/卸载仍在卡片底部，卸载确认浮窗改为返回键不误关。不再展示 `QEMU emulator version ...` 版本原文。
- **容器页卡片合并**：已保存方案与同名实例按别名合并成同一张卡片，不再分「实例列表」和「已保存方案」两个分区；启动/停止、终端、服务、网络、详情、编辑、删除方案、装入 arun 都在这一张卡片里完成。运行中展示停止/终端/服务/网络/详情，停止后展示启动/终端/编辑/删除方案/装入 arun；有方案时启动直接沿用方案里的全部设置。
- **容器卡片增加发行版 logo**：按别名与来源路径识别发行版，复用 `DistroBadge` 的 18 个发行版图标，认不出时退回品牌色缩写徽标。
- **容器卡片显示 rootfs 占用**：后台一次 `su` 批量 `du -sk` 统计各 rootfs 目录大小，卡片上显示「占用 x MiB/GiB」，未算出时先显示「占用计算中…」，失败显示「占用未知」。
- **运行中容器新增「详情」页**：整页 fastfetch 风格概览——大号发行版 logo、`user@host`、发行版、内核、架构、Shell、运行时间、CPU、内存、软件包数量、根目录占用与来源路径；数据靠一次 `abox exec` 进容器采集，仅运行中的容器显示「详情」入口，可手动重新读取。
- **版本号**：abox 二进制 `v0.3.8.1`，App `0.3.4+p1`（versionCode 313）。

---
# 2026-12-23（Abox v0.3.8\ App 0.3.2+p3）

### 变更
- **危险能力是真丢掉了，不只是从 bounding set 里摘掉**：此前 `__entry` 只做 `PR_CAPBSET_DROP`，
  但内核在 exec 时对 root 会保留原有 permitted——真机实测（OnePlus 9 Pro / ColorOS）容器进程的
  `CapBnd` 里已经没有 `CAP_SYS_BOOT`，`CapEff` 里却仍是 1，`reboot(2)` 能一路走到内核。
  现在改成三层一起丢（bounding set + `capset` 收紧 permitted/effective/inheritable），
  `CapEff`/`CapPrm`/`CapBnd` 一致地不再含 `CAP_SYS_BOOT`/`CAP_SYS_MODULE`，
  `reboot`/`kexec`/模块加载直接回 `EPERM`。`CAP_SYS_ADMIN` 与 `CAP_SYS_CHROOT` 保留（容器内 mount/chroot 要用）。
- **进程隔离的强度按启动路径分别说清，并附真机实测**：干净起点（adb / root 终端）下拦截层生效，
  容器对宿主的 `kill`/`ptrace`/`process_vm_readv`/调度类操作全部回 `EPERM`，对宿主对照进程真发 `SIGKILL`
  也被拒；App 路径（继承了 Android 应用级 seccomp 链，等价于 `su -c` 拉起）下拦截层整体退让，
  跨组 `kill`/`ptrace` 放行，对宿主对照进程发 `SIGKILL` **成功**（宿主进程变僵尸）。
  真机实验确认这条继承链关不掉（`PR_SET_SECCOMP, SECCOMP_MODE_DISABLED` 回 `EINVAL`），
  属于内核既成限制，不是实现取舍；文档与文案按这个口径写，不含糊带过。
- **CPU 限额换了一条真能生效的路**：本机（OnePlus 9 Pro / Android 12+）的 v1 `/dev/cpuctl`
  里**压根没有** `cpu.cfs_quota_us` / `cpu.cfs_period_us`——Android 12+ 把 CFS 配额这族接口删了，
  只留 `cpu.uclamp.*`。原来的代码硬写这两个文件，日志里只剩一句 permission denied，
  看不出是「这台机器没有这个接口」，限额也就一直没生效。现在改成三条互不依赖的路：
  CFS 时间配额（老内核仍能用）、**cpuset 限核集合**（v1 的 `/dev/cpuset`，写父组可用核的前 90%：
  本机 8 核 → `0-6`；这才是真正限制「容器总共能用多少 CPU」的手段）、
  **uclamp 单任务封顶**（`cpu.uclamp.max` 写 90%；v1 用百分比格式，v2 用 0-1024 的整数 921，写错格式内核直接拒）。
  真机实测：容器内 `Cpus_allowed_list: 0-6`，限额生效。
  uclamp 的语义也说清楚：它封的是任务可用的 **CPU capacity**（EAS 下的核选择与频率），
  **不是 CPU 时间配额**——同一个忙循环放进 uclamp.max=90% 的组里，3 秒照样烧掉 303 个时钟 tick（满速）。
- **实例停了以后 cgroup 组不留残留**：守护进程的兜底清理原先只扫 v2 的组与 `/dev/cpuctl`，
  漏了 `/dev/cpuset`，实例停掉后这个空组会一直留在设备上；删组时也补了重试
  （进程刚被 SIGKILL、成员列表还没清空时 rmdir 会 EBUSY）。
- **App 端能看见每个实例的隔离状态了**：`abox ps -j` 的每一行带上 `isolation`
  （实例 cgroup 落点、跨 cgroup 拦截层起没起、没起的原因、CPU 限额值），
  实例卡片上直接显示「隔离 已启用 / 未启用」与退让原因——
  「设备支持」和「这个实例拦住了」是两件事，界面必须分开写。
- **文件路径绕过面如实记录**：`/proc/<pid>/mem` 以 O_RDWR 打开并写入成功（对 uid 0 宿主进程），
  `/proc/sys/kernel/core_pattern` 与 `/proc/sysrq-trigger` 可写，`nsenter -t 1 -m` / `-n` 能进宿主的
  mount / net namespace 并经宿主 mount ns 写宿主文件系统——seccomp 拦不到这些路径。
  这些在**拦截层已生效**的干净起点下同样成立：拦的是 syscall，不是文件路径。
- **CPU 限额不再被 `cpu.cfs_period_us` 单独卡死**：SELinux 常常只放行一部分 cgroup 文件，
  写不进周期文件就整段放弃，容器于是能用满所有 CPU。现在周期写不进去也继续往下走：
  周期沿用新组继承的父组值（读得到就用，读不到按内核默认 100ms），
  quota 按那个周期折算后写入——限额本身照样生效。
  实测（OnePlus 9 Pro / ColorOS）：`/dev/cpuctl/abox-<别名>` 建组成功，但 `cpu.cfs_period_us` 与
  `cpu.cfs_quota_us` 写进去都报错——后来查明这族文件在 Android 12+ 的内核里**压根不存在**
  （v1 cpuctl 只剩 `cpu.uclamp.*`），所以这条路径一开始就走不通。
  这条改动本身（周期写不进就沿用父组、继续写 quota）保留，对仍提供 CFS 配额的老内核有效；
  真正让本机限额生效的是下面的 cpuset + uclamp。
- **实例的进程隔离状态看得见了**：holder 启动后把结果写进实例目录的 `isolation.json`——
  实例 cgroup 落在哪、跨 cgroup 的拦截层有没有装上、没装上的原因是什么。
  `abox start` 的输出与 `abox status -n <别名>` 直接给这一行（`status -j` 带 `isolation` 字段）。
  此前这些只在 `holder.log` 里：实例跑起来之后才发现「这层没起来」时，
  分不清是内核不支持、启动路径受限（继承了外来 seccomp 链）还是实例 cgroup 建不起来。
- **实例 cgroup 的建组多了一条退路**：父目录按 `/sys/fs/cgroup/apps` → `/sys/fs/cgroup` →
  **holder 自己所在的组** 的顺序试。之前只有前两档，而 cgroup 命名空间里
  `/proc/<pid>/cgroup` 显示的是相对命名空间根的路径：实例组若落在命名空间根之外，
  迁移可能被 cpuset 域或 SELinux 拒掉，跨 cgroup 的拦截就没有依据。
  落在自己所在的组下面一定建得起来、也一定迁得进去。
  守护进程在命名空间外，能算出全局路径，通过 `--cgroup-base` 传给 holder。
- **进程隔离的检测口径改了：设备能力与启动路径分开报**。此前只要当前进程继承了外来的
  seccomp 过滤器链（App 经 `su -c` 启动就是这样），检测就报「未启用：保持原有行为」，
  像是这台设备没有这个能力——其实设备做得出来，只是这条启动路径的实例装不了拦截层
  （装新过滤器会把 Android 的应用级 seccomp 链一起激活，容器里的 glibc 程序会被 SIGSYS 杀掉）。
  现在 `cgroup_isolation` 分三个字段：`ready` 是设备能力（cgroup 可写 + 内核 user_notif +
  CONTINUE 探针走通），`inherited_seccomp` 是路径限制，`continue_probe` 是探针本身的结论
  （ok / unsupported / blocked）。`check` / `doctor` 与 App 设备检测页据此分三档显示：
  「已启用」「设备支持 + 启动路径受限」「未能确认」（探针被打断，设备能力未知），
  只有设备确实没有这一层时才显示「未启用：保持原有行为」。探针在子进程里装过滤器，
  继承链被激活只影响那个短命子进程；它被 SIGSYS 杀掉时报「在这里探不出来」，
  不再报成「内核不支持 CONTINUE」。cgroup 归组、内存/CPU 限额与残留回收在所有启动路径都生效。
- **`abox check` / `abox doctor` 与 App 设备检测页直接列出 8 项 Linux 内核空间支持情况**：
  mount / net / ipc / uts / pid / user / cgroup / time 全部逐项探测并标注需求分类——
  `mount` 为「需要」（缺了无法安全运行），`net/ipc/uts/cgroup` 为「可忽略」（缺了自动退让，只少对应隔离或
  独立网络模式），`pid/user/time` 为「不需要」（abox 刻意不用）。cgroup 命名空间不再是「不用」：
  内核支持并允许时就随容器一起 unshare，给容器独立的 cgroup 命名空间视图；内核没编
  `CONFIG_CGROUP_NS`、探测失败或联合 unshare 被拒时自动退让，其余隔离与启动照常，并在
  `degraded` / `abox doctor` 里写明少了 cgroup 视图隔离。8 项全部支持标为
  「Linux 内核命名空间全部支持（最佳情况）」；部分缺失时按分类说明是否影响运行。
  `check -j` 与 `doctor -j` 新增结构化的 `namespaces` 字段；App 设备检测页新增「内核空间支持」
  卡片，每项同时展示需要/可忽略/不需要与可用/不可用。`net` 缺失不再误报成启动失败
  （共享 Android 网络照常可用）。
- **基于 cgroup 的进程隔离（cgroup 归属 + seccomp user_notif）**：实例的 holder 与会话统一归入
  `abox-<别名>` cgroup，会话入口安装只拦进程管理 syscall 的 user_notif 过滤器，由 holder 按目标
  PID 的 `/proc/<pid>/cgroup` 归属裁决——容器里仍能看见 Android 进程，但跨 cgroup 的
  `kill/tkill/tgkill/ptrace/process_vm/pidfd_open/调度/优先级/资源限制` 等会返回 EPERM；同实例进程正常
  操作。支持 aarch64/arm/x86_64/i386，并拒绝 x86_64 x32 号段；启动时用 `__guard-probe` 实测 CONTINUE
  语义，cgroup 不可写、内核不支持 user_notif/CONTINUE 或继承了外来 seccomp 过滤器链时软退让并记录
  清晰原因，不阻止实例启动、不假装生效。实例停止/清理按 cgroup 回收残留进程（v2 优先 `cgroup.kill`，
  否则冻结后 SIGKILL 再解冻）并删除空组。`check -j` / `doctor -j` 新增结构化的 `cgroup_isolation`
  字段，`check`/`doctor` 文本与 App 设备检测页新增「进程隔离」状态卡片；`check` 的 `degraded` 会说明
  未启用时的退让原因。
- **pKVM + AVF 支持探测**：`abox check` / `abox doctor` / `abox vm env` 新增 `pkvm_avf` 结构化结果，
  分别检查 bootloader 属性 `ro.boot.hypervisor.vm.supported` 与
  `ro.boot.hypervisor.protected_vm.supported`、`/dev/kvm` 是否可打开、`com.android.virt`（AVF APEX）
  是否存在；pKVM 与 AVF 均可用时 `supported=true`，否则在 `detail` 里列出缺项。该能力只描述 Android
  侧受保护虚拟机，不影响 abox 容器运行，也不会把 `check` 的结论改成不可运行。App 设备检测页新增
  `pKVM + AVF` 卡片，QEMU 运行时卡片也展示该状态。目标设备（5.4 GKI、无 `/dev/kvm` 与 hypervisor
  属性、但有 `com.android.virt` APEX）实测判定不支持并列出缺项，符合预期。

---
# 2026-12-22（Abox v0.3.8\ App 0.3.2+p3）

### 变更
- **局域网只放行 `-fd` 声明的端口**：共享网络栈（`--net`）下容器与 Android 是同一个
  network namespace，容器里 `bind 0.0.0.0` 的服务此前天然被局域网直连，`-fd` 只是声明。
  现在实例启动时按 `-fd` 下发 iptables 规则：**局域网只放行声明的端口，未声明的拒绝访问**
  （本机访问、ICMP 与已建立的连接不受影响），实例停止时规则一并回收；没有 `-fd` 时局域网
  访问全部拒绝。语义从「声明即展示」变为「声明才暴露」。规则挂在 INPUT 链的
  `abox_<别名>` 自定义链上，链名超长时截断补 hash，`abox stop` 与清理路径都会回收。
  容器内服务要对外开放，需把端口加进 `-fd`。
- **全局开放网络选项**：新增 `abox start --open-net` 与运行时命令 `abox net -n <别名>
  --open / --closed`——跳过端口拦截，局域网可访问容器里 `bind 0.0.0.0` 的全部端口
  （回到旧的「声明只是展示」行为）。只对共享网络有意义；切换写进 meta.json、立即生效、
  不用重启实例。App 的容器「网络」页新增同名开关，容器创建/编辑表单也可勾选；
  `abox ps -j / status -j` 带 `open_net` 字段。
- **帮助页新增「VNC 自己可以连接但其他设备无法连接」**：默认 VNC 只绑回环（127.0.0.1），
  局域网设备连不上；解法是 vncserver 加 `-localhost=no`，并把 VNC 端口（5900 + display 号）
  加进容器设置。中英文文案与网络页/帮助正文同步更新。
- **网络页与帮助文案同步**：`-fd` 从「只记录展示」改为「局域网放行名单」口径，
  README、CLI 帮助文本、网络页、程序管理参考页的中英文文案一并更新。

### 修复
- **容器卡片上的「网络」入口被挤出可视区域**：实例卡片操作按钮行用 `Row` 排列，
  运行中四个按钮（停止、终端、服务、网络）在窄屏互相挤压，排在最后的「网络」按钮
  被挤出屏幕，看起来像入口消失。改为 `FlowRow` 自动换行（与方案卡片同一套布局），
  网络入口恢复可见。
- **设置页的默认 DNS 输入框被键盘挡住**：设置页根布局只让出系统栏、没让出键盘
  （IME）空间，滚动区底部的 DNS 输入框弹键盘时被完全盖住。给根 Column 加
  `imePadding()`（放在 `verticalScroll` 之外——键盘弹出时整个滚动区收缩，输入框被
  推到键盘上方），其它带输入框的设置项一并受益。
- **编译修复**：网络页切换「全局开放网络」失败时的错误文案，在协程里调用
  `stringResource`（非 Composable 上下文），Kotlin 编译报错。改为在 Composable
  作用域提前取好文案再引用。

---
# 2026-12-21 v0.3.7（App 0.3.2+p2 / arun 0.3）

### 变更
- **容器启动时自动修复 rootfs 权限**：解包时 setuid/setgid/sticky 位不再被剥掉；
  启动实例时扫描并修复已知 setuid-root 二进制与敏感文件权限（shadow、sudoers）。
  若状态目录所在文件系统带 nosuid（Android /data 常见），会提示 su/sudo 无法提权。
- **`abox enter -u <用户>`**：指定用户身份进入容器会话（不传则保持 root）。
- **帮助页详情改用 Markdown 渲染**：正文里的列表、代码块、行内命令按 Markdown 排版，
  命令段可整段长按复制；新增「局域网其它设备访问不了 Nginx/Apache2」「普通用户不能
  su/sudo 提权」两条解答。
- **App 的 QEMU 运行时卡片新增卸载按钮**：运行中有 VM 时禁用，防止误删正在使用的运行时。
- **App 终端新增发行版风格主题预设**：终端设置里可选 Ubuntu / Kali / Debian 等主流发行版
  风格的完整配色（ANSI 16 色、光标色、选中高亮色），点击立即应用；另新增「黑客帝国」主题。
  预设生效时整套色板（含默认前景）由预设决定，不再被自定义前景色盖住只剩背景在变。
- **终端「默认」不再丢失自定义外观**：底色改由父容器承担，点「默认」不会再把视频壁纸与
  自定义字体一起清掉。
- **App 亮色模式新增主题色**：设置里可选墨绿 / 亮蓝 / 绯红 / 青蓝等多套主题色，自定义色板
  优先于 Android 12+ 的动态取色。
- **全局交互动画**：所有按钮、输入框与可交互 UI 元素统一补充平滑的按压/切换反馈动画。
- **QEMU 运行时卡片清理**：运行时探测失败时不再混入「重装 abox 二进制」入口，重装入口只保留在状态页安装卡片。

### 修复
- **arun 0.3**：容器运行后新安装的服务会被动态发现并拉起，监听型服务（socket 按需启动）
  一有新服务就补上监听；三种模式（systemd / openrc / runit）都生效。
- **终端光标闪烁不生效**：闪烁开关在会话建立前（emulator 还是 null）就已被套用，
  TerminalView 会直接跳过，而会话建立后的回调只重置了滚动位置——闪烁开关从此再也
  不生效。现在会话建立回调里补一次闪烁启动，开关立刻生效。
- **终端响铃不可靠**：振动档用了 API 31+ 已废弃的 `vibrate(ms)`（部分 ROM 静默）；
  声音档依赖系统默认通知铃声，没设默认铃声的 ROM 上直接没声。振动改为
  `VibrationEffect`（旧版本保留旧接口）；声音改为播放 App 内置的终端铃声
  （`res/raw/terminal_bell.wav`，880Hz 标准 BEL 音），不依赖系统铃声设置。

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
- **跳过黑名单不会放过 reboot/kexec/模块加载**：会话入口无条件丢掉 `CAP_SYS_BOOT`（`reboot`、`kexec_load`/`kexec_file_load`）与 `CAP_SYS_MODULE`（`init_module`/`finit_module`/`delete_module`）。这层不依赖 seccomp，App 启动的容器里照样生效，容器内 setuid-root 也加不回来。`CAP_SYS_ADMIN` 保留给容器内 mount，所以 `swapon`/`swapoff` 只在能装黑名单的干净起点上被拦。（注：这一版当时只丢 bounding set，后续在 2026-12-23 补上了 `capset`，见同日记录。）
- **版本号**：abox 二进制升到 `v0.3.3`（唯一来源 `cmd/abox/main.go` 的 `const VERSION`），APK 内置的那份与 `abox.version` 标记跟着一起升。

### 修复
- **特殊按键长按不能连发**：方向键、翻页、Home/End、Ins/Del/退格按住后到长按阈值开始连发（60ms 一颗）；ESC/Enter/Tab 不连发，避免误执行。
- **CTRL/SHIFT 粘键不会一次性熄灭**：带粘键按特殊按键（文本或功能键）或外接键盘按键后自动清掉修饰；文本 payload 也会套用 Shift/Ctrl/Alt（如 `a` 变 `^A`、加 ESC 前缀）。
### 修改
- **版本号**：App 升到 `0.3.1+p2`（versionCode 304，APK 叫 `Aboxapp-v0.3.1+p2.apk`）；本版只动 App/终端，基线仍是 `0.3.1`，内置二进制已随上面的 `v0.3.2` 升级。