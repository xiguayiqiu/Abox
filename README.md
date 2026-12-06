<p align="center">
  <img src="Abox-app/logo.png" width="128" height="128" alt="abox 图标：盒子里的终端提示符">
</p>

# Abox

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/%E5%8D%8F%E8%AE%AE-GPL--3.0-blue" alt="开源协议 GPL-3.0"></a>
  <img src="https://img.shields.io/badge/%E7%89%88%E6%9C%AC-v0.2--beta-2ea44f" alt="版本 v0.2-beta">
  <a href="https://go.dev"><img src="https://img.shields.io/badge/%E8%AF%AD%E8%A8%80-Go%201.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27"></a>
  <img src="https://img.shields.io/badge/%E5%BD%A2%E6%80%81-%E5%8D%95%E4%B8%AA%E9%9D%99%E6%80%81%E4%BA%8C%E8%BF%9B%E5%88%B6%20%C2%B7%20%E6%97%A0%20cgo-6b7280" alt="单个静态二进制，CGO_ENABLED=0">
  <img src="https://img.shields.io/badge/%E8%BF%90%E8%A1%8C%E4%BA%8E-Android%20(%E5%B7%B2%20Root)%20%C2%B7%20Linux-8bc34a" alt="运行于已 Root 的 Android 与 Linux 桌面">
</p>
<p align="center">
  <a href="https://github.com/spf13/cobra"><img src="https://img.shields.io/badge/CLI-Cobra-ddeeff" alt="spf13/cobra"></a>
  <a href="https://pkg.go.dev/golang.org/x/sys"><img src="https://img.shields.io/badge/%E7%B3%BB%E7%BB%9F%E8%B0%83%E7%94%A8-x%2Fsys-00ADD8" alt="golang.org/x/sys、x/term"></a>
  <a href="https://github.com/tytso/e2fsprogs"><img src="https://img.shields.io/badge/ext4-e2fsprogs%201.47.4%20(%E5%86%85%E7%BD%AE%E9%9D%99%E6%80%81)-f57c00" alt="内置静态编译的 e2fsprogs 1.47.4"></a>
  <a href="https://github.com/topjohnwu/Magisk"><img src="https://img.shields.io/badge/root%20%E6%96%B9%E6%A1%88-Magisk%20%C2%B7%20APatch%20%C2%B7%20KernelSU-00b4d8" alt="三种 root 方案与 Magisk 模块"></a>
  <a href="https://github.com/wailsapp/wails"><img src="https://img.shields.io/badge/Abox%20App-Wails%20v3-06b6d4" alt="Abox App 基于 Wails v3"></a>
  <a href="https://vuejs.org"><img src="https://img.shields.io/badge/%E5%89%8D%E7%AB%AF-Vue%203%20%C2%B7%20TypeScript-42b883" alt="Vue 3 + TypeScript"></a>
</p>

**徽章说明**：语言/运行时 = Go 1.27（`CGO_ENABLED=0` 编出的单个静态二进制，push 到设备即可用）；
内核侧只用现成能力 —— `loop` + `mount` + `unshare` + `chroot` + bind mount，不改内核、不装内核模块；
磁盘工具链是把 e2fsprogs 用 NDK 交叉编译成静态二进制后 `go:embed` 打进本体；
伴侣 App（`Abox-app/`）是 Wails v3 + Vue 3 + TypeScript 的 Android 应用。
没有放 CI / 覆盖率徽章：仓库暂未配置 CI，验证靠 `make test`、`sudo make e2e`（210 项端到端）
与 `scripts/device-check.sh`（设备端逐项自检）。

在已经拿到 Root 的 Android 手机上跑**标准 Linux 发行版**：Alpine、Debian、Ubuntu、Arch 都行。
单个静态二进制（约 13MB，无 cgo；e2fsprogs 已内置，不依赖设备上的任何工具），
发行版 push 到设备就能启动；起来之后任何外部程序都能 `exec` 进去拿输出——不用重刷 ROM，不用自编译内核，**不需要内核源码**。

## 为什么会有 abox

abox 是 **GYcore 的派生项目**。GYcore 渗透智能体在 Android 上需要 Linux 运行时，
当时能选的只有 DroidSpaces——而 DroidSpaces 依赖对内核做改造，对「拿不到内核源码的设备」
基本没法用：换一台原厂机型就得重新编译内核，更别提那些根本不放源码的机器。

所以 abox 换了个思路：**只做类 chroot，不改内核**。

- 发行版放一个解包好的 rootfs 目录（推荐），或者放在 ext4 磁盘里（依赖 `loop`，见[img 磁盘模式可能在正式版取消](#img-磁盘模式可能在正式版取消)）
- 只用 Android 已有的能力：`loop` + `mount` + `unshare` + `chroot`
  loop 被系统占满时走 `/dev/loop-control` 扩容 + 失效绑定回收，不要求机器留有空余 loop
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
| 一点持久存储 | 状态目录与磁盘默认放 `/data/adb/abox`；`/data/local/tmp` 会被开机清理，不适合放东西 |
| **不需要**内核源码 | 这是 abox 与 DroidSpaces 最大的区别 |

## 5 分钟跑起来

```bash
# 1) 装上 abox（三选一，都落在重启保留的位置）
make push              # 开发机上：按设备 ABI 推到 /data/adb/abox/bin/abox（rename 覆盖 + md5 校验）
make module-install    # 想要系统级 PATH：刷成 Magisk 模块，之后 abox 就是 /system/bin/abox
#    或者把 dist/abox-android-arm64 推到你喜欢的位置，chmod 755
#    注意：/data/local/tmp 在 Android 11+ 会被开机清理，别把二进制或磁盘只留在那儿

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
# 可选（将制作好的虚拟磁盘推送到 Android 设备：先中转，再挪到持久目录）
adb push ~/alpine.ext4 /data/local/tmp/
adb shell su -c 'mkdir -p /data/adb/abox && mv /data/local/tmp/alpine.ext4 /data/adb/abox/'

# B. 直接用一个解包好的目录（不占 loop 设备；原厂机型 loop 被 APEX 占满时也能跑）
adb shell su -c 'mkdir -p /data/adb/abox/alpine-rootfs && tar -xpf /data/local/tmp/alpine-minirootfs-3.20.3-aarch64.tar.gz -C /data/adb/abox/alpine-rootfs'

# 3) 在设备上启动（su 之后执行）
abox start /data/adb/abox/alpine.ext4 -n alpine -net
# 或：
abox start -r /data/adb/abox/alpine-rootfs -n alpine -net

# 4) 用起来
abox -n alpine enter            # 直接进发行版的 shell 提示符
abox -n alpine exec=uname -a    # 执行一条命令拿输出
abox -n alpine shell 1          # 开第 1 个会话，断开后随时接回并回放历史
abox stop -n alpine             # 停止并回收（挂载、loop、登记一起清）
```

不确定这台机器能不能跑，先问一句（终端下 `check`/`doctor` 按级别着色，管道与 `-j` 输出始终是纯文本，`ABOX_COLOR=0` 可强制关闭）：

```bash
abox check          # 只看结论：能不能跑、以什么方式跑、下一步做什么（退出码就是答案）
abox doctor         # 要看细节：root/SELinux、命名空间、loop、DNS 上游、实例残留
```
**注意：磁盘挂载需要检查loop设备是否可用，为了通用性建议使用目录模式**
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
{"abox_version":"v0.2-beta","code":7,"duration_ms":8,"message":"退出码 7","ok":false,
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

磁盘是**稀疏文件**：`img create alpine 4G` 建完实占 0，`img mkfs` 也不会把它写满
（ext4 的 inode 表与日志走 lazy init），只有真正装进去的东西才占 `/data` 的空间。
`img info` 会把「逻辑大小 / 文件实占 / ext4 记账的已用」三个数字分开写清楚——
第三个数字空盘也能显示 100M+，那是元数据记账，不是磁盘被占了。
注意 `/sdcard` 这类 fuse 文件系统不支持空洞，放那儿会立刻占满标称大小（`img create` 会当场提醒）。

> 磁盘（`img`）是兼容路径，可能在正式版取消，理由见
> [img 磁盘模式可能在正式版取消](#img-磁盘模式可能在正式版取消)。

这套命令需要的 e2fsprogs（`mke2fs -d` / `e2fsck` / `resize2fs` / `debugfs` / `dumpe2fs`）
**随 abox 自带**：Android 构建把静态编译好的工具打进二进制，第一次用到时解包到
`$ABOX_HOME/e2fs`。设备上不用 `apt install`、不用 toolbox 里那个不支持 `-d` 的 busybox
`mke2fs`，刷完模块或 push 完二进制就能做盘。PC 上构建的 abox 用发行版装的 e2fsprogs。
`abox doctor` 会告诉你现在用的是哪一份。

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
| 磁盘模式起不来，提示没有空闲 loop | 原厂系统用 loop 挂 APEX，`loop0-loopN` 被占满 | abox 会自己按 loop-control 扩容并回收失效绑定；真的腾不出来时改用目录模式：`abox start -r <rootfs 目录> -n <别名> --net`，它不需要 loop |
| `启动容器会话进程失败: … invalid argument` | 内核没编某个命名空间，最常见是 `CONFIG_IPC_NS` | 新版本会自动探测并退让（只少掉对应隔离）；`abox doctor` 的「命名空间」四行会直接说明 |
| `启动容器会话进程失败: … operation not permitted` | 没进 root 域（SELinux Enforcing 下 `shell` 域不允许 unshare） | 用 `su` 之后再执行；必要时在 Magisk/APatch/KernelSU 里放行 |
| `cp`/`adb push` 覆盖二进制报 `Text file busy` | 有实例正在执行它 | 先 `abox stop all`；`make push` 走「临时文件 + rename + md5 校验」，不会碰到这个 |
| 升级了二进制但行为没变 | 常驻的 `__daemon` / `__holder` 还是旧进程 | `abox stop -n <别名>` 后重新启动实例 |
| `mount -t ext4 /dev/block/loopN …: input/output error` | 这台 ROM 的内核不给 **userspace 新建的 loop** 出数据（开机时系统自己绑的 loop 读得动；绑哪个文件、放哪个文件系统都一样）。`abox check` 会直接判成「loop 能用但读写 I/O error」 | 磁盘方式在这类机器上无解，改用目录模式：`abox start -r <rootfs 目录> -n <别名> --net`；原因与实测见[磁盘模式的实测与取舍](#磁盘模式的实测与取舍) |
| 崩溃 / 断电后 `ps` 里出现「残留」条目 | 挂载或 loop 还占着系统资源 | `abox stop all` 或 `abox umount`（`umount` 只摘存储侧，不结束会话） |
| 换一台设备不确定能不能用 | 内核配置差异很大 | 先 `abox check`（结论），再 `abox doctor`（细节） |

## 磁盘模式的实测与取舍

`abox img` + ext4 磁盘依赖 `loop` 块设备。为了在原厂机型上把它跑稳，代码里已经做了：

| 手段 | 解决什么 |
| --- | --- |
| `LOOP_CTL_GET_FREE` 要空闲号 | 不扫 128 个节点，也不会选中 devtmpfs 残留的假设备 |
| `LOOP_CTL_ADD` + `LOOP_CTL_GET_MAX` 扩容 | APEX 把 loop 占满时（`max_loop=0` 的动态内核）自己加序号 |
| 失效绑定回收（先 `LOOP_CLR_FD` 再复用序号） | 崩溃/断电/镜像改名留下的僵尸绑定 —— 在固定 `max_loop` 的内核上等于永久废掉的槽位 |
| 设备号从 `/sys/class/block/loopN/dev` 读，并与 devtmpfs 抢建节点时兜底 | mknod 用错次设备号导致的 `ENXIO`、`file exists` |
| **绑定成功后立刻读一次** | 内核不出数据时不再甩「可能没有 ext4 或 loop 模块」，而是给准确结论和出路 |
| 不用 `LO_FLAGS_AUTOCLEAR`，改显式解绑 + 重试 | 正在释放的设备被 `GET_FREE` 立刻发回，下一次 `LOOP_CONFIGURE` 就 `EBUSY` |
| 静态 e2fsprogs 用 go:embed 打进二进制 | stock Android 没有 `mke2fs`，busybox 版不支持 `-d` 目录播种 |

### 试过但没有实现的两条路

- **`FS_IOC_ADD_ENCRYPTION_KEY` 注入 fscrypt 密钥**。设想是「loop 读不出数据 = 内核线程拿不到密钥」，
  于是手动把密钥加进文件系统的 keyring 再挂。真机实测否掉了这个前提：出问题那台机器上，镜像文件
  **根本没有按文件加密策略**（`FS_IOC_GET_ENCRYPTION_POLICY(_EX)` 回 `ENOTTY`），
  `ro.crypto.metadata.enabled=true` 说明用的是 dm-default-key 元数据加密，
  `/proc/keys` 里 `.fscrypt` 密钥本来就在 keyring 里；而把镜像放到**与加密无关的 tmpfs** 上，
  loop 依然全部 `EIO`。也就是没有「缺失的密钥」可以补。再加上这条路要 abox 去取 `/data/misc/vold`
  下的密钥材料（实际被 keystore/weaver 包住，取不出来），把一个提取设备密钥的步骤固化进工具也不合适 ——
  **所以没做**。
- **overlayfs 叠加挂载**。overlay 不需要块设备，本可以做成「只读 base + 可写 diff」。实测
  `mount -t overlay` 从 userspace 一律 `EOPNOTSUPP`（同一台机器上 `tmpfs`、`ramfs`、`--bind` 都正常；
  系统自己在用的 18 个 overlay 全是 `init` 开机挂的只读叠加）。退一步说，即使能挂，`/data` 的 f2fs
  没开 `nfs_export`，交不出 overlay 需要的 file handle，会直接被判 `filesystem not supported`；
  而 overlay 叠加的本来就是目录，它挂不了 ext4 镜像文件 —— **所以没做**。
- 剩下的**可行性方向**只有 `CONFIG_DM_USER` 用户态块设备（这类内核里是开着的）：把 dm-user 协议
  （建表 + 处理 bio）实现一遍就能彻底绕开 loop，代价是几百行代码加一轮真机联调，且要先验证
  它没被同一套限制拦住（`/dev/mapper/control` 在这台机器上连节点都不存在）。目前没做。

完整实验数据在 [docs/DEVELOP.md](docs/DEVELOP.md) 的「loop 分配：loop-control 优先」一节。

## img 磁盘模式可能在正式版取消

**推荐的主路径是 rootfs 目录**：`abox start -r <目录>`。`img` 这一组子命令会保留一段时间，
但很可能在正式版前后废弃并移除，原因：

- 它依赖 `loop`，而原厂 ROM 正在收紧 userspace loop（见上一节）。这类机器上磁盘方式无解，
  目录模式只用 `bind` + `chroot`，实测都能跑。
- 为了能在设备上做盘，abox 必须自带约 6.9MB 静态 e2fsprogs，二进制从 6.6MB 涨到 13MB；
  目录模式不需要。
- 镜像不支持缩容（`resize2fs` 缩 ext4 要 loop 挂载 + `e2fsck -f`），容量规划比目录麻烦，写满时排查也更绕。
- 磁盘里的内容对宿主工具链不可见，出问题时不能像目录那样直接 `ls`/`cp`。

要迁移：在能用 loop 的机器上（PC 或正常机型）把磁盘挂起来 `cp -a` 到一个目录，之后
`abox start -r <那个目录> -n <别名>`；发行版官方 tar 包直接解出来也一样能用。
如果你有「必须用磁盘」的场景（需要 ext4 的元数据行为、要按盘隔离写入、或者要快照），
请开 issue 说明 —— 这类反馈会直接决定是否保留 `img`。

## 能力边界（诚实版）

- **不隔离 PID**：容器里 `ps` 能看到宿主进程，`/proc/1` 是 Android 的 init。
  `unshare(CLONE_NEWPID)` 之后进程处于「待激活」的 PID 命名空间，Go 运行时创建线程会直接
  `EINVAL`；PRD 的定位就是共享内核的类 chroot，所以不做。需要真隔离请换方案。
- **容器内就是 root**：没做 uid 映射（`CLONE_NEWUSER` 在很多 Android 内核上被禁）。
  别把不受信任的东西跑在里面。
- **网络隔离已移除**：见上面「网络」一节的原因。要上网就用 `--net`。
- **不支持缩容**：`resize2fs` 缩 ext4 需要 loop 挂载 + `e2fsck -f`，请手工做。
- **磁盘模式取决于机型对 loop 的宽容度**：部分原厂 ROM 会让 userspace 新建的 loop 全部 I/O 失败，
  这种机器只能用 rootfs 目录模式（`abox check` 会当场判定）。见[磁盘模式的实测与取舍](#磁盘模式的实测与取舍)。
- **状态目录要落在真实存储**：放 `tmpfs` 时 loop 会报 `ENOTBLK`；放 `/data/local/tmp` 时
  Android 11+ 会在开机后清理掉（默认值已经改成 `/data/adb/abox`）；放 `/sdcard`（fuse）时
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
