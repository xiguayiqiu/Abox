<p align="center">
  <img src="logo.png" width="128" height="128" alt="abox 图标：盒子里的终端提示符">
</p>

# Abox

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/%E5%8D%8F%E8%AE%AE-GPL--3.0-blue" alt="开源协议 GPL-3.0"></a>
  <img src="https://img.shields.io/badge/%E7%89%88%E6%9C%AC-v0.3.7-2ea44f" alt="版本 v0.3.7">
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
abox check          # 只看结论：能不能跑、以什么方式跑、内核空间、进程隔离与 pKVM+AVF 状态
abox doctor         # 要看细节：root/SELinux、8 项内核命名空间逐项分类、进程隔离、pKVM+AVF、DNS 上游、实例残留
```
## 日常怎么用

### 启动与来源

```bash
abox start <rootfs 目录> -n <别名> [--net] [-u <用户>] [-s <android目录>] [-fd <端口,…>] [--dns 223.5.5.5]
abox start -r alpine-rootfs -n alpine      # 显式指定 rootfs 目录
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
  局域网访问全部拒绝，要对外开放就把端口加进 `-fd`。非法端口（非数字、越界、空项）
  在启动前就拒绝。
- `--open-net` **全局开放网络**：跳过上面的拦截，局域网可访问容器里 `bind 0.0.0.0` 的
  全部端口（等同于旧的「声明只是展示」行为）。只对 `--net` 有意义，省略 `--net` 时不起
  作用。运行中切换用 `abox net -n <别名> --open / --closed`，立即生效、不用重启实例；
  App 的容器「网络」页也有同一个开关。默认关闭——未声明端口的容器不被局域网访问。
- `--open-dev` **硬件连接**：把 Android 的 `/dev` 绑定到容器的 `/dev`，容器里能直接使用
  Android 的全部设备节点（loop/dm、`/dev/bus/usb`、蓝牙、Wi-Fi 等）。**默认关闭**：容器只挂
  独立 tmpfs 上的最小 `/dev`（null / zero / full / random / urandom / tty / console / ptmx 与
  stdin/stdout/stderr/fd 链接），不暴露 Android 的块设备与硬件节点。只改启动参数，不热切换；
  App 的容器新建/编辑页（独立 Activity）与设置页有同一个「硬件连接」开关，打开前会弹出黑砖风险确认；按实例记录进 `meta.json` 的 `open_dev`。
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

## QEMU 虚拟机（abox vm）

容器共享 Android 内核；有些东西必须一整套自己的内核才能跑（不同内核版本、systemd、
需要独立网络栈的服务）。`abox vm` 用 QEMU 跑一台**无 GUI** 的标准 Linux 虚拟机：
串口就是它的控制台，端口映射是访问虚拟机内部服务的入口。

前提是设备上有 QEMU 运行时。`make qemu` 会用 NDK 把 QEMU 交叉编译成 Android arm64
运行时（只带 x86_64 与 aarch64 两个客户机目标）：第三方依赖全部静态编入，QEMU 自身
动态链接 bionic 的 libc/libm（Android 上静态 bionic 会因为 TLS 段对齐与自搬迁问题直接崩掉，
这条路实测不可用）。产物是 `dist/qemu-android-arm64.tar.gz`；打进 APK 后，App「状态」页的
「QEMU 运行时」卡片可以把它装到 `/data/local/abox/qemu`。

**设备是否支持 Android 的 pKVM + AVF**（Android 侧受保护虚拟机能力）由
`abox check` / `abox doctor` / `abox vm env` 一并探测：检查 bootloader 属性
`ro.boot.hypervisor.vm.supported`、`ro.boot.hypervisor.protected_vm.supported`、`/dev/kvm`
能否打开以及 `com.android.virt`（AVF APEX）是否存在，结果在 `pkvm_avf` 字段并展示在 App
的设备检测页与运行时卡片。不支持不影响 abox 容器或 QEMU；它只是说明能否用 Android 自带的
受保护虚拟机能力，`abox vm` 仍走自己的 QEMU 运行时。

标准装法是「空白磁盘 + Linux 安装 ISO」：第一次启动从光盘引导，在安装器里把系统装进磁盘；
装好后收回 ISO，之后就从磁盘引导。已有系统的磁盘不必再选 ISO。

```bash
# 1) 把安装 ISO 推到设备；建虚拟机只填容量，磁盘自动落成 Images/<别名>.qcow2
adb push debian-12.iso /data/local/Abox/Images/
abox vm create -n debian --size 8G \
  --iso /data/local/Abox/Images/debian-12.iso -p 2222:22 --vnc

# 2) 启动并在 App 的「桌面」里完成安装（挂 ISO 会自动开 VNC）
abox vm start -n debian -i /data/local/Abox/Images/debian.qcow2 -p 2222:22

# 3) 装好后收回光盘，改从磁盘引导
abox vm stop -n debian
abox vm edit -n debian --clear-iso
abox vm start -n debian -i /data/local/Abox/Images/debian.qcow2 -p 2222:22

# 4) 用起来
abox vm console -n debian        # 虚拟机控制台（hvc0，Ctrl-] 脱离；终端尺寸实时同步）
abox vm resize -n debian --cols 80 --rows 24   # 手动把终端网格推给客户机
ssh -p 2222 root@<手机IP>        # 端口映射：宿主 2222 → 虚拟机 22
abox vm ps | abox vm status -n debian
```

也可以用现成的云镜像（Alpine 官方云镜像带 cloud-init）：`--root-password` 会生成种子盘
在第一次开机设置 root 密码，不需要 ISO，也不需要新建磁盘：

```bash
curl -LO https://dl-cdn.alpinelinux.org/alpine/v3.21/releases/cloud/alpine-3.21.10-x86_64-bios-cloudinit-r0.qcow2
adb push alpine-3.21.10-x86_64-bios-cloudinit-r0.qcow2 /data/local/Abox/Images/
abox vm start -n alpine -i /data/local/Abox/Images/alpine-3.21.10-x86_64-bios-cloudinit-r0.qcow2 \
  -p 2222:22 --root-password 'your-pass'
```

网络是独立的：虚拟机有自己的网络栈（QEMU 用户态网络 10.0.2.0/24），宿主与局域网
只能通过 `-p 宿主端口:客户机端口` 访问虚拟机里的服务。

VNC 是**可选**的（平时默认不开）：需要图形界面时加 `--vnc`；挂安装 ISO 时会自动打开
（boot menu 与安装器都在视频控制台上）。QEMU 会挂显示设备、USB 键盘与绝对坐标指针，并在
`127.0.0.1:5900` 起 VNC，App 的虚拟机卡片上直接点「桌面」用自带客户端打开
（独立的 `:vnc` 模块，RFB 3.8，带屏幕按键条；也可用「键盘」调出输入法）。
输入支持触摸与实体键鼠：触控模式点按左键、长按右键、双指滚动/右键，工具条可切到
「触摸板」模式用滑动移动光标；USB/蓝牙鼠标接上手机后悬停、左右中键与滚轮都能直接用，
USB/蓝牙键盘的字符、方向/功能键与修饰键也按正常的按下/抬起发给虚拟机。
开启「局域网可访问」（`--lan`）时 VNC 会绑到 `0.0.0.0`，同网段设备可直接连
`手机IP:5900`——VNC 没有密码，只建议在可信网络里开。
x86_64 客户机用标准 VGA，aarch64 用 ramfb，确保 ARM UEFI 固件阶段也有 framebuffer 输出；
启用 VNC 时会自动挂载 USB 键盘与平板指针，避免 ARM 客机缺少默认键鼠设备。映射默认只绑 127.0.0.1
（只有手机本机能连），加 `--lan` 才绑 0.0.0.0——对局域网开放时记得自己收紧虚拟机里的服务。

官方云镜像靠 cloud-init 初始化。`--root-password` 会自动生成一个卷标为 `cidata` 的
种子盘（ISO）并挂成第二块盘；也可以 `abox vm seed -o seed.iso ...` 单独生成。
cloud-init 只在第一次开机执行。镜像文件名里带 `aarch64/arm64` 或 `x86_64/amd64` 时会
自动选架构，也可以用 `--arch` 明确指定。

引导方式按架构自动选：x86_64 用随包带的 SeaBIOS；aarch64 的官方云镜像都是 UEFI，
运行时里带了 edk2 固件并会自动挂上。安装 ISO 在 x86_64 上挂成 IDE 光驱，aarch64 的
`virt` 机型没有 IDE，挂成 USB 光驱（edk2 带 USB 驱动）；两种都由固件优先从光盘引导。
`--iso` 随时可以用 `abox vm edit --clear-iso` 收回。也可以用 `--kernel/--initrd/--append` 直接引导。

不少 aarch64 安装 ISO（比如 Alpine）的 GRUB 只把控制台留在串口，进入 GRUB 后 VNC 可能显示
QEMU 的 “Display output is not active.”。abox 在 aarch64 + ISO 启动时会自动从 ISO 的 GRUB
配置里取出内核与 initramfs，直接引导并补上 `console=tty0`（串口同时保留），
所以 VNC 里能看到安装器；提取失败时才回退到固件引导。

设备模拟可以按需换（App 的新建/编辑窗口里同样能选）：

- **芯片组** `--machine`：`q35`（x86_64 默认）/ `pc`（i440fx）/ `virt`（aarch64 默认）/ `auto`。
- **网卡** `--nic`：`virtio`（默认）/ `e1000` / `e1000e` / `rtl8139` / `none`。
- **声卡** `--sound`：`none`（默认）/ `hda` / `ac97` / `virtio`。宿主端用 QEMU 的
  `none` 音频后端：客户机里能看到并驱动声卡，但没有声音输出（Android 上没有 ALSA/PulseAudio）。
- **Android 目录共享** `--share <目录>`：走 virtio-9p，挂载标签固定 `hostshare`。
  客户机里执行 `mount -t 9p -o trans=virtio,version=9p2000.L hostshare /mnt` 即可读写。
  需要新版 QEMU 运行时（带 9p；旧运行时 `abox vm env` 会拒绝 `--share`，到「状态」页重装）。
- **USB 平板** `--tablet`（新虚拟机默认开）：给客户机绝对坐标指针；启用 VNC 时会自动挂载，
  确保远程鼠标可控。关闭 VNC 时可用 `--tablet=false` 关闭。

运行时的磁盘工具（纯用户态，不需要 loop）：

```bash
abox vm disk resize /data/local/Abox/Images/debian.qcow2 --size 16G   # 扩容（连文件系统一起）
abox vm disk info /data/local/Abox/Images/debian.qcow2                # 容量/文件系统信息
abox vm disk format data.raw --label data                            # 格式化已有 raw 镜像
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
| 换一台设备不确定能不能用 | 内核配置差异很大 | 先 `abox check`（结论），再 `abox doctor`（细节）；内核空间 8 项全部支持是最佳情况；`进程隔离` 行会说明 cgroup + seccomp user_notif 是否生效或为何退让；`pKVM + AVF` 行给出 Android 虚拟化能力是否可用及缺项 |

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
- **没有端口转发，只有放行名单**：共享网络下 `-fd` 是局域网放行名单（未声明端口被
  iptables 拒绝），本机访问与已建立的连接不受影响。独立网络空间（省略 `--net`）里只有 `lo`，
  没有 veth 可转发，容器端口对外不可达；要暴露服务请用 `--net` + `bind 0.0.0.0` + `-fd`，
  或 `adb forward`、ssh/frp 这类出站隧道。
- **磁盘模式（ext4/loop）已连实现一起删除**：`abox img` 命令组、`abox start -i`、
  `internal/loopdev`、`internal/e2fs`（go:embed 的静态 e2fsprogs）全部下线，来源统一为
  rootfs 目录（`abox rootfs` 解压）。原因：部分原厂 ROM 让 userspace 新建的 loop 全部 I/O 失败，
  磁盘方式在这些机器上无解，而目录模式不依赖 loop、通用性最好（少掉的内置工具也让
  Android 二进制从 13MB 降到 6.4MB）。
- **虚拟机没有本地 GUI**：宿主上没有图形窗口，交互面是虚拟机控制台（`abox vm console`，
  走 virtio-console / hvc0，终端网格尺寸实时同步客户机）与
  按需打开的 VNC（`--vnc`，App 自带客户端；挂安装 ISO 时自动开启）。
  手机内核没有 KVM 时是全模拟（TCG），x86_64 客户机会明显慢；aarch64 客户机在支持
  `/dev/kvm` 的内核上能接近原生，但多数 Android 内核没有 KVM（`abox vm env` 会给出结论）。
  `abox check` / `abox doctor` 的 `pkvm_avf` 另外报告设备是否具备 Android pKVM + AVF
  受保护虚拟机能力（bootloader 属性、`/dev/kvm` 与 `com.android.virt` APEX），它与
  `abox vm` 使用的 QEMU 是两套东西，不支持不会阻止容器或虚拟机运行。
- **种子盘依赖镜像里的 cloud-init**：不带 cloud-init 的镜像要么自己准备好账号，
  要么用 `--kernel/--initrd/--append` 直接引导跑自己的 init。种子只在第一次开机生效。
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
abox vm env [-j]                     # QEMU 运行时与 pKVM+AVF 状态（装没装、架构、KVM、Android 虚拟化）
abox vm create -n <别名> --size 8G [--iso <安装盘>] [-i <已有镜像>] [-p 宿主:客户机[:tcp|udp]]... [--lan] [--vnc]
    [--machine auto|q35|pc|virt] [--nic auto|virtio|e1000|e1000e|rtl8139|none]
    [--sound none|hda|ac97|virtio] [--share <目录>] [--tablet[=false]]   # 只建方案
abox vm start -n <别名> -i <镜像> [--iso <安装盘>] [-p 宿主:客户机[:tcp|udp]]... [--lan] [--vnc]
    [--mem MB] [--cpu N] [--arch auto|x86_64|aarch64] [--root-password P] [--ssh-key 公钥]
    [--machine ...] [--nic ...] [--sound ...] [--share <目录>] [--tablet[=false]]
abox vm ps [-a] [-j] | abox vm status -n <别名> [-j] | abox vm stop -n <别名> [--force] [--forget] [--delete-image]
abox vm console -n <别名>             # 虚拟机控制台（hvc0，Ctrl-] 脱离）
abox vm resize -n <别名> --cols N --rows M   # 把终端网格实时推给客户机（SIGWINCH 重绘）
abox vm seed -o <iso> --hostname <名> --root-password <密码> [--ssh-key 公钥]   # cloud-init 种子盘
abox vm edit -n <别名> [--mem MB] [--cpu N] [--arch ...] [--image ...] [--iso ...] [--clear-iso] [-p 宿主:客户机]... [--clear-ports] [--lan[=false]] [--vnc[=false]]
    [--machine ...] [--nic ...] [--sound ...] [--share <目录>|--clear-share] [--tablet[=false]]
abox vm disk resize <镜像> --size <容量> [--grow-fs=false]
abox vm disk format <raw 镜像> [--label 名]
abox vm disk info <镜像> [-j]
abox version | abox --help | abox completion zsh
```

PRD 的老写法（`abox -n 别名 exec=命令`、`-net`、单横线长开关）与规范写法等价；
常见误写会被认出来并给出正确写法，而不是甩一句看不懂的错。

## 想自己编译 / 参与开发

日常使用不需要编译。构建、测试（单测 + 239 项端到端 + 设备端脚本）、装到设备（`make push` / `make install-device`）、
实现结构与内部角色、图标规范见 **[docs/DEVELOP.md](docs/DEVELOP.md)**；
变更记录见 **[LOG.md](LOG.md)**；原始需求见 **[prd.md](prd.md)**。
