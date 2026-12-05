<p align="center">
  <img src="Abox-app/logo.svg" width="128" height="128" alt="abox 图标：盒子里的终端提示符">
</p>

# abox

> 在已经获取 Root 权限的 Android 设备上运行标准 Linux 发行版的类 chroot 方案。
>
> 单个静态二进制（约 4.8MB，无 cgo、无外部依赖），PC 上做好 ext4 发行版磁盘
> （或者直接 `-r` 指一个解包好的 rootfs 目录），
> push 到设备 `abox start`，起来之后可以从任何外部程序 `exec` 进容器拿输出。
>
> 也可以刷成 Magisk 模块，让 `abox` 出现在系统 PATH 里：`make module` →
> `dist/abox-module-v<版本>.zip`，详见 [Abox-module/README.md](Abox-module/README.md)。

## 和 PRD 的对应关系

| 目标 | 实现 |
| --- | --- |
| ~~网络空间隔离 + Net 技术做地址转换~~ | 已移除（`--net mode=nwic`）：实测 ROM 的 eBPF 会丢掉容器 netns 出来的包，做出来也用不了。现在只有「共享 Android 网络」和「只有 lo」两种 |
| ext4 虚拟磁盘管理（创建、扩容） | `abox img create` / `mkfs` / `resize`（稀疏文件 + `resize2fs`） |
| Ext4 磁盘 + Rootfs → 发行版磁盘 | `abox img rootfs`，走 `mke2fs -d`，不需要 loop、不需要 root |
| 基于共享内核的极简启动 | `mount/ext4` 或 `rootfs 目录` + `chroot` + `unshare(CLONE_NEWNS\|NEWNET\|NEWIPC\|NEWUTS)`，不引入 init 系统 |
| 启动后被外部程序调用并收发 shell 信息 | `abox -n <别名> exec=<命令> [-j]`，unix socket + 帧协议 |
| 直接进入已启动发行版的 Shell 提示符 | `abox -n <别名> enter` / `shell [会话号]`，支持分离后接回并回放历史 |

## 构建

```bash
make                    # 默认产物：Android arm64 → dist/abox-android-arm64
make android-arm32      # 老设备的 32 位 armv7 → dist/abox-android-arm
make host               # PC 本机二进制 → bin/abox，只用于 make test / make e2e
make test               # 单元测试（自动先编 host）
sudo make e2e           # 本机 root 端到端验证（210 项检查，含磁盘/网络/会话/回收/CLI 误写）
make push               # 按设备 ABI 选产物，rename 覆盖 + md5 校验，顺手打印 version
make dist               # arm64 + arm32 全部 Android 产物
make module             # Magisk 模块 zip：刷完 abox 进 /system/bin，系统可直接调用
make module-install     # 推到设备并 magisk --install-module（之后重启）
```

模块的组成、SELinux 说明与卸载方式见 [Abox-module/README.md](Abox-module/README.md)。

两个必须成立的前提，`make` 已经处理并在构建后校验 ELF 架构：

- **`CGO_ENABLED=0`**：带 cgo 的二进制在 `unshare` 出的命名空间里会
  `pthread_create: Invalid argument` 直接崩掉。
- **显式 `GOOS=linux GOARCH=arm64`**：漏掉就会悄悄编出本机 x86-64 二进制，
  推到设备上表现为 `cannot execute binary file`。所以 `make` 默认目标是 Android，
  本机二进制必须显式写 `make host`。

## 在设备上跑

```bash
# 1. PC 上制作发行版磁盘（也可以直接在设备上做）
curl -LO https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/aarch64/alpine-minirootfs-3.20.3-aarch64.tar.gz
abox img create alpine 800M -o ~/
abox img mkfs ~/alpine.ext4
abox img rootfs alpine-minirootfs-3.20.3-aarch64.tar.gz ~/alpine.ext4 -o .

# 2. 推二进制和磁盘到设备（make push 按 ABI 选产物、rename 覆盖并校验 md5）
make push
adb push ~/alpine.ext4 /data/local/tmp/

# 3. 进设备启动实例
adb shell
su
/data/local/tmp/abox/bin/abox start /data/local/tmp/alpine.ext4 -n alpine -net

# 4. 用起来的三种姿势
/data/local/tmp/abox/bin/abox -n alpine enter          # 直接进 shell 提示符
/data/local/tmp/abox/bin/abox -n alpine exec=uname -a  # 执行一条命令拿输出
/data/local/tmp/abox/bin/abox -n alpine shell 2        # 开第 2 个会话，随时接回
```

Debian/Ubuntu/Arch 的 rootfs 同理：下载官方 `*.tar.xz` 或 `rootfs.tar.gz` 直接喂给
`abox img rootfs`。

## 不想做磁盘？直接用一个 rootfs 目录

`-r` 让 abox 跳过 ext4 与 loop，直接 chroot 一个解包好的目录：

```bash
tar -xpf alpine-minirootfs-3.20.3-aarch64.tar.gz -C /data/local/tmp/alpine-rootfs
/data/local/tmp/abox/bin/abox start -r /data/local/tmp/alpine-rootfs -n alpine -net
```

第 1 个位置参数是目录时等价于 `-r`，是 `.ext4` 时等价于 `-i`，所以三种写法都行：

```bash
abox start /data/alpine.ext4 -n alpine        # 位置参数：磁盘
abox start /data/alpine-rootfs -n alpine      # 位置参数：目录
abox start -r /data/alpine-rootfs -n alpine   # 显式目录
abox start -i /data/alpine.ext4 -n alpine     # 显式磁盘
```

- 不需要 loop 设备，也不需要 `mke2fs`/`debugfs`：原厂系统把 loop 占满的机器、
  内核没有 ext4 的机器都能跑；`abox doctor` 在 loop 全满时也会建议改用它。
- 容器里的改动直接落在这个目录里（`instances/<别名>/` 下不再有 `rootfs/` 挂载点）。
- `/etc/resolv.conf` 之类是 bind 进来的，停止实例后目录恢复原状。
- 目录要放在真实存储（`/data/...`）上：`/sdcard` 是 fuse，不支持 chroot 需要的
  权限与设备节点，abox 会直接拒绝（把 sdcard 目录用 `-s` 共享进容器即可）。
- 同一个目录同一时刻只能有一个实例，和磁盘一样的规则。

### 启动磁盘前先分析 loop 设备

`abox start` 用 ext4 磁盘时，会**先**判断这台机器能不能拿到空闲 loop 设备：

- 有空闲 → 直接挑一个挂载启动。
- 现有设备全被占用，但内核允许动态新建（`max_loop=0`）→ 打印一句提示，用
  `LOOP_CTL_ADD` 申请新设备后启动。
- 一个都拿不到（原厂系统上 APEX 把 `loop0-loopN` 占满且不允许再加）→ **当场优雅退出**，
  不写实例、不拉守护进程，并给出可直接照抄的目录模式命令：

```
abox: 未发现可用 loop 设备：49 个全部被占用，内核也不允许再动态新建（占用举例：loop0=/apex/…）
  请改用 rootfs 文件夹方式启动，它完全不需要 loop 设备：
    abox start -r <rootfs 目录> -n <别名>
  目录就是发行版官方 tar 包解出来的那一层，例如
    tar -xpf alpine.tar.gz -C /data/local/tmp/alpine-rootfs
    abox start -r /data/local/tmp/alpine-rootfs -n alpine
  想继续用磁盘也可以先腾设备：abox ps 找出没在用的别名后 abox stop；系统镜像占用的
  loop 无法释放时只能走目录模式
```

守护进程侧（`LOOP_CONFIGURE` 报 `EBUSY` 这类“僵尸空闲”）用的是同一段提示文案；
`abox doctor` 会把三种情况分开报：空闲 N 个 / 全占但可动态新建（警告）/ 全占且固定池（不通过）。

## 命令参考

CLI 基于 [Cobra](https://github.com/spf13/cobra)：分组帮助、每个命令带示例、
`abox completion zsh|bash` 直接出补全脚本。PRD 的老写法（`abox -n 别名 exec=命令`、
单横线长开关）由 [internal/cli/compat.go](internal/cli/compat.go)
自动映射到规范形式，两种写法等价。

```bash
abox --help              # 按分组看命令
abox img --help          # 子命令分组
abox exec --help         # 单个命令的说明与示例
abox completion zsh > "${fpath[1]}/_abox"
```

常见误写会被认出来，而不是甩一句看不懂的错：

```
$ abox start -n alpine enter
abox: "enter" 是操作名，不是磁盘或 rootfs 目录。要进入已经启动的实例请写：abox -n alpine enter

$ abox -n alpine entert
abox: "entert" 不是已知操作；是不是想输入 enter？正确写法：abox -n alpine enter

$ abox alpine enter          # 别名写在前面，等价于 abox -n alpine enter
```

全局开关：`--home <目录>`（覆盖 `$ABOX_HOME`）、`-q/--quiet`（只输出结果）、
`-h/--help`、`-v/--version`。提示行只在交互式终端里出现，脚本与 `-j` 输出不受干扰。

### 环境自检

```bash
abox check                        # 只看结论：能不能跑、以什么方式跑（退出码即答案）
abox doctor                       # 逐项检查能不能跑
abox doctor -i alpine.ext4        # 连这块磁盘一起查
abox doctor -i alpine-rootfs/     # 连这个 rootfs 目录一起查
abox doctor -j                    # JSON，给外部程序
```

### 只看结论：`abox check`

`doctor` 给的是清单，`check` 给的是**决定**：现在能不能启动、能用哪种来源（ext4 磁盘 / rootfs 目录）、
能用哪些网络模式，以及不满足时下一步做什么。退出码 0 = 可以启动，1 = 起不来（阻塞项打在结论行里）。

```
$ abox check -i /data/local/tmp/alpine.ext4
abox 运行条件 v0.2.0（状态目录 /data/local/tmp/abox）
  [ OK ] root       uid=0，SELinux Enforcing，上下文 u:r:su:s0
  [ OK ] 命名空间   可用 mount/net/uts；不可用 ipc（缺少项 abox 会自动退让，只少掉对应隔离）
  [ OK ] 状态目录   /data/local/tmp/abox（f2fs，可写）
  [ OK ] loop 设备  0 个全部被占用，但内核允许动态新建
  [ OK ] ext4 支持  内核支持 ext4
  [ OK ] 网络模式   无网络（仅 lo）可用；共享 Android 网络可用

结论：可以运行。来源方式：ext4 / rootfs 目录；网络：无网络（仅 lo） / 共享 Android 网络
  照抄： abox start /data/local/tmp/alpine.ext4 -n <别名> -net
  逐项细节（SELinux、loop 清单、DNS、实例残留）请看 abox doctor
```

判定规则（也是它和 `doctor` 的分工）：

- **底线**：root + 挂载命名空间 + 状态目录可写。缺任何一项直接判「起不来」，其余项只作为参考。
- **loop / ext4 只挡住磁盘方式**：原厂系统把 loop 占满时结论会变成「来源方式：rootfs 目录」，
  照抄命令也自动改成 `-r <rootfs 目录>`。
- **没有网络命名空间时只剩共享模式**：无网络模式（只有 lo）需要一个 netns，建不出来就退不到「只有 lo」。
- **非 root 时不甩锅给内核**：`unshare` 在普通用户下一律被拒，此时结论写「先 su/sudo 再判断」，
  而不是「内核没编 CONFIG_NET_NS」。
- 指定 `-i` 时顺带判断那个来源：空盘、没灌 rootfs、空目录、`/sdcard`（fuse）都会只排除对应那一种方式。

检查项：**四个命名空间能不能单独建立**（mount/net/ipc/uts，用 fork 出的 `__nsprobe`
子进程实测）、root 与 SELinux 上下文、内核 ext4/loop 支持、空闲 loop 设备数与节点位置
（`/dev/block/loopN` 还是 `/dev/loopN`）、磁盘所在文件系统（tmpfs/fuse 会明确报错）、
`ABOX_HOME` 可写性与路径长度（unix socket 108 上限）、
DNS 上游发现、已登记实例与残留挂载、运行中实例的容器 resolv.conf 是否有效。

`启动容器会话进程失败` 就是命名空间被拒的表现（没 su 进 root 域、SELinux 策略、
或内核没编 `CONFIG_NET_NS/IPC_NS/UTS_NS`），abox 会把试过的组合、被拒的具体空间、
以及能照抄的下一步一起打出来；`abox doctor` 里对应的是「命名空间 mount/net/ipc/uts」那几行。

### 磁盘与 rootfs

```bash
abox img create <Ext4名称> <大小> [-o 输出路径] [--mkfs] [--force]
abox img mkfs <磁盘> [--label 卷标]
abox img resize <磁盘> <新大小>
abox img rootfs <rootfs目录或压缩包> <磁盘> [-o 输出路径] [--reformat]
abox img info <磁盘> [...]
```

- 名称不带后缀时自动补 `.ext4`；大小最小 50MB，支持 `50M` / `2G` / `1.5G` / 裸数字（按 MB）。
- `img rootfs` 的 `-o` 指向别处 → 先稀疏复制一份再在新文件上制作；写 `.` 或省略 → 原地制作。
- 磁盘里已经有内容时会拒绝并提示加 `--reformat`，避免误覆盖已装好软件的发行版。
- 支持 `.tar` / `.tar.gz` / `.tgz` / `.tar.xz` / `.tar.zst` 和裸目录。
- 设备节点、FIFO 会被跳过：容器里的 `/dev` 由 abox 启动时 bind 宿主 `/dev` 提供。

### DNS

Android 没有 `/etc/resolv.conf` 可继承，而 Alpine/Debian 的 rootfs 里那份通常是空的——
不补就是 `ping: bad address`。所以共享网络（`--net`）时 abox 会给容器补一份：

| 模式 | 容器里的 resolv.conf |
| --- | --- |
| `--net`（共享 Android 网络） | 写宿主可达的上游（默认路由网关 + 114/223.5.5.5…）；**发行版自己已经配了 nameserver 就不动它** |
| 省略 `--net`（只有 lo） | 不动（反正出不去） |

写出来的内容形如：

```
# 由 abox 生成：共享 Android 网络栈，直接用宿主侧可达的 DNS 上游
nameserver 192.168.2.1        # 默认路由网关：路由器一般兼做 DNS，且一定可达
nameserver 114.114.114.114    # 公共兜底第一位
nameserver 223.5.5.5
options timeout:2 attempts:1 rotate
```

上游发现顺序：`--dns` > `ABOX_DNS` > 默认路由网关 > 公共 DNS
（`114.114.114.114`、`223.5.5.5`、`8.8.8.8`、`1.1.1.1`）> 宿主 `/etc/resolv.conf` >
Android `net.dns1/2`。要点：

- 114 排在 8.8.8.8 前面：国内网络里直连 8.8.8.8/1.1.1.1 的 UDP/53 经常被打掉，
  排前面等于每次解析先撞几秒超时。
- glibc 只认前 3 条 `nameserver`，所以最多写 3 条。
- 容器与宿主同一个网络栈，所以宿主的回环 DNS（systemd-resolved 的 `127.0.0.53`）照样能用，
  不做过滤。
- 想固定就 `abox start ... --dns 114.114.114.114,223.5.5.5`（会存进 meta.json），
  或 `export ABOX_DNS=...`；非法值（域名、错 IP）直接拒绝。
- 容器里 `ping <域名>` 报 `bad address` 时先 `abox doctor`：它会检查每个运行中实例的
  `instances/<别名>/resolv.conf` 里有没有拼写正确的 `nameserver` 行。
  升级过 abox 二进制但没重启实例的话，resolv.conf 还是旧进程生成的那一份。
- 宿主侧 DNS 中继（`10.99.<i>.1`）随网络隔离一起移除了；容器直接用自己的上游。

### 实例生命周期与登记清理

```bash
abox start <rootfs.ext4 或 rootfs 目录> -n <别名> [-i 磁盘 | -r 目录] [--net] \
    [-s <android目录>] [--dns 114.114.114.114] [shell]
abox ps [-j] [-a]
abox status -n <别名> [-j]        # 也支持 abox status <别名>
abox stop -n <别名> [--force] [--keep]
abox stop all                     # 一次停掉所有还在运行/残留的别名
abox umount [-n <别名>] [--force] [-j]
```

### stop 与 umount 的分工

| 命令 | 做什么 | 不做什么 |
| --- | --- | --- |
| `abox stop -n 别名` / `abox stop all` | 让守护进程正常收尾：结束会话、卸载挂载、释放 loop、清除登记 | 不删磁盘与 rootfs 目录 |
| `abox umount [-n 别名]` | 只卸载挂载点 + 解绑 loop 设备，不结束角色进程、不清登记 | 什么都不删（磁盘、目录、meta 都留着） |
| `abox umount --force` | 运行中的实例也强拆；顺手卸载 `instances/` 下没有归属的挂载 | 不删任何东西 |

`umount` 是给「守护进程被 kill -9、断电、或者状态卡住，磁盘还挂在系统上」这种情况准备的：
`abox ps` 看不见任何东西在跑，但 `losetup -a` 里那块盘还绑着、`mountinfo` 里还有
`instances/<别名>/rootfs`。不带 `-n` 就检查所有已登记别名，并额外报告两类残留：

```
  卸载 checkb       挂载 6 个，loop 1 个
               释放：/dev/block/loop12
               清场：2 个残留进程
  跳过 alpine       实例正在运行（daemon=16312 holder=16425）
  额外占用：/dev/block/loop31 = /data/local/tmp/old.ext4（不属于任何别名；确认没用再 losetup -d /dev/block/loop31）
```

安全约定：

- 默认**不碰正在运行的实例**（会打断你的 `exec`/`shell`），要强拆得写 `--force`。
- 卸载前需要清场时，只杀能证明属于该别名的进程：命令行里带着 `__daemon/__holder --name <别名>`，
  或者 `/proc/<pid>/root` 正好指向这个实例的 rootfs。**namespace id 会被内核复用**，
  单按 id 杀进程会打到别的正在运行的实例上（0.2.0 之前踩过，现已修）。
- 一块磁盘/目录被另一个运行中的别名引用时不动它，只提示先处理那个别名。
- `instances/` 下的挂载点是 abox 自己的目录布局，可以安全卸载；
  路径在别处的 loop 绑定可能是用户手工 `losetup` 的，只报告不动手。

网络模式（`--net` 与 PRD 的 `-net` 等价）：

| 写法 | 效果 | 容器里 `ip addr` 看到 |
| --- | --- | --- |
| 省略 `--net` | 无网络：独立 netns，只有回环 | `lo` |
| `--net` | 共享 Android 网络栈，不新建 netns，最省事 | 宿主的全部网卡（wlan0、rmnet_*…） |
| `--net mode=nwic` | **已移除**：老写法会被明确拒绝并说明原因 | — |

- 网络隔离（veth + NAT + DNS 中继）已在 0.2.0 移除：实测的 ColorOS/OxygenOS 设备在 eBPF 层
  只承认应用 socket 的流量，容器 netns 出来的包连本机投递都被丢（宿主连自己的 `10.99.0.2`
  都 ping 不通），做出来也用不了。现在 abox 完全不碰转发：不建 veth、不下发 iptables/nft
  规则、不改 `ip_forward`。
- 无网络模式（省略 `--net`）除了 `lo`，`ip addr` 还会列出 `tunl0`、`gre0`、`gretap0`、
  `erspan0`、`ip_vti0`、`ip6_vti0`、`sit0`、`ip6tnl0`、`ip6gre0` 一批 `state DOWN`
  的设备。那是内核给**每个**网络空间预置的隧道兜底设备（`ip netns add` 出来的裸空间、
  Docker 容器里也一样有），不是宿主网卡漏进来；5.4 内核上它们不允许删除，
  没有地址也不会转发任何东西。内核较新（懒实例化）时才会只剩 `lo`。

- `abox stop` 成功后默认**清除该别名的登记**（`instances/<别名>/` 整个目录），
  所以 `abox ps` 立刻干净，也不会留下「已停止但还挂着」的噪音。要保留 meta.json 与
  `daemon.log`/`holder.log` 用于排查就加 `--keep`，之后 `abox ps -a` 能看到；
  对已经停止的别名再执行一次 `abox stop` 就是清除登记。
    还有挂载没卸载、或实例锁被活着的进程持有时故意不删（删了就没人知道这块盘挂在哪儿），
    并把原因打印出来。
- `-s` 可重复；`-s /sdcard` 挂到容器同路径，`-s /data/x:/mnt/x` 可以改容器内路径。
- 结尾的位置参数是容器内用的 shell（`bash` / `zsh` / `/bin/bash`），默认自动探测。

### 进入实例

```bash
abox -n <别名> exec=<命令> [-j]        # 执行命令，透传退出码
abox -n <别名> enter                  # 进入 Shell 提示符（会话 0）
abox -n <别名> shell [会话号]          # 建立或接回交互会话，默认 1
```

- `exec=ls -la` 后面的 token 会一起当作命令参数；含管道/重定向时整条交给 `/bin/sh -c`。
- `enter` / `shell` 的会话在客户端断开后继续存活，重新执行同一条命令会接回去并回放最近
  256KB 输出；会话号相同即同一个会话。
- `-j` 给网站 / App 做适配接口：

```json
{"abox_version":"0.2.0","code":7,"duration_ms":8,"message":"退出码 7","ok":false,
 "session":"exec-2","stderr":"err\n","stdout":"out\n"}
```

## 目录布局

```
$ABOX_HOME/                     # Android 默认 /data/local/tmp/abox，PC 默认 ~/.abox
  instances/<别名>/
    meta.json                   # 实例元数据（镜像、网络、pid、状态、上次失败原因）
    lock                        # 排他锁：同一别名只允许一个守护进程
    rootfs/                     # ext4 镜像的挂载点（chroot 根）
    ctl.sock                    # 守护进程：status / sessions / stop
    session.sock                # 容器会话进程：exec / shell / kill
    daemon.log  holder.log      # 两个常驻角色的日志
    resolv.conf                 # 共享网络模式下生成，bind 进容器 /etc
```

优先级 `ABOX_HOME` > `/data/local/tmp/abox`（识别到 Android）> `~/.abox`。
**状态目录必须落在真实存储上**：放在 `tmpfs`（比如某些机型的 `/tmp`）时 loop 设备会报
`ENOTBLK`，abox 会直接提示换路径。

用 `-r <rootfs 目录>` 启动时不建 `rootfs/` 挂载点，容器根就是那个目录本身，
其余文件（meta.json、两个 socket、日志、resolv.conf）还是放在 `instances/<别名>/` 下。

## 实现结构

单二进制靠隐藏子命令分角色，父子进程用 unix socket + 长度前缀帧通信：

```
cmd/abox/main.go            入口，只做 os.Exit(cli.Run(...))
internal/cli/               命令分发、参数解析（-net / exec=cmd 这类写法）、客户端 attach
  root.go                   Cobra 命令树、分组帮助、版本、退出码传递
  compat.go                 PRD 老写法 -> 规范子命令的映射层（含单横线长开关）
  doctor.go                 abox doctor 环境自检（含命名空间探测）
  umount.go                 abox umount 命令（stop all 在 lifecycle.go 里）
internal/img/               ext4 磁盘创建/格式化/扩容、rootfs 解包与 mke2fs -d 灌盘
internal/inst/              实例状态：目录布局、meta.json、排他锁、别名与共享目录校验
internal/loopdev/           LOOP_CTL_GET_FREE / LOOP_CONFIGURE / 节点自愈 / 残留绑定回收
internal/mnt/               mount/bind/卸载子树、mountinfo 解析
internal/ptyx/              TIOCGPTN/TIOCSPTLCK 开伪终端、窗口尺寸
internal/netcfg/            DNS 上游发现 + 容器 resolv.conf + 无网络模式的 lo 编排
internal/wire/              帧协议（req/event/stdin/stdout/stderr/winch）
internal/daemon/
  supervisor.go             __daemon：挂 ext4（或直接用目录）→ 拉 __holder → 编排网络 → 生命周期 → 回收
  umount.go                 只卸载挂载与解绑 loop：残留归属判定、stray 扫描、安全清场
  holder.go                 __holder：unshare 后的容器命名空间里准备文件系统并常驻
  session.go                会话：pty/管道、输出缓冲与回放、多客户端广播
  nsprobe.go                命名空间阶梯与诊断：unshare 被拒时逐项探测 + 可照抄的出路
                            （隐藏角色 __nsprobe 由 doctor 与 holder 启动失败两处复用）
  entry.go                  __entry：setsid + TIOCSCTTY + chroot + 按容器内 PATH 解析命令
  reaper.go                 SIGCHLD 批量回收，避免僵尸与状态竞争
```

一个实例的两个常驻进程分工明确：

- `__daemon` 留在宿主命名空间，持有 ext4 挂载、loop 设备与实例锁；
  它退出时负责把这一切擦干净。
- `__holder` 在 `unshare` 出来的 mount/net/ipc/uts 命名空间里常驻，把 `/dev`（bind 宿主）、
  `devpts`、`proc`、`sysfs`、`tmpfs(/tmp,/run,/dev/shm)` 和用户指定的共享目录挂好，
  再为每个请求 fork 出 `__entry` 子进程去 chroot 执行真正的命令。

## 已知限制

- **不做 PID namespace 隔离**：`unshare(CLONE_NEWPID)` 之后进程处于“待激活”的 PID 命名空间，
  Go 运行时创建线程会直接 `EINVAL`。PRD 的定位是共享内核的类 chroot 方案，因此容器内 `ps`
  能看到宿主进程，`/proc/1` 是 Android 的 init。需要真隔离时应该换成 `clone` 出非 Go 的 init。
- **容器进程共享 root 身份**：没有做 uid 映射（`CLONE_NEWUSER` 在很多 Android 内核上被禁），
  容器内即 root。别把不受信任的东西跑在里面。
- **网络隔离（`--net mode=nwic`）已移除**：一加 NE2210（5.10-android12）上实测
  iptables/nft 规则、veth 地址、宿主侧 DNS 中继全都正常，但**宿主连自己那个 `10.99.0.2`
  都 ping 不通**——ROM 的 eBPF 只承认应用 socket 的流量，veth 上的包在规则之外就被丢。
  这不是 abox 能改的事情，与其留一个「配置正确但一定不通」的模式，不如整条链路删掉：
  现在不建 veth、不下发 MASQUERADE、不改 `ip_forward`、没有 DNS 中继。
  老写法（`-net mode=nwic`）会被明确拒绝并说明原因与替代命令。
- 内核需要 `ext4`、`loop`、`overlay` 不要求；网络侧不再需要任何防火墙工具。
- **升级前启动的隔离网络实例不会没人管**：`Meta` 里的 `host_veth`/`subnet`/`net_index` 字段
  已随功能删除，但 `abox stop` 会把这些旧字段当遗留信息读出来，删掉还在的 `abx-h*` 网卡与
  `abox<i>` 链（iptables 与 nft 都试），并在输出里说明清理了什么。守护进程还活着时由它自己
  收尾（旧代码），守护进程已经死了（kill -9、断电、重启）就走这条兜底。
- 升级 `abox` 二进制后要重启实例：常驻的 `__daemon` / `__holder` 仍是旧进程。
- 缩容不在范围内：`resize2fs` 缩 ext4 需要 loop 挂载 + `e2fsck -f`，请手动做。
- **容器里的网卡列表不会恰好一张**：无网络模式除 `lo` 还有内核给每个 netns 预置的
  隧道设备（全部 `state DOWN`，5.4 内核不允许删除），共享模式则直接看到宿主全部网卡。
  这是 netns 与「共享网络栈」的固有行为；细节见上面的网络模式表。
- **部分 ROM 会拦掉容器转发的 TCP/UDP**：见下面的「Android 实测记录」。
  容器出不了网时，先看 `instances/<别名>/daemon.log` 与 `abox doctor` 的 DNS 上游一行。

## 换一台设备不确定能不能用

先跑 `abox doctor -i <磁盘>`。原厂未修改内核的设备上最常见的三类失败：

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| `分配 loop 设备失败: device or resource busy`，并提示「这块镜像已经挂在 …」 | 上一个实例还挂着它，或手工挂过 | `abox ps` 找到别名后 `abox stop`；或对该设备执行 losetup 解绑 |
| `启动容器会话进程失败: fork/exec ...: invalid argument` | 内核没编某个命名空间，最常见是 `CONFIG_IPC_NS`（实测的一加 NE2210 / 5.10-android12 就是这样） | 新版本会自动探测并退让（`mount+uts` 起容器，只少 IPC 隔离），`abox doctor` 的「命名空间 ipc」一行会直接说明 |
| 提示「没有空闲 loop 设备」 | 原厂系统用 loop 挂 APEX，`loop0-loopN` 被占满 | `abox start` 会当场退出并给出 `-r` 目录模式的完整命令，不会留下半个实例；`doctor` 能看出还剩几个 |
| `无权限操作 loop 设备`，或挂载成功但 chroot 里报错 | SELinux Enforcing 且仍在 `shell` 域 | 用 su 进 root 域（Magisk/APatch/KernelSU）再跑；doctor 会打印当前上下文 |
| `启动容器会话进程失败` + `unshare(...): operation not permitted` | 命名空间被拒：没进 root 域、SELinux 策略，或内核没编 `CONFIG_NET_NS/IPC_NS/UTS_NS` | abox 会列出试过的组合、逐项探测结果和可照抄的替代命令；只有 uts/ipc 被拒时会自动退让启动（`abox status` 的「退让」行标注），网络空间**不会**被偷偷降级 |

两台实测过的原厂机器可以作为对照（NE2210 缺 `CONFIG_IPC_NS`，见上面的表格）：一加 9 Pro 是 `max_loop=0`、69 个 loop 里 46 个已绑定、
20 个空闲；另一台 NE2210 是 `max_loop=0`、49 个里 48 个被 APEX 占用，只剩一个「僵尸空闲」
（sysfs 看着空、`LOOP_CONFIGURE` 却报 EBUSY），所以它需要走动态新建那条路；两台的
`unshare` 都正常（SELinux Enforcing，但已在 `su` 域）。

Termux 里用 abox 时，磁盘与 `ABOX_HOME` 都要放在真实存储（`/data/...`）上：
放在 tmpfs 或 sdcard/fuse 上时 loop 绑定会 `ENOTBLK`，doctor 会直接指出所在文件系统。

## Android 实测记录

在一加 9 Pro（LE2121，`Linux 5.4.254-qgki`，arm64-v8a，APatch/Magisk 提供 root，
SELinux **Enforcing**，有 `/dev/loop-control` 与 `/system/bin/iptables`，没有 `nft`）上：

```
adb shell su -c /data/local/tmp/device-check.sh
  通过 118 项，失败 0 项，环境受限跳过 2 项
```

- 磁盘制作、启动、`exec`（两种写法）/ `-j` / `enter` / `shell` 复用、共享目录读写穿透、
  双实例并存与单镜像互斥、holder 被强杀后的残留回收、停止后挂载与 loop 与登记目录的回收、
  `doctor`/`check` 自检、`-r` rootfs 目录模式、`umount`/`stop all`、`mode=nwic` 被明确拒绝：全部通过。
- 共享模式（`-net`）下容器里 `ping <域名>` 报 `bad address`：Alpine rootfs 自带的
  `/etc/resolv.conf` 是空的，Android 又没有系统级 resolv.conf 可继承。现在 abox 会在
  容器里没有任何 `nameserver` 时补一份（实测 `wget`、`ping baidu.com`、`nslookup` 都正常）。
- 这台机器（以及 NE2210）的 ROM 防火墙会丢掉容器 netns 出来的流量：9 Pro 上转发只放过
  ICMP，NE2210 上连本机投递到 veth 的 ICMP 都被丢。这正是移除网络隔离的原因——
  要给发行版上网请用 `-net` 共享模式（两台实测都能 ping 通公网、解析域名）。
- 无网络模式的容器里 `ip addr` 除了 `lo` 还有 9 个 `state DOWN` 的
  `tunl0/gre0/gretap0/erspan0/ip_vti0/ip6_vti0/sit0/ip6tnl0/ip6gre0`：
  这是 5.4 内核给每个网络空间预置的隧道兜底设备，`ip netns add` 出来的裸空间里也一样有，
  不允许删除（6.x 内核改成懒实例化后就只剩 `lo`），不参与任何转发。
- `/dev/loopN` 在这类内核上不存在，真正能用的是 **`/dev/block/loopN`**：
  手建的 `/dev/loopN` 打开会 `ENXIO`。abox 按 `/dev/block` 优先选择节点。
- loop 池实测：`max_loop=0`（允许动态新建）、69 个设备里 46 个已绑定、20 个空闲，
  所以 `abox start` 走的是「有空闲就挑一个」这条分支。「全部占用且固定池」的优雅退出
  在这台机器上复现不了，由 `internal/cli` 与 `internal/loopdev` 的用例覆盖。
- 内核 `CONFIG_BLK_DEV_LOOP_MIN_COUNT=0` 时 `LOOP_CTL_GET_FREE` 可能一个设备都不给，
  需要自己 `LOOP_CTL_ADD`，abox 已处理。
- 该网络环境只允许路由器做解析（直连 8.8.8.8:53 被掐），所以 abox 把默认路由网关
  也写进容器 `resolv.conf`；要手工指定就设 `ABOX_DNS=192.168.1.1,223.5.5.5`。

## 开发

```bash
make lint            # gofmt + go vet + go test
sudo make e2e        # PC 端到端（先 make host；E2E_ROOTFS 指定 rootfs 包，E2E_WORK 指定工作目录）
make module          # 打包 Magisk 模块 zip（dist/abox-module-v<版本>.zip）
```

### 图标

- `Abox-app/logo.svg`：主图标，渐变玻璃质感，用于应用图标与 README 头部。
- `Abox-app/logo-flat.svg`：扁平变体，24 网格 / 28 安全边距 / 14 描边，
  概念元素只有一个「盒子 + 提示符」，缩到 16–24px 仍认得出来，适合启动器小尺寸与文档内联。
- 交付前自查小尺寸（别在 192px 上自我感觉良好）：

```bash
for s in 16 24 32 48; do rsvg-convert -w $s -h $s Abox-app/logo-flat.svg -o /tmp/logo-$s.png; done
```

设备端验证脚本（只依赖 toybox/mksh，不用 bash 扩展）：

```bash
adb push scripts/device-check.sh /data/local/tmp/abox/
adb shell su -c /data/local/tmp/abox/device-check.sh   # 50 项检查，日志落 $ABOX_HOME/check-*.log
adb push scripts/device-reset.sh /data/local/tmp/
adb shell su -c /data/local/tmp/device-reset.sh        # 崩溃/断电后兜底清理
```

`device-check.sh` 会把「容器发不出去 TCP/UDP」这类 ROM 限制单独归成 SKIP 并写清原因，
不会算成 abox 失败。涉及全局的命令（`abox umount` 不带 `-n`、`abox stop all`）只在
运行中的别名全部属于本脚本时才试，避免把用户自己的实例停掉。

`scripts/e2e.sh`（179 项）覆盖：磁盘四步、无网络启动、`exec`/`-j`、`enter`/`shell` 复用与回放、
共享目录读写穿透、共享网络与隔离网络（路由 / ping 网关 / DNS 中继 / 外网 NAT）、
`kill -9` 守护进程后的自愈、双实例并存、停止后挂载与 loop 与 veth 与 NAT 规则的回收、
`-r` rootfs 目录模式、loop 预检、命名空间探测（用 `capsh --drop=cap_sys_admin` 真实复现 unshare 被拒）、
`umount` / `stop all`、`abox check` 的各种结论分支（含非 root 与坏来源）。
