<p align="center">
  <img src="logo.png" width="128" height="128" alt="abox 图标：盒子里的终端提示符">
</p>

# Abox

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/%E5%8D%8F%E8%AE%AE-GPL--3.0-blue" alt="开源协议 GPL-3.0"></a>
  <img src="https://img.shields.io/badge/%E7%89%88%E6%9C%AC-v0.3.11-2ea44f" alt="版本 v0.3.11">
  <a href="https://go.dev"><img src="https://img.shields.io/badge/%E8%AF%AD%E8%A8%80-Go%201.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27"></a>
  <img src="https://img.shields.io/badge/%E5%BD%A2%E6%80%81-%E5%8D%95%E4%B8%AA%E9%9D%99%E6%80%81%E4%BA%8C%E8%BF%9B%E5%88%B6%20%C2%B7%20%E6%97%A0%20cgo-6b7280" alt="单个静态二进制，CGO_ENABLED=0">
  <img src="https://img.shields.io/badge/%E8%BF%90%E8%A1%8C%E4%BA%8E-Android%20(%E5%B7%B2%20Root)%20%C2%B7%20Linux-8bc34a" alt="运行于已 Root 的 Android 与 Linux 桌面">
</p>
<p align="center">
  <a href="https://github.com/spf13/cobra"><img src="https://img.shields.io/badge/CLI-Cobra-ddeeff" alt="spf13/cobra"></a>
  <a href="https://pkg.go.dev/golang.org/x/sys"><img src="https://img.shields.io/badge/%E7%B3%BB%E7%BB%9F%E8%B0%83%E7%94%A8-x%2Fsys-00ADD8" alt="golang.org/x/sys、x/term"></a>
  <a href="https://github.com/topjohnwu/Magisk"><img src="https://img.shields.io/badge/root%20%E6%96%B9%E6%A1%88-Magisk%20%C2%B7%20APatch%20%C2%B7%20KernelSU-00b4d8" alt="支持 Magisk / APatch / KernelSU 三种 root 方案"></a>
  <a href="https://developer.android.com/jetpack/compose"><img src="https://img.shields.io/badge/Abox%20App-Kotlin%20%C2%B7%20Compose%20M3-7F52FF" alt="Abox 主程序：Kotlin + Jetpack Compose Material 3"></a>
</p>

> **⚠️ 打开硬件连接（`--open-dev`）后容器能直接接管一部分 Android 硬件，非必要不要用！**
>
> 默认情况下容器只使用独立的最小 `/dev`（null/zero/urandom/tty 等标准字符设备），
> 不绑定 Android 的 `/dev`；只有 `abox start --open-dev` 或 App 里打开「硬件连接」开关时，
> 才会把宿主 `/dev` 绑进容器。开关打开后配合共享网络栈，容器里还能直接看到无线网卡
> （wlan0）、USB 主机设备与部分蓝牙节点，容器里就是 root 也拿得到它们——这是刻意放开的能力
>（默认关闭，需要时显式开启）。代价是容器里的操作会把硬件留在 Android 系统不认识的
> 坏状态：**Wi-Fi 打不开、蓝牙连不上、网络掉线、USB 设备失效**。这**不是硬件损坏**，
> 重启 Android 就能恢复，但在那之前手机就是「炸」了的状态。请只在确实需要做安全测试时才碰
> 这些能力，日常跑容器**别对 Android 独占的硬件做它没准备好的事**；用完 `abox stop`，
> 必要时重启 Android 让硬件复位。驱动不支持的操作（如高通 cnss_pci 只注册 managed 模式，
> 切 monitor 只会报 `Operation not supported`）不会坏硬件，但**不报错不代表别的操作都安全**——
> 不确定就别做。
**Abox郑重推出不用修改内核及达到完全隔离的UML模式，但是会有一定的性能损耗！**
**通过UML模式实现不修改原厂内核配置，达到完全隔离的能力**

## 为什么会有 abox

abox 是 **GYcore 的派生项目**。GYcore 渗透智能体在 Android 上需要 Linux 运行时，
当时能选的只有 DroidSpaces——而 DroidSpaces 依赖对内核做改造，对「拿不到内核源码的设备」
基本没法用：换一台原厂机型就得重新编译内核，更别提那些根本不放源码的机器。

所以 abox 换了个思路：**只做类 chroot，不改内核**。

- 发行版放一个解包好的 rootfs 目录（用 `abox rootfs <压缩包> <目录>` 解压出来）
- 只用 Android 已有的能力：`mount` + `unshare` + `chroot` + bind mount
- 不引入 init 系统，不装内核模块，不要求你能编译内核

结果是：**任何已 Root 的 Android 设备都能跑**，换机型不需要重新编译任何东西。
**当然本作者也有一个类项目**
- 那就是[LiteVM](https://github.com/xiguayiqiu/litevm) 详细信息请自行查看QWQ~~
## 你需要什么

| 条件 | 说明 |
| --- | --- |
| 已 Root 的 Android | Magisk / APatch / KernelSU 都行，能 `su` 就够 |
| arm64 或 armv7 | 老 32 位机器也支持；x86_64 需要自行交叉编译 |
| 支持 mount namespace + chroot | 原厂内核基本都带，`abox check` 会当场告诉你 |
| 一点持久存储 | 状态目录与 rootfs 默认放 `/data/adb/abox`；`/data/local/tmp` 会被开机清理，不适合放东西 |
| **不需要**内核源码 | 这是 abox 与 DroidSpaces 最大的区别 |

## 5 分钟跑起来

```bash
# 1) 装上 abox（唯一落点 /data/local/abox/bin/abox，重启保留）
make push              # 按设备 ABI 选产物，rename 覆盖 + md5 校验，再把软链接补进 root shell 的 PATH
#    或者把 dist/abox-android-arm64 推到你喜欢的位置，chmod 755
#    注意：/data/local/tmp 在 Android 11+ 会被开机清理，别把二进制或 rootfs 只留在那儿
#    Abox App 的「安装」按钮做的是同一件事：从 APK 内置二进制原子写到这个落点

# 2) 准备 rootfs 目录（下载发行版压缩包，解压成一个目录）
# 下载系统 rootfs
curl -LO https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/aarch64/alpine-minirootfs-3.20.3-aarch64.tar.gz
adb push alpine-minirootfs-3.20.3-aarch64.tar.gz /data/local/tmp/
# 用 abox 自带的纯 Go 解包解压到持久目录（不需要 root，也不需要设备上有任何外部工具）
adb shell su -c 'mkdir -p /data/adb/abox && abox rootfs /data/local/tmp/alpine-minirootfs-3.20.3-aarch64.tar.gz /data/adb/abox/alpine-rootfs'

# 3) 在设备上启动（su 之后执行）
abox start -r /data/adb/abox/alpine-rootfs -n alpine -net

# 4) 用起来
abox -n alpine enter            # 直接进发行版的 shell 提示符
abox -n alpine exec=uname -a    # 执行一条命令拿输出
abox -n alpine shell 1          # 开第 1 个会话，断开后随时接回并回放历史
abox sessions -n alpine         # 看有哪些会话；--kill 1 结束第 1 个
abox stop -n alpine             # 停止并回收（挂载、登记一起清）
```

不确定这台机器能不能跑，先问一句（终端下 `check`/`doctor` 按级别着色，管道与 `-j` 输出始终是纯文本，`ABOX_COLOR=0` 可强制关闭）：

```bash
abox check          # 只看结论：能不能跑、以什么方式跑、内核空间、进程隔离
abox doctor         # 要看细节：root/SELinux、8 项内核命名空间逐项分类、进程隔离、DNS 上游、实例残留
```
## 日常怎么用

### 启动与来源

```bash
abox start <rootfs 目录> -n <别名> [--net] [-u <用户>] [-s <android目录>] [-fd <端口,…>] [--dns 223.5.5.5] [--uml]
abox start -r alpine-rootfs -n alpine      # 显式指定 rootfs 目录
abox start -r alpine-rootfs -n alpine --uml # User-Mode Linux 模式（独立内核跑在用户态）
abox start alpine-rootfs -n alpine -s /sdcard/Download            # 内部存储目录 → 容器 /storage
abox start alpine-rootfs -n alpine -s /data/x:/mnt/x             # 其余宿主路径 → 同路径（可显式指定）
abox start alpine-rootfs -n alpine -u nobody        # 会话默认用容器里的 nobody 跑（留空=root）
abox start alpine-rootfs -n alpine -net -fd 8080,3000  # 声明对外开放的端口（局域网只放行这些）
```

- 来源只有一个：解包好的 rootfs 目录（位置参数或 `-r`）。ext4 磁盘模式（`-i`）已连同实现整体移除。
- `-s` 的容器内落点：**内部存储的子目录默认挂到 `/storage`**，选中的目录内容直接出现在那里；
  其余宿主路径仍挂同一路径。这条默认由 `abox` 兜（`inst.ParseShares`），不是只在 App 表单里写死——
  老方案存的是不带 guest 的裸路径，只在表单里改的话每次启动容器里还是长出
  `/storage/emulated/0/Download` 那种深路。`/sdcard` 会先归一成 `/storage/emulated/0`，
  两种写法都认。显式写 `-s 宿主:容器` 就照你的来；两条都想占 `/storage` 时第二条自动
  挪到 `/storage/<目录名>`，那个也被占就直接报错——bind 能叠在同一路径上，
  悄悄叠上去只会变成「加了却没生效」。
- 别名是实例的唯一标识，之后所有命令都靠它找到这个容器。
- `-u <用户>` 定下这个实例的默认用户：`enter`/`shell`/`exec` 起来的会话都以它运行
  （uid/gid/附加组与 `HOME`/`USER`/`LOGNAME` 都按容器里的 `/etc/passwd` 给）。
  容器里没有这个人就直接拒绝启动并说明原因，不会等会话起不来才发现。留空就是 root。
- **容器环境按标准 Linux 登录链路加载**：容器就绪后先抓一次登录环境（`/etc/environment`、
  `/etc/profile`、`/etc/profile.d`、`~/.profile`，bash 另补 `~/.bashrc`），`abox exec`、
  `/etc/abox.init.d` 自启脚本和 arun 服务都在这份环境上跑。交互式 shell 用哪个由
  「`--shell` > 实例元数据 > 容器账号 `/etc/passwd` 里的登录 shell > 探测 bash/zsh/sh」决定，
  默认不再无视 `chsh` 改过的登录 shell；启动时读全该 shell 的配置：bash 由 `/run/abox-bashrc`
  按登录顺序读 `/etc/profile`、`/etc/bash.bashrc`、`~/.bash_profile`/`~/.bash_login`/`~/.profile`
  再补 `~/.bashrc`（profile 已 source 过就不重复），每个文件只读一次；zsh 登录交互依次读
  `.zshenv`/`.zprofile`/`.zshrc`/`.zlogin`；POSIX sh 登录读 `/etc/profile` 与 `~/.profile`；
  fish 读自己的配置。`~/.vimrc` 由 vim 按 `HOME` 自行加载（会话的 `HOME` 与 `/etc/passwd`
  一致）。改完配置后新开会话生效；非交互 `exec` 的变量快照要重启实例才更新。
- `-fd 8080,3000` 声明这个实例对外开放哪些端口。**共享网络栈时容器与 Android 是同一个
  network namespace**，容器里的服务 `bind 0.0.0.0:<端口>` 就已经能被局域网直连——
  所以实例启动时 abox 会按 `-fd` 下发 iptables 规则：**局域网只放行声明的端口，未声明的
  一律拒绝**（本机访问与已建立的连接不受影响），实例停止时规则一并回收；没有 `-fd` 时
  局域网访问全部拒绝，要对外开放就把端口加进 `-fd`。UML 模式还支持
  `-fd <宿主端口>:<容器端口>`（如 `2222:22`）的端口映射：宿主监听 `2222`、转发到容器的 `22`，
  多个 UML 容器对外提供同一服务（两个 ssh 的 22、nginx 与 apache2 的 80）时给它们分配不同的
  宿主端口即可，App 卡片会显示 `2222→22` 这类映射胶囊。宿主端口被其它运行中实例或进程占用时
  启动直接报错并给出改端口建议，不会静默丢弃映射。非法端口（非数字、越界、空项、同一宿主端口
  映射到不同容器端口）在启动前就拒绝。
- `--open-net` **全局开放网络**：跳过上面的拦截，局域网可访问容器里 `bind 0.0.0.0` 的
  全部端口（等同于旧的「声明只是展示」行为）。只对 `--net` 有意义，省略 `--net` 时不起
  作用。运行中切换用 `abox net -n <别名> --open / --closed`，立即生效、不用重启实例；
  App 的容器「网络」页也有同一个开关。默认关闭——未声明端口的容器不被局域网访问。
- `--open-dev` **硬件连接**：把 Android 的 `/dev` 绑定到容器的 `/dev`，容器里能直接使用
  Android 的全部设备节点（loop/dm、`/dev/bus/usb`、蓝牙、Wi-Fi 等）。**默认关闭**：容器只挂
  独立 tmpfs 上的最小 `/dev`（null / zero / full / random / urandom / tty / console / ptmx 与
  stdin/stdout/stderr/fd 链接），不暴露 Android 的块设备与硬件节点。只改启动参数，不热切换；
  App 的容器新建/编辑页（独立 Activity）与设置页有同一个「硬件连接」开关，打开前会弹出黑砖风险确认；按实例记录进 `meta.json` 的 `open_dev`。
- `--uml` **User-Mode Linux 模式**：把一份独立的 ARM64 Linux 内核当作普通用户态进程运行，
  rootfs 目录经 hostfs 直接成为客户机根目录，客户机有自己的 PID、挂载与网络视图，
  隔离强于默认的类 chroot 模式，但每次系统调用都要经宿主陷入，**有明显性能牺牲**。
  实例模式记在 `meta.json` 的 `mode`（`uml` / `chroot`），`abox ps -j` 与 App 容器卡片都会显示。
  UML 客户机按实例别名设置 UTS 主机名（`HOSTNAME` 与 `/etc/hosts` 同步），`--net` 通过
  `vec0:transport=fd` 网卡与宿主用户态 NAT 桥接 Android 网络（不依赖宿主 TAP/iptables），
  `-fd` 声明的端口由宿主监听并转发进客户机，局域网其它设备可直接访问；每个 UML 客户机内部
  IP 都是 `10.0.2.15`，但各自跑独立内核、有独立网络栈，彼此不可见也不会 IP 冲突，对外靠宿主
  监听端口区分——同一服务的端口用 `-fd <宿主端口>:<容器端口>` 错开即可（例如容器1 `-fd 2222:22`、
  容器2 `-fd 2223:22`）；  不支持 `--open-dev` 与 `--open-net`（端口开放靠 `-fd`）。内核随 App 内置，安装时先落到
  `/data/local/abox/uml/linux.uml`，建容器时再写进容器自己的 `/boot/linux.uml`，UML 启动直接执行
  容器 `/boot` 里的这份内核（老容器缺文件时自动补齐）；可用 `ABOX_UML_KERNEL` 与
  `ABOX_UML_MEM`（默认 `512M`）覆盖；共享 Android swap 默认开启（`--uml-swap` / `hostswap=on`）：
  客户机物理内存由内核用 memfd（匿名 shmem）支撑，宿主内存紧张时可直接把不活跃页换出压缩进
  Android 的 zRAM，避免落到 flash；用 `--uml-swap=false` 关闭并退回临时文件，
  也可用 `ABOX_UML_SWAP=0` 覆盖，记在 `meta.json` 的 `uml_swap`；
  `enter` / `shell` / `exec` / `stop` / `sessions` / `resize` 的用法与类 chroot 模式一致，
  `--shell` 与登录环境/profile/rc 加载也与类 chroot 模式共用同一套逻辑。
- `--native-init` **使用发行版原版服务管理器**：arun 休息、不参与服务管理，
  由发行版自带的 systemd / OpenRC / runit / SysV init 接管；**只有 UML 模式才能开启**，
  类 chroot 模式固定使用 arun。App 新建/编辑页有同名的「使用发行版原版服务管理器」开关
  （仅在 UML 开启时可操作；开启时不装 arun、停用已有的 `00-arun`，
  服务页改用 `systemctl` / `rc-service` / `sv` / `service` 图形化列出并管理发行版服务，
  运行时探测管理器是否真正可用，systemd 未作 PID 1 时自动回退到 `service`），
  记在 `meta.json` 的 `native_init`。UML 下 OpenRC 会自动建 `/run/openrc/softlevel`
  以允许在非 PID 1 环境启停服务，runit 会自动建 `/run/runit` 并通过 `/etc/service`
  拉起 `runsvdir`，因此 Alpine / Void 等发行版的服务能直接图形化管理。
- 同一个 rootfs 目录同一时刻只能被一个实例使用。

### 窗口尺寸（vim 不错位的关键）

容器里的会话有自己的 PTY，它的行列数决定了 vim/htop 这类全屏程序怎么排版。App 和网页终端
都是**管道客户端**——abox 进程没有控制终端，问不到真实尺寸，所以尺寸必须由客户端显式告诉它：

```bash
abox -n alpine shell 1 --rows 54 --cols 108        # 建会话就带上
abox -n alpine resize --session 1 --rows 30 --cols 90   # 转屏/弹键盘/改字号后跟上
```

`resize` 让 holder 对那个 PTY 发 `TIOCSWINSZ`，内核随即给前台进程组发 `SIGWINCH`，程序自己重画。
旧版本靠往会话里打字 `stty rows … cols …` 纠正，那串字符会进到程序的输入里——vim 正在编辑时
转个屏，`s t t y` + Enter 就被当成命令执行了。这条已经彻底换掉，不再有「转屏后自动 stty」开关。

### 让容器里的程序自己起来（自启）

ABox 只负责两件事：**实例就绪后把程序起一次**，和**停止时把它们收干净**。
「进程挂了就再拉起来」交给容器里的 **arun**（内置的服务管理器，见下一节），ABox 里只留一条自启命令把它带起来——
少一套期望态就少一处要 debug 的地方。

三种状态，优先级从高到低：

| 写法 | 行为 |
| --- | --- |
| `--no-init` | 什么都不跑。容器里放坏了脚本时用它把自己救出来 |
| `-x/--exec '<命令>'`（可重复） | 只用这些命令，**覆盖**容器目录。试一条命令不必改镜像 |
| 两者都不写 | 执行容器里的 `/etc/abox.init.d`，按文件名升序 |

```bash
# 自启目录的写法：一个文件一条命令，10- / 20- 前缀排队，必须有可执行位（下面以 runit 为例）
cat > /data/adb/abox/alpine-rootfs/etc/abox.init.d/00-runit <<'EOF'
#!/bin/sh
exec runsvdir -P /etc/sv
EOF
chmod +x /data/adb/abox/alpine-rootfs/etc/abox.init.d/00-runit

abox start -r /data/adb/abox/alpine-rootfs -n web -net          # 自带目录生效
abox start -r /data/adb/abox/alpine-rootfs -n web -net -x 'nginx -g "daemon off;"'   # 覆盖
abox start -r /data/adb/abox/alpine-rootfs -n web -net --no-init                    # 跳过
```

规则细节：只跑普通文件且带可执行位；目录与 `.` 开头忽略；`.disabled` / `~` 结尾算停用；
一次最多 32 项。每项一个分离会话，stdout 与 stderr 抄进
`$ABOX_HOME/instances/<别名>/init/<序号>-<名>.log`，跳过与失败原因写进同目录的 `holder.log`；
`abox status -n <别名>` 有一行说明这次用的是哪种来源，`abox sessions -n <别名>` 里以
`init-1 / init-2` 列出还活着的项。App 的容器编辑浮窗有「自启命令（一行一条）」输入框，
存进方案、重启实例会原样带回。

两条会咬人的边界：**容器里不要出现 `reboot` / `poweroff` / `telinit`**（没有 PID namespace，
容器内又是 root，那些打的是整机 init，会把手机重启）；手机进入 suspend 后进程还在但网络与 CPU 停了，
真常驻需要 wakelock，ABox 不默认替你拿。

**容器里已经自带 arun**：Abox App 建容器时会装好 `/usr/local/bin/arun`、`/etc/arun.d` 和
`/etc/abox.init.d/00-arun`（内容就是 `exec arun init`），所以「挂了自动再拉」开箱可用，
方案里的自启命令留空也一样。服务定义是 `/etc/arun.d/<名字>/run` 一个可执行脚本，
入口是容器里的 `arun ls` / `start` / `stop` / `restart` / `logs`，或 App 容器卡片上的「服务」按钮；
不走 App 手建容器时，把 arun 拷进容器跑一次 `arun install` 就齐了。

想用 runit 这类纯监督器也行——把 `exec runsvdir -P /etc/sv` 写进自启即可，abox 不挑容器里跑什么；
systemd / OpenRC 这类初始化系统起不来，原因见下面「容器里的服务管理：arun」一节。

### 进去做事

```bash
abox -n alpine enter                 # 交互 shell（会话 0）
abox -n alpine shell 2               # 建/接回第 2 个会话；客户端断开后会话继续存活
abox -n alpine exec='cat /etc/os-release'
abox -n alpine exec=uname -a         # 后面的 token 一起当命令参数
abox -n alpine exec='ps aux' -j      # 单行 JSON，给网站/App 当接口用
```

`-j` 的输出形如：

```json
{"abox_version":"v0.3.2","code":7,"duration_ms":8,"message":"退出码 7","ok":false,
 "session":"exec-2","stderr":"err\n","stdout":"out\n"}
```

### 查看与停止

```bash
abox ps            # 在跑什么（干净停止的条目不再留在列表里）
abox ps -a         # 也看 --keep 保留下来的历史条目
abox status -n alpine
abox stop -n alpine          # 停止 + 回收 + 清除登记
abox stop all                # 一次停干净
abox stop -n alpine --keep   # 停止但保留 meta.json 与日志，便于排查
```

### 制作 rootfs 目录

```bash
abox rootfs <压缩包或目录> <解压路径> [--force]
```

支持 `.tar` / `.tar.gz` / `.tgz` / `.tar.xz` / `.tar.zst` 和裸目录（整树复制）。
纯 Go 解包，**不需要 root、不依赖任何外部工具**，在 PC 上做好再 push 到设备也行。
目标目录非空时会拒绝并提示加 `--force`，避免误覆盖已经在用的发行版。
解出来的目录直接 `abox start -r <目录> -n <别名>` 启动。

> ext4 磁盘模式（`abox img` 命令组、`start -i`）已连实现一起移除：它依赖 loop 块设备，
> 而原厂机型上 loop 常被 APEX 占满、或内核拒绝 userspace loop 读写（详见
> [能力边界](#能力边界诚实版)）。目录模式不需要这些，通用性更好。

## 容器里的服务管理：arun

**arun 是 ABox 容器里的服务管理器。** 一个静态二进制、零依赖，跟着 rootfs 走，负责让容器里的程序
长期跑住：实例启动时把服务拉起来、进程崩了自动重启、随时启停、看状态和日志。

分工是清楚的：

| | abox | arun |
| --- | --- | --- |
| 在哪 | Android 宿主 | 容器里 |
| 管什么 | 实例：挂载、命名空间、会话、回收 | 服务：启停、崩溃再拉、状态、日志 |
| 生命周期 | `abox start` / `abox stop` | `arun init`，由 abox 的自启带起来 |

**为什么不用 systemd / OpenRC / s6？** 因为 ABox 是类 chroot：内核没有 PID 命名空间，
容器里的 PID 1 仍然是 Android 的 init。这些初始化系统都按「自己是整机唯一的 init」来设计，
要接管 PID 1、cgroup 与内核参数，在容器里起不来（实测 systemd、OpenRC、s6 都跑不到正常状态）；
何况 99% 的 rootfs 里根本没装它们。

**runit 呢？** runit 是纯监督器，不要求自己是 PID 1，所以思路可行；但要自己装包、一个服务手写一套
运行脚本、日志还得单独配。arun 就是按 runit 的思路做的——服务定义同样是一个目录一份可执行脚本
（`/etc/arun.d/<名字>/run`），崩溃按 1s→2s→5s→10s→30s 退避重启，日志按大小自动轮转；
差别是它**内置在容器里**（App 建容器时自动装好），命令尽量贴近 systemd 的直觉：

| 想做的事 | systemd | runit | arun |
| --- | --- | --- | --- |
| 列出服务 | `systemctl list-units` | `sv status /etc/sv/*` | `arun ls` |
| 启动 / 停止 / 重启 | `systemctl start 名字` | `sv start /etc/sv/名字` | `arun start 名字` |
| 看日志 | `journalctl -u 名字` | 自己 tail 日志文件 | `arun logs 名字 -f` |
| 服务定义放哪 | 名字.service | `/etc/sv/名字/run` | `/etc/arun.d/名字/run` |

它还多支持几件事：**按需拉起**（先替服务握好端口，第一个连接进来才启动进程）、
**指定普通账号运行**（定义里写 `user`）、`enable` / `disable` 只停自动启动、不删定义。

**已经能用了**：Abox App 建容器时会自动装好 arun，所以方案里的自启命令留空也自带服务管理；
入口是 App 容器卡片上的「服务」页，或者进容器敲 `arun ls`。只用命令行、没走 App 建容器时，
把 arun 拷进容器后跑一次 `arun install`，程序、目录和开机自启都会配好。
完整规则见 [Arun/README.md](Arun/README.md)。

## 网络：现在只有两种

| 写法 | 效果 | 容器里 `ip addr` 看到 |
| --- | --- | --- |
| `--net` | 共享 Android 网络栈（**推荐**，能上网） | 宿主的全部网卡（wlan0、rmnet_*…） |
| 省略 `--net` | 独立网络空间里只有回环，出不去 | `lo`（+ 内核预置的 `state DOWN` 隧道设备） |

DNS 不用你操心：共享模式下如果容器里没有可用的 `nameserver`，abox 会给它补一份
（默认路由网关 + 114.114.114.114 + 223.5.5.5，带 `options timeout:2 attempts:1 rotate`）；
发行版自己配好的不动。想固定上游就 `--dns 223.5.5.5,114.114.114.114`（会存进元数据）
或 `export ABOX_DNS=...`，非法值（域名、错 IP）直接拒绝。

**为什么没有网络隔离**：0.2.0 之前有 `--net mode=nwic`（独立 netns + veth + NAT + DNS 中继），
实测一加 9 Pro 与 10 Pro 都不可用——ROM 自带的 eBPF（`prog_oplus-netd_*`）只承认应用 socket
的流量，容器 netns 出来的包连本机投递都被丢（宿主连自己那个 `10.99.0.2` 都 ping 不通）。
这不是 abox 能改的事情，与其留一个「配置正确但一定不通」的模式，不如整条删掉。
现在 abox **不碰转发**：不建 veth、不碰 NAT、不改 `ip_forward`；唯一下发的 iptables 规则是
INPUT 链上按 `-fd` 的局域网放行/拦截（见「启动与来源」一节），实例停止时回收。
老写法会被明确拒绝并给出上面两种替代：

```
$ abox start -r alpine-rootfs -n t9 -net mode=nwic
abox: 独立网络空间（--net mode=nwic）已移除：veth + NAT + DNS 中继整条链路都不再支持。
```

## 出问题怎么办

| 现象 | 原因 | 怎么办 |
| --- | --- | --- |
| `ping: bad address <域名>` | 容器里没有可用的 `nameserver`（旧进程生成的 resolv.conf） | `abox stop -n <别名>` 后用当前版本重启实例；`abox doctor` 会点名哪个别名 |
| `启动容器会话进程失败: … invalid argument` | 内核没编某个命名空间，最常见是 `CONFIG_IPC_NS` | 新版本会自动探测并退让（只少掉对应隔离）；`abox doctor` 的「命名空间」行会按需要/可忽略/不需要逐项说明 |
| `启动容器会话进程失败: … operation not permitted` | 没进 root 域（SELinux Enforcing 下 `shell` 域不允许 unshare） | 用 `su` 之后再执行；必要时在 Magisk/APatch/KernelSU 里放行 |
| `cp`/`adb push` 覆盖二进制报 `Text file busy` | 有实例正在执行它 | 先 `abox stop all`；`make push` 走「临时文件 + rename + md5 校验」，不会碰到这个 |
| 升级了二进制但行为没变 | 常驻的 `__daemon` / `__holder` 还是旧进程 | `abox stop -n <别名>` 后重新启动实例 |
| 装了新版 App，功能却像没生效 | 覆盖安装 App 不会换掉设备上那个 `abox` 二进制，新命令在它上面不存在 | 新版 App 会弹窗要求重装二进制（或去设置页点「重装 abox 二进制」），装完把实例停掉重新起 |
| App 显示「运行中」，但 `abox ps` 说没有实例、`enter` 连不上会话 | 状态目录会随权限变：`/data/adb` 是 `0700 root`，非 root 连探测都失败，`abox` 就退到 `/data/local/tmp/abox`；App 的每条命令都走 `su -c`（root），所以它看得见、你的 shell 看不见 | 用 root 执行：`su -c 'abox ps'`（或 `ABOX_HOME=/data/adb/abox abox -n <别名> enter`）。现在报「没有实例」时会直接写清 abox 版本、二进制路径、uid 与状态目录，另一个目录里有几个实例也一并点出来 |
| 崩溃 / 断电后 `ps` 里出现「残留」条目 | 容器挂载还占着系统资源 | `abox stop all`（连残留挂载与登记一起回收） |
| vim/vi 里状态行画在屏幕中间、退出后满屏错位 | 容器里的 PTY 还停在 80x24：App 与网页终端是管道客户端，abox 问不到它们的尺寸 | 装本版 abox + 本版 App（建会话带 `--rows/--cols`，尺寸变了走 `abox resize`）；应急可在终端顶部点「适配」 |
| 换一台设备不确定能不能用 | 内核配置差异很大 | 先 `abox check`（结论），再 `abox doctor`（细节）；内核空间 8 项全部支持是最佳情况；`进程隔离` 行会说明 cgroup + seccomp user_notif 是否生效或为何退让 |

## 能力边界（诚实版）

- **不隔离 PID，但尽力挡住跨 cgroup 的进程操作**：容器里 `ps` 能看到宿主进程，`/proc/1` 是 Android 的 init。
  `unshare(CLONE_NEWPID)` 之后进程处于「待激活」的 PID 命名空间，Go 运行时创建线程会直接
  `EINVAL`；PRD 的定位就是共享内核的类 chroot，所以不做。作为补偿，abox 会把实例放进独立 cgroup，
  并在会话入口挂 seccomp user_notif 过滤器：容器仍能看见 Android 进程，但跨 cgroup 的
  `kill/tkill/tgkill/ptrace/process_vm/pidfd_open/调度/优先级/资源限制` 等会被拒绝（`abox check` /
  `abox doctor` 与 App 设备检测页会显示进程隔离状态）。检测里「设备能力」与「启动路径」分开报：
  App 经 `su -c` 启动时进程链上带着 Android 的应用级 seccomp 过滤器，装新过滤器会把它一起激活、
  容器里的 glibc 程序会被 SIGSYS 杀掉，所以这条路径启动的实例用不上这层拦截——这时检测页写
  「设备支持 + 启动路径受限」，不会写成「未启用」（后者会被读成这台机器没有这个能力）。
  只有 cgroup 不可写、内核没有 user_notif/CONTINUE 时才是不启用：保持原有行为、不阻止启动；
  探针被继承链打断（`continue_probe=blocked`）时报「未能确认」，不写成「设备不支持」。
  每个实例的实际状态（实例 cgroup 落点、拦截层起没起、没起的原因）在实例目录的
  `isolation.json` 里，`abox status -n <别名>` 直接显示，不用去翻 holder.log。
  cgroup 归组、内存/CPU 限额与残留回收在所有启动路径都生效。CPU 限额走三条互不依赖的路：CFS 时间配额（老内核的 `cpu.cfs_*`）、cpuset 限核集合（真正限制容器总共能用多少 CPU）、uclamp 单任务封顶（限制单个任务能跑多快的 capacity，**不是**时间配额）——本机（OnePlus 9 Pro / Android 12+）的 CFS 接口已被内核删掉，实际靠 cpuset 限到 7/8 核加 uclamp 生效。
  它只拦 syscall 入口，不改变 `/proc/<pid>/mem`、`/proc/<pid>/root` 等文件路径权限；同实例内容器进程互相操作仍允许。
- **两条启动路径的隔离强度不一样（真机实测）**：从 adb / root 终端这类干净起点起的实例，
  容器对宿主的 `kill`/`ptrace`/`process_vm_readv`/调度类操作全部回 `Operation not permitted`，
  对宿主对照进程真发 `SIGKILL` 也被拒；**App 经 `su -c` 起的实例这层拦截整个不生效**——
  跨组 `kill`/`ptrace` 放行，容器能真的杀掉宿主进程（实测宿主进程变僵尸）。原因是进程链上带着
  Android 的应用级 seccomp 过滤器，而这条继承链内核不允许关掉（`PR_SET_SECCOMP` 关它回 `EINVAL`），
  装自己的过滤器又会把它一起激活、把容器里的 glibc 程序打成 SIGSYS。
  两种路径下 `reboot`/`kexec`/加载内核模块都仍被挡住：会话入口把 `CAP_SYS_BOOT`/`CAP_SYS_MODULE`
  从 bounding set 与当前能力集（permitted/effective/inheritable）三层一起丢掉。
  另外 `/proc/<pid>/mem` 实测可写、`/proc/sys/kernel/core_pattern` 与 `/proc/sysrq-trigger` 也可写，
  这些文件路径 seccomp 拦不到——要更强的边界得靠非 root 容器或只读 proc/sys，代价是容器内的 root 体验。
- **cgroup 命名空间有就启用、没有就退让**：`CLONE_NEWCGROUP` 可用时随容器一起 unshare，
  给容器独立的 cgroup 命名空间视图；内核没有 `CONFIG_CGROUP_NS`、探测失败或联合 unshare
  被拒时自动退让（容器与 Android 共享 cgroup 视图），其余隔离和启动不受影响，`abox check`
  的退让说明与 `abox doctor` 的命名空间清单会点出来。
  连带的结果是 **systemd / OpenRC / s6 这类初始化系统在容器里起不来**：它们都假定自己是整机唯一的
  init，而这里 PID 1 是 Android init；要常驻的服务管理请用内置的 `arun`（或 runit 这类纯监督器）。
- **容器内就是 root**：没做 uid 映射（`CLONE_NEWUSER` 在很多 Android 内核上被禁）。
  别把不受信任的东西跑在里面。
- **网络隔离已移除**：见上面「网络」一节的原因。要上网就用 `--net`。
- **⚠️ 从 v0.3.2 起容器能直接接管一部分 Android 硬件，非必要不要用**：详见文首醒目标记——
  容器里的操作会把硬件留在 Android 系统不认识的坏状态（Wi-Fi 打不开、蓝牙连不上、网络掉线、
  USB 设备失效），重启 Android 才能恢复。日常跑容器别碰这些能力。
- **类 chroot 没有端口转发，只有放行名单**：共享网络下 `-fd` 是局域网放行名单（未声明端口被
  iptables 拒绝），本机访问与已建立的连接不受影响；UML 例外，它用 `-fd <宿主端口>:<容器端口>`
  在宿主侧做真正的端口转发（见「--uml」一节）。独立网络空间（省略 `--net`）里只有 `lo`，
  没有 veth 可转发，容器端口对外不可达；要暴露服务请用 `--net` + `bind 0.0.0.0` + `-fd`，
  或 `adb forward`、ssh/frp 这类出站隧道。
- **磁盘模式（ext4/loop）已连实现一起删除**：`abox img` 命令组、`abox start -i`、
  `internal/loopdev`、`internal/e2fs`（go:embed 的静态 e2fsprogs）全部下线，来源统一为
  rootfs 目录（`abox rootfs` 解压）。原因：部分原厂 ROM 让 userspace 新建的 loop 全部 I/O 失败，
  磁盘方式在这些机器上无解，而目录模式不依赖 loop、通用性最好（少掉的内置工具也让
  Android 二进制从 13MB 降到 6.4MB）。
- **状态目录要落在真实存储**：放 `tmpfs` 上的状态会随重启丢失；放 `/data/local/tmp` 时
  Android 11+ 会在开机后清理掉（默认值已经改成 `/data/adb/abox`）；放 `/sdcard`（fuse）时
  chroot 需要的权限与设备节点不支持，abox 会直接拒绝并提示改用 `-s` 共享进去。

## 命令速查

```bash
abox check [-r <rootfs 目录>] [-j]    # 能不能跑、以什么方式跑（退出码即结论）
abox doctor [-r <rootfs 目录>] [-j]   # 逐项环境自检
abox rootfs <压缩包或目录> <解压路径> [--force]   # 解压出唯一来源（纯 Go，无需 root 与外部工具）
abox start -r <rootfs 目录> -n <别名> [--net] [-s <目录>] [-fd <端口,…>] [--dns <IP,…>] [-x <命令>] [--no-init] [shell]
abox ps [-j] [-a]
abox status -n <别名> [-j]
abox -n <别名> enter | shell [会话号] | exec=<命令> [-j]
abox sessions -n <别名> [-j] [--kill <会话号>] [--force]   # 列会话 / 结束会话
abox -n <别名> resize [--session <会话号>] --rows <行> --cols <列>   # 把窗口尺寸同步给会话
abox stop -n <别名> [--force] [--keep] | abox stop all
abox version | abox --help | abox completion zsh
```

PRD 的老写法（`abox -n 别名 exec=命令`、`-net`、单横线长开关）与规范写法等价；
常见误写会被认出来并给出正确写法，而不是甩一句看不懂的错。

## 想自己编译 / 参与开发

日常使用不需要编译。构建、测试（单测 + 239 项端到端 + 设备端脚本）、装到设备（`make push` / `make install-device`）、
实现结构与内部角色、图标规范见 **[docs/DEVELOP.md](docs/DEVELOP.md)**；
变更记录见 **[LOG.md](LOG.md)**；原始需求见 **[prd.md](prd.md)**。
