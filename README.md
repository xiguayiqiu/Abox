<p align="center">
  <img src="logo.png" width="128" height="128" alt="abox 图标：盒子里的终端提示符">
</p>

# Abox

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/%E5%8D%8F%E8%AE%AE-GPL--3.0-blue" alt="开源协议 GPL-3.0"></a>
  <img src="https://img.shields.io/badge/%E7%89%88%E6%9C%AC-v0.2.2-2ea44f" alt="版本 v0.2.2">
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

**徽章说明**：语言/运行时 = Go 1.27（`CGO_ENABLED=0` 编出的单个静态二进制，push 到设备即可用）；
内核侧只用现成能力 —— `mount` + `unshare` + `chroot` + bind mount，不改内核、不装内核模块；
发行版来源统一为解包好的 rootfs 目录（`abox rootfs` 纯 Go 解压，不依赖 loop 与 e2fsprogs）；
Abox 主程序（`Abox-app-android/`）是 Kotlin + Jetpack Compose（Material 3）原生 Android 应用，`make app` 构建；
旧版 Wails v3 + Vue 3 实现已整体删除，不再构建也不再对照。
没有放 CI / 覆盖率徽章：仓库暂未配置 CI，验证靠 `make test`、`sudo make e2e`（211 项端到端）
与 `scripts/device-check.sh`（设备端逐项自检）。

在已经拿到 Root 的 Android 手机上跑**标准 Linux 发行版**：Alpine、Debian、Ubuntu、Arch 都行。
单个静态二进制（无 cgo，不依赖设备上的任何工具），
发行版 push 到设备就能启动；起来之后任何外部程序都能 `exec` 进去拿输出——不用重刷 ROM，不用自编译内核，**不需要内核源码**。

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
# 用 abox 自带的纯 Go 解包解压到持久目录（不需要 root、不依赖 loop 与 e2fsprogs）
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
abox check          # 只看结论：能不能跑、以什么方式跑、下一步做什么（退出码就是答案）
abox doctor         # 要看细节：root/SELinux、命名空间、DNS 上游、实例残留
```
## 日常怎么用

### 启动与来源

```bash
abox start <rootfs 目录> -n <别名> [--net] [-u <用户>] [-s <android目录>] [--dns 223.5.5.5]
abox start -r alpine-rootfs -n alpine      # 显式指定 rootfs 目录
abox start alpine-rootfs -n alpine -s /sdcard/Download   # 共享 Android 目录到容器同路径
abox start alpine-rootfs -n alpine -s /data/x:/mnt/x     # 共享并改容器内路径
abox start alpine-rootfs -n alpine -u nobody        # 会话默认用容器里的 nobody 跑（留空=root）
```

- 来源只有一个：解包好的 rootfs 目录（位置参数或 `-r`）。ext4 磁盘模式（`-i`）已移除。
- 别名是实例的唯一标识，之后所有命令都靠它找到这个容器。
- `-u <用户>` 定下这个实例的默认用户：`enter`/`shell`/`exec` 起来的会话都以它运行
  （uid/gid/附加组与 `HOME`/`USER`/`LOGNAME` 都按容器里的 `/etc/passwd` 给）。
  容器里没有这个人就直接拒绝启动并说明原因，不会等会话起不来才发现。留空就是 root。
- 同一个 rootfs 目录同一时刻只能被一个实例使用。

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
{"abox_version":"v0.2.2","code":7,"duration_ms":8,"message":"退出码 7","ok":false,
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
纯 Go 解包，**不需要 root、不依赖 loop 与 e2fsprogs**，在 PC 上做好再 push 到设备也行。
目标目录非空时会拒绝并提示加 `--force`，避免误覆盖已经在用的发行版。
解出来的目录直接 `abox start -r <目录> -n <别名>` 启动。

> ext4 磁盘模式（`abox img` 命令组、`start -i`）已整体移除：它依赖 loop 块设备，
> 而原厂机型上 loop 常被 APEX 占满、或内核拒绝 userspace loop 读写（详见
> [能力边界](#能力边界诚实版)）。目录模式不需要这些，通用性更好。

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
现在 abox **完全不碰转发**：不建 veth、不下发 iptables/nft 规则、不改 `ip_forward`。
老写法会被明确拒绝并给出上面两种替代：

```
$ abox start -i alpine.ext4 -n t9 -net mode=nwic
abox: 独立网络空间（--net mode=nwic）已移除：veth + NAT + DNS 中继整条链路都不再支持。
```

## 出问题怎么办

| 现象 | 原因 | 怎么办 |
| --- | --- | --- |
| `ping: bad address <域名>` | 容器里没有可用的 `nameserver`（旧进程生成的 resolv.conf） | `abox stop -n <别名>` 后用当前版本重启实例；`abox doctor` 会点名哪个别名 |
| `启动容器会话进程失败: … invalid argument` | 内核没编某个命名空间，最常见是 `CONFIG_IPC_NS` | 新版本会自动探测并退让（只少掉对应隔离）；`abox doctor` 的「命名空间」四行会直接说明 |
| `启动容器会话进程失败: … operation not permitted` | 没进 root 域（SELinux Enforcing 下 `shell` 域不允许 unshare） | 用 `su` 之后再执行；必要时在 Magisk/APatch/KernelSU 里放行 |
| `cp`/`adb push` 覆盖二进制报 `Text file busy` | 有实例正在执行它 | 先 `abox stop all`；`make push` 走「临时文件 + rename + md5 校验」，不会碰到这个 |
| 升级了二进制但行为没变 | 常驻的 `__daemon` / `__holder` 还是旧进程 | `abox stop -n <别名>` 后重新启动实例 |
| App 显示「运行中」，但 `abox ps` 说没有实例、`enter` 连不上会话 | 状态目录会随权限变：`/data/adb` 是 `0700 root`，非 root 连探测都失败，`abox` 就退到 `/data/local/tmp/abox`；App 的每条命令都走 `su -c`（root），所以它看得见、你的 shell 看不见 | 用 root 执行：`su -c 'abox ps'`（或 `ABOX_HOME=/data/adb/abox abox -n <别名> enter`）。现在报「没有实例」时会直接写清 abox 版本、二进制路径、uid 与状态目录，另一个目录里有几个实例也一并点出来 |
| 崩溃 / 断电后 `ps` 里出现「残留」条目 | 挂载或 loop 还占着系统资源 | `abox stop all`（连残留挂载与登记一起回收） |
| 换一台设备不确定能不能用 | 内核配置差异很大 | 先 `abox check`（结论），再 `abox doctor`（细节） |

## 能力边界（诚实版）

- **不隔离 PID**：容器里 `ps` 能看到宿主进程，`/proc/1` 是 Android 的 init。
  `unshare(CLONE_NEWPID)` 之后进程处于「待激活」的 PID 命名空间，Go 运行时创建线程会直接
  `EINVAL`；PRD 的定位就是共享内核的类 chroot，所以不做。需要真隔离请换方案。
- **容器内就是 root**：没做 uid 映射（`CLONE_NEWUSER` 在很多 Android 内核上被禁）。
  别把不受信任的东西跑在里面。
- **网络隔离已移除**：见上面「网络」一节的原因。要上网就用 `--net`。
- **磁盘模式（ext4/loop）已移除**：`abox img` 命令组与 `abox start -i` 整体下线，来源统一为
  rootfs 目录（`abox rootfs` 解压）。原因：部分原厂 ROM 让 userspace 新建的 loop 全部 I/O 失败，
  磁盘方式在这些机器上无解，而目录模式不依赖 loop、通用性最好。
- **状态目录要落在真实存储**：放 `tmpfs` 上的状态会随重启丢失；放 `/data/local/tmp` 时
  Android 11+ 会在开机后清理掉（默认值已经改成 `/data/adb/abox`）；放 `/sdcard`（fuse）时
  chroot 需要的权限与设备节点不支持，abox 会直接拒绝并提示改用 `-s` 共享进去。

## 命令速查

```bash
abox check [-r <rootfs 目录>] [-j]    # 能不能跑、以什么方式跑（退出码即结论）
abox doctor [-r <rootfs 目录>] [-j]   # 逐项环境自检
abox rootfs <压缩包或目录> <解压路径> [--force]   # 解压出目录模式来源（纯 Go，无需 root/loop）
abox start -r <rootfs 目录> -n <别名> [--net] [-s <目录>] [--dns <IP,…>] [shell]
abox ps [-j] [-a]
abox status -n <别名> [-j]
abox -n <别名> enter | shell [会话号] | exec=<命令> [-j]
abox sessions -n <别名> [-j] [--kill <会话号>] [--force]   # 列会话 / 结束会话
abox stop -n <别名> [--force] [--keep] | abox stop all
abox version | abox --help | abox completion zsh
```

PRD 的老写法（`abox -n 别名 exec=命令`、`-net`、单横线长开关）与规范写法等价；
常见误写会被认出来并给出正确写法，而不是甩一句看不懂的错。

## 想自己编译 / 参与开发

日常使用不需要编译。构建、测试（单测 + 211 项端到端 + 设备端脚本）、装到设备（`make push` / `make install-device`）、
实现结构与内部角色、图标规范见 **[docs/DEVELOP.md](docs/DEVELOP.md)**；
变更记录见 **[LOG.md](LOG.md)**；原始需求见 **[prd.md](prd.md)**。
