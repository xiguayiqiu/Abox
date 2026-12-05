<p align="center">
  <img src="Abox-app/logo.svg" width="128" height="128" alt="abox 图标：盒子里的终端提示符">
</p>

# Abox

在已经拿到 Root 的 Android 手机上跑**标准 Linux 发行版**：Alpine、Debian、Ubuntu、Arch 都行。
单个静态二进制（约 6.6MB，无 cgo、无依赖），发行版 push 到设备就能启动；起来之后
任何外部程序都能 `exec` 进去拿输出——不用重刷 ROM，不用自编译内核，**不需要内核源码**。

## 为什么会有 abox

abox 是 **GYcore 的派生项目**。GYcore 渗透智能体在 Android 上需要 Linux 运行时，
当时能选的只有 DroidSpaces——而 DroidSpaces 依赖对内核做改造，对「拿不到内核源码的设备」
基本没法用：换一台原厂机型就得重新编译内核，更别提那些根本不放源码的机器。

所以 abox 换了个思路：**只做类 chroot，不改内核**。

- 发行版放在 ext4 磁盘里，或者直接放一个解包好的 rootfs 目录
- 只用 Android 已有的能力：`loop` + `mount` + `unshare` + `chroot`
- 不引入 init 系统，不装内核模块，不要求你能编译内核

结果是：**任何已 Root 的 Android 设备都能跑**，换机型不需要重新编译任何东西。
**当然本作者也有一个类项目**
- 那就是[LiteVM](https://github.com/xiguayiqiu/litevm) 详细信息请自行查看QWQ~~
## 你需要什么

| 条件 | 说明 |
| --- | --- |
| 已 Root 的 Android | Magisk / APatch / KernelSU 都行，能 `su` 就够 |
| arm64 或 armv7 | 老 32 位机器也支持；x86_64 需要自行交叉编译 |
| 内核支持 ext4 + loop | 原厂内核基本都带，`abox check` 会当场告诉你 |
| **不需要**内核源码 | 这是 abox 与 DroidSpaces 最大的区别 |

## 5 分钟跑起来

```bash
# 1) 装上 abox（三选一）
make push              # 开发机上：按设备 ABI 推二进制，rename 覆盖 + md5 校验
make module-install    # 想要系统级 PATH：刷成 Magisk 模块，之后 abox 就是 /system/bin/abox
#    或者把 dist/abox-android-arm64 推到你喜欢的位置，chmod 755

# 2) 准备发行版（两条路任选）
# A. 做成 ext4 磁盘（PC 上就能做，不需要 root）
# 下载系统rootfs
curl -LO https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/aarch64/alpine-minirootfs-3.20.3-aarch64.tar.gz
# 创建ext4虚拟磁盘（稀疏文件）
abox img create alpine 800M -o ~/
# 格式化ext4虚拟磁盘
abox mkfs alpine.ext4
# 将Rootfs文件系统注入到虚拟磁盘
abox img rootfs alpine-minirootfs-3.20.3-aarch64.tar.gz ~/alpine.ext4 -o .
# 可选（将制作好的虚拟磁盘推送到Android设备上）
adb push ~/alpine.ext4 /data/local/tmp/

# B. 直接用一个解包好的目录（不占 loop 设备；原厂机型 loop 被 APEX 占满时也能跑）
tar -xpf alpine-minirootfs-3.20.3-aarch64.tar.gz -C /data/local/tmp/alpine-rootfs

# 3) 在设备上启动（su 之后执行）
abox start /data/local/tmp/alpine.ext4 -n alpine -net
# 或：
abox start -r /data/local/tmp/alpine-rootfs -n alpine -net

# 4) 用起来
abox -n alpine enter            # 直接进发行版的 shell 提示符
abox -n alpine exec=uname -a    # 执行一条命令拿输出
abox -n alpine shell 1          # 开第 1 个会话，断开后随时接回并回放历史
abox stop -n alpine             # 停止并回收（挂载、loop、登记一起清）
```

不确定这台机器能不能跑，先问一句：

```bash
abox check          # 只看结论：能不能跑、以什么方式跑、下一步做什么（退出码就是答案）
abox doctor         # 要看细节：root/SELinux、命名空间、loop、DNS 上游、实例残留
```

## 日常怎么用

### 启动与来源

```bash
abox start <磁盘或目录> -n <别名> [--net] [-s <android目录>] [--dns 223.5.5.5]
abox start -i alpine.ext4 -n alpine        # 显式指定 ext4 磁盘
abox start -r alpine-rootfs -n alpine      # 显式指定 rootfs 目录（不需要 loop 设备）
abox start alpine.ext4 -n alpine -s /sdcard/Download   # 共享 Android 目录到容器同路径
abox start alpine.ext4 -n alpine -s /data/x:/mnt/x     # 共享并改容器内路径
```

- 第 1 个位置参数是目录时等价于 `-r`，是 `.ext4` 时等价于 `-i`，三种写法都行。
- 别名是实例的唯一标识，之后所有命令都靠它找到这个容器。
- 同一块磁盘 / 同一个目录同一时刻只能被一个实例使用。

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
{"abox_version":"0.2.0","code":7,"duration_ms":8,"message":"退出码 7","ok":false,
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
abox umount -n alpine        # 只卸载挂载并释放 loop（守护进程已经死了时的手工兜底）
```

### 制作发行版磁盘

```bash
abox img create <名称> <大小> [-o 输出路径] [--mkfs] [--force]   # 名称不带后缀自动补 .ext4；最小 50MB
abox img mkfs <磁盘> [--label 卷标]
abox img rootfs <rootfs目录或压缩包> <磁盘> [-o 输出路径] [--reformat]
abox img resize <磁盘> <新大小>          # 只增不减
abox img info <磁盘> [...]
```

支持 `.tar` / `.tar.gz` / `.tgz` / `.tar.xz` / `.tar.zst` 和裸目录。
磁盘里已经有内容时会拒绝并提示加 `--reformat`，避免误覆盖装好软件的发行版。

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
| 磁盘模式起不来，提示没有空闲 loop | 原厂系统用 loop 挂 APEX，`loop0-loopN` 被占满 | 改用目录模式：`abox start -r <rootfs 目录> -n <别名> --net`，它不需要 loop |
| `启动容器会话进程失败: … invalid argument` | 内核没编某个命名空间，最常见是 `CONFIG_IPC_NS` | 新版本会自动探测并退让（只少掉对应隔离）；`abox doctor` 的「命名空间」四行会直接说明 |
| `启动容器会话进程失败: … operation not permitted` | 没进 root 域（SELinux Enforcing 下 `shell` 域不允许 unshare） | 用 `su` 之后再执行；必要时在 Magisk/APatch/KernelSU 里放行 |
| `cp`/`adb push` 覆盖二进制报 `Text file busy` | 有实例正在执行它 | 先 `abox stop all`；`make push` 走「临时文件 + rename + md5 校验」，不会碰到这个 |
| 升级了二进制但行为没变 | 常驻的 `__daemon` / `__holder` 还是旧进程 | `abox stop -n <别名>` 后重新启动实例 |
| 崩溃 / 断电后 `ps` 里出现「残留」条目 | 挂载或 loop 还占着系统资源 | `abox stop all` 或 `abox umount`（`umount` 只摘存储侧，不结束会话） |
| 换一台设备不确定能不能用 | 内核配置差异很大 | 先 `abox check`（结论），再 `abox doctor`（细节） |

## 能力边界（诚实版）

- **不隔离 PID**：容器里 `ps` 能看到宿主进程，`/proc/1` 是 Android 的 init。
  `unshare(CLONE_NEWPID)` 之后进程处于「待激活」的 PID 命名空间，Go 运行时创建线程会直接
  `EINVAL`；PRD 的定位就是共享内核的类 chroot，所以不做。需要真隔离请换方案。
- **容器内就是 root**：没做 uid 映射（`CLONE_NEWUSER` 在很多 Android 内核上被禁）。
  别把不受信任的东西跑在里面。
- **网络隔离已移除**：见上面「网络」一节的原因。要上网就用 `--net`。
- **不支持缩容**：`resize2fs` 缩 ext4 需要 loop 挂载 + `e2fsck -f`，请手工做。
- **状态目录要落在真实存储**：放 `tmpfs` 时 loop 会报 `ENOTBLK`；放 `/sdcard`（fuse）时
  chroot 需要的权限与设备节点不支持，abox 会直接拒绝并提示改用 `-s` 共享进去。

## 命令速查

```bash
abox check [-i <磁盘或目录>] [-j]     # 能不能跑、以什么方式跑（退出码即结论）
abox doctor [-i <磁盘或目录>] [-j]    # 逐项环境自检
abox img create|mkfs|rootfs|resize|info
abox start <磁盘或 -r 目录> -n <别名> [--net] [-s <目录>] [--dns <IP,…>] [shell]
abox ps [-j] [-a]
abox status -n <别名> [-j]
abox -n <别名> enter | shell [会话号] | exec=<命令> [-j]
abox stop -n <别名> [--force] [--keep] | abox stop all
abox umount [-n <别名>] [--force] [-j]
abox version | abox --help | abox completion zsh
```

PRD 的老写法（`abox -n 别名 exec=命令`、`-net`、单横线长开关）与规范写法等价；
常见误写会被认出来并给出正确写法，而不是甩一句看不懂的错。

## 想自己编译 / 参与开发

日常使用不需要编译。构建、测试（单测 + 210 项端到端 + 设备端脚本）、Magisk 模块打包、
实现结构与内部角色、图标规范见 **[docs/DEVELOP.md](docs/DEVELOP.md)**；
变更记录见 **[LOG.md](LOG.md)**；原始需求见 **[prd.md](prd.md)**。
