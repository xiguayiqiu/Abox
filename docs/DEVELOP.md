# abox 开发说明

面向贡献者：构建、测试、打包、实现结构。日常使用请看 [README.md](../README.md)。

## 目录

- [构建](#构建)
- [两个必须成立的前提](#两个必须成立的前提)
- [测试体系](#测试体系)
- [装到设备](#装到设备)
- [实现结构](#实现结构)
- [磁盘模式为什么被整体删掉](#磁盘模式为什么被整体删掉)
- [状态目录与 meta.json](#状态目录与-metajson)
- [与 PRD 的对应关系](#与-prd-的对应关系)
- [实测记录](#实测记录)
- [图标规范](#图标规范)
- [版本与日志约定](#版本与日志约定)

## 构建

```bash
make                    # 默认产物：Android arm64 → dist/abox-android-arm64
make android-arm32      # 老设备的 32 位 armv7 → dist/abox-android-arm
make host               # PC 本机二进制 → bin/abox，只用于 make test / make e2e
make test               # 单元测试（自动先编 host）
make vet / fmt / lint   # gofmt + go vet + go test
sudo make e2e           # 本机 root 端到端验证（239 项检查）
make push               # 按设备 ABI 选产物，推到唯一落点 /data/local/abox/bin/abox（rename 覆盖 + md5 校验 + 补 PATH 软链接）
make push-check         # 只检查设备 ABI 与本地产物是否匹配，不推送
make dist               # arm64 + arm32 全部 Android 产物
make install-device     # 推 arm64 产物到唯一落点并补 PATH 软链接，顺带清掉旧模块目录
make clean              # 清编译产物（Go/App/UML），保留全部源码与工具链 → 可完全离线重编
make uml                # 交叉编译 ARM64 bionic UML 内核 → dist/linux.uml
> `make push` 的默认目标目录 `/data/local/abox/bin` 就是二进制的唯一落点，不存在就直接建——
> 它不是管理器的模块目录，建出来不会在管理器列表里多出一个假「模块」。
> 要推到别处直接调脚本：`scripts/push.sh --dir DIR`。

UML 内核由 `uml-src/build.sh`（`make uml` 入口）交叉编译，`ARCH=um SUBARCH=arm64`、
bionic 静态链接；`make app` 把它作为前置目标并嵌入 `assets/uml-kernel.bin`。
App 安装时把内置内核写到 `/data/local/abox/uml/linux.uml`，建容器时再写进容器自己的
`/boot/linux.uml`；UML 启动直接执行容器 `/boot` 里的这份内核（见 `internal/uml/uml.go`）。
命令行可用 `abox start --uml --uml-kernel <路径>` 指定自定义内核，此时直接执行该路径、不覆写容器 `/boot/linux.uml`。
内置内核启用 SMP（`CONFIG_SMP=y`、`CONFIG_NR_CPUS=8`），`abox start --uml --cpus <N>` 通过内核参数 `ncpus=N` 指定客户机核数（上限 `clamp(host-1, 1, 8)`，至少给 Android 留 1 核），不传时同样显式传 `ncpus=MaxCpus()`；`abox cpu -j` 输出 `host_cpus / max_cpus / limit`，App 创建/编辑页的 CPU 核数滑块与 `--cpus` 校验同源。升级内置内核后，`uml.EnsureKernelInRootfs` 会按大小与版本标记把全局内核同步到容器 `/boot/linux.uml`，避免老容器一直用旧的单核内核。Android/bionic 上 SMP 稳定的关键在 `arch/um/os-Linux/main.c` 的 `__wrap_malloc`/`__wrap_free` 统一走 `__real_malloc`/`__real_free`（避免未 wrap 的 bionic `realloc` 把内核 slab 当 jemalloc 元数据解释），以及 `smp.c` 的 `uml_curr_cpu()` 改用 `pthread_key_t`、secondary 线程入口主动 `emutls_preinit()`。

共享 Android swap：UML 客户机物理内存由 `arch/um/os-Linux/mem.c` 的 `create_mem_file()` 创建的文件支撑并 `MAP_SHARED` 映射；默认（`hostswap=on`）用 `memfd_create` 建匿名 shmem，宿主内核内存紧张时可直接把不活跃页换出压缩进 Android 的 zRAM（不走 flash、不需要客户机自己建 swap 设备）。`--uml-swap=false` / `ABOX_UML_SWAP=0` 传 `hostswap=off`，退回原来的 tempdir 临时文件；实例字段 `uml_swap` 存在 `meta.json`，老实例缺省按开启处理。`arch/um/os-Linux/mem.c` 的改动见明文补丁 `uml-src/patches/um-arm64-hostswap.patch`。

产物一律进 `bin/` 与 `dist/`，两者都在 `.gitignore` 里；`git add -An` 应该只列出源码文件。
UML 内核源码包 `uml-src/_dl/linux-um-arm64.tar.gz`（256M，超 GitHub 单文件上限）走 Git LFS
（见 `.gitattributes`），且**已内置补丁并重新打包**，对应的明文补丁为 `uml-src/patches/um-arm64-bionic-smp.patch`
（SMP 稳定性 + hostfs 属主修复）与 `uml-src/patches/um-arm64-hostswap.patch`（memfd 支撑客户机内存，共享 Android zRAM swap）。`build.sh` 不再联网下载：clone 后执行 `git lfs pull` 即得打过补丁的源码包，
`make uml` / `make app` 完全离线编译；`extract` 阶段会校验补丁标记，若源码未打补丁则自动套用该补丁。
`_src/`、`_build/` 仍是本地产物、不入库。

## 两个必须成立的前提

这两条是历史上真炸过的坑，Makefile 已经处理并在每次构建后校验 ELF 架构：

1. **必须 `CGO_ENABLED=0`**：带 cgo 的二进制在 `unshare` 出的命名空间里会
   `pthread_create: Invalid argument` 直接崩掉。
2. **必须显式 `GOOS=linux GOARCH=arm64`**：漏掉就会悄悄编出本机 x86-64 二进制，
   推到设备上表现为 `cannot execute binary file: Exec format error`。
   所以 `make` 的默认目标是 Android，本机二进制必须显式写 `make host`。

`make android-arm64` 构建完会 `file -b` 校验产物确实是 `ARM aarch64`，
校验不过直接失败，不给你推到设备上才发现的机会。

## 测试体系

| 层级 | 命令 | 覆盖 |
| --- | --- | --- |
| 单元测试 | `make test` | abox 7 个包 + Arun 一个 module（`make test` 会连着跑两个）：定义校验、依赖排序、退避阶梯、i18n 目录完整性（每个 key 两种语言且占位符数一致）、`-j` 输出不受语言影响、真起子进程跑启停与自动再拉 |
| abox 单测覆盖 | 同上 | 来源解析（`-r`/位置参数，非目录直接拒）、别名与共享目录校验、rootfs 目录判定（`/bin/sh` 悬空绝对链接也算在）、命名空间阶梯与退让说明、`check` 结论层、`stop` 残留判定、DNS 内容与拼写校验、`-j` 帧协议、旧写法翻译（`-net`/`exec=`/会话号） |
| PC 端到端 | `sudo make e2e` | 两项端到端：两种启动形态（`-r` 与位置参数）、`exec`/`-j`/大量输出不截断、`enter`/`shell` 复用与回放、`sessions` 列出与结束（连前台命令一起收、忽略 HUP 升级 SIGKILL）、`-u` 默认用户（uid/环境变量/status/不留坏登记）、自启三种来源（容器目录 / `--exec` 覆盖 / `--no-init`）、跳过原因落日志、停止后无进程还 root 在该 rootfs、共享目录读写穿透、共享网络与 DNS、`kill -9` 自愈、双实例与单来源互斥、命名空间被拒的诊断、`stop all`/`--keep`/`ps -a`、`check` 各结论分支（含非 root 与坏来源）、误写纠正、旧隔离网络残留的迁移清理 |
| 设备端 | `scripts/device-check.sh` | 真机验证（只依赖 toybox/mksh，不用 bash 扩展），失败项归类为 SKIP 并注明是 ROM 限制还是 abox 问题 |
| 设备兜底 | `scripts/device-reset.sh` | 崩溃 / 断电后手工清场 |

```bash
adb push scripts/device-check.sh /data/local/tmp/
adb shell su -c sh /data/local/tmp/device-check.sh      # 日志落 $ABOX_HOME/check-*.log

# 涉及全局的命令（stop all）只在「运行中的实例全部属于本脚本」时才试，
# 避免把用户自己的实例停掉。
```

两个反复踩过的脚本坑，写新用例时注意：

- `pipefail` 下 `abox … | grep -q` 会因为 abox 非零退出而失败 → 用 `{ … || true; } |`。
- `kill -9 "$pid"` 里 pid 取空或为 `0` 会打中**整个进程组**（脚本自己就被杀了）→
  一律走 `killhard`，非纯数字或 ≤1 直接不动。

## 装到设备

本项目不再提供 Magisk / APatch / KernelSU 模块：`Abox-module/`、`scripts/build-module.sh`、
`scripts/install-module.sh` 与 `make module` / `make module-install` 已删除。原因是内核 root
管理器的安装通道会被第三方 metamodule 拦住——只要 `/data/adb/modules/*/module.prop` 里有
`metamodule=1` 且那个模块处于停用或有待重启的改动，`apd`/`ksud` 就在解包之前拒绝**任何**模块安装
（`Metamodule installation blocked`）。而 abox 本来就不需要挂载：它只要一个能执行的二进制
和一个能进 PATH 的软链接。

- **唯一落点** `/data/local/abox/bin/abox`；状态目录仍是 `/data/adb/abox`（`ABOX_HOME`）。
  位置对齐 Droidspaces-OSS 的做法：二进制与状态分开放，落点归安装方（App / `make push`）全权维护，
  状态目录归 abox 自己。
- **写入必须是 rename**：`mv` 换的是目录项，正在跑的 daemon 继续持有老 inode；`cp` 原地覆盖会让
  `/proc/self/exe` 变成 `(deleted)`，daemon 再 fork 就 ENOENT（见 `internal/daemon/holder.go` 的
  `selfPath`）。所以 `scripts/push.sh` 先写同目录 `.abox.new` 再 `mv -f`，App 则从自己的 cacheDir 搬过去。
- **PATH 软链接只写 /data 上的持久目录**：`/data/adb/ap/bin`（APatch）与 `/data/adb/ksu/bin`（KernelSU），
  重启不丢，所以不再需要开机脚本。`/sbin` 是 tmpfs、`/debug_ramdisk` 会被 SELinux 拒，都不再尝试。
  Magisk-only 设备这两个目录都不存在——那种情况用 App 内置终端（它自己拼 PATH）或绝对路径。
- **旧模块必须清掉**：`/data/adb/modules/abox` 留着会在管理器列表里挂一个空转模块，它的 `service.sh`
  每次开机还会把 PATH 软链接指回旧落点。App 安装时和 `make push` 之后都会 `rm -rf` 它，并删掉
  指向旧落点的 `abox` 软链接。
- **`/system/bin/abox` 必须一起摘掉**：APatch 11289 实测有 magic mount，做法是把模块的每个文件
  **逐个 bind mount** 到 `/system/bin`（`/proc/mounts` 里能看到 `dm-45 /system/bin/abox f2fs`）。
  直接 `rm` 报 `Device or resource busy`；`umount` 之后露出 tmpfs 里的 0 字节占位文件，再 `rm` 才真没有。
  它排在 root shell PATH 的最前面，不摘就永远敲到旧副本、新落点反被挡住。模块目录还在时不动它
  （那是本次开机挂的，归管理器自己管）。

## 实现结构

App 的 VNC 客户端是独立的 Gradle 模块 `vnc/`（RFB 3.8、Raw/DesktopSize 编码、键鼠注入），
与 `terminal/` 同级的“能力模块”，App 只负责跳转与传 host/port。

单二进制靠隐藏子命令分角色（`__daemon` / `__holder` / `__entry` / `__nsprobe`），
父子进程用 unix socket + 长度前缀帧通信（1 字节类型 + 4 字节大端长度）。

```
Arun/                       容器内的服务管理器 arun：**独立 Go module**（module arun），
                            与 abox 不共享代码；随 App 装进容器，负责 abox 刻意不管的「崩溃再拉」
cmd/abox/main.go            入口，只做 os.Exit(cli.Run(...))
internal/cli/               命令分发、参数解析（-net / exec=cmd 这类写法）、客户端 attach
  root.go                   Cobra 命令树、分组帮助、版本、退出码传递
  compat.go                 PRD 老写法 -> 规范子命令的映射层（含单横线长开关）
  misuse.go                 误写识别（start -n X enter / -n X entert / abox X enter）
  start.go / rootfs.go / instance.go / lifecycle.go / doctor.go / check.go
internal/img/               rootfs 解包（tar/gz/xz/zst、属主与特殊文件处理）与目录判定
internal/inst/              实例状态：目录布局、meta.json、排他锁、别名/共享目录/自启命令校验
internal/mnt/               mount/bind/卸载子树、mountinfo 解析
internal/ptyx/              TIOCGPTN/TIOCSPTLCK 开伪终端、窗口尺寸
internal/netcfg/            DNS 上游发现 + 容器 resolv.conf + 无网络模式的 lo 编排
internal/wire/              帧协议（req/event/stdin/stdout/stderr/winch）
internal/daemon/
  supervisor.go             __daemon：校验 rootfs 目录 → 拉 __holder → 生命周期 → 回收
  holder.go                 __holder：unshare 出的命名空间里准备文件系统、就绪后跑自启、常驻
  session.go                会话：pty/管道、输出缓冲与回放、多客户端广播、可选日志 tee（自启项）
  entry.go                  __entry：setsid + TIOCSCTTY + chroot + 按容器内 PATH 解析命令
  reaper.go                 SIGCHLD 批量回收，避免僵尸与状态竞争
  nsprobe.go                命名空间阶梯与诊断（unshare 被拒时逐项探测 + 可照抄的出路）
  umount.go                 挂载树回收与登记清除（Forget / umountAndList），由 stop 收尾调用
  netlegacy.go              旧版本隔离网络（veth + NAT 链）残留的迁移清理
```

两个常驻角色分工：

- `__daemon` 留在宿主命名空间，持有实例锁并在退出时回收容器挂载与残留进程。
- `__holder` 在 `unshare` 出的 mount/net/ipc/uts 命名空间里常驻，把 `/dev`（bind 宿主）、
  `devpts`、`proc`、`sysfs`、`tmpfs(/tmp,/run,/dev/shm)` 和用户指定的共享目录挂好，
  再为每个请求 fork 出 `__entry` 去 chroot 执行真正的命令。

几条实现约束，改代码前先看：

- **不用 `CLONE_NEWPID`**：unshare 出的 PID 命名空间处于「待激活」状态，Go 运行时创建线程
  会 `EINVAL`。
- **`unshare` 在子进程里测**：Go 是在 fork 之后、exec 之前调 unshare，所以探测必须靠
  隐藏角色 `__nsprobe`，当前进程自己 unshare 会把自己换出去。
- **自启不做监督**：holder 只在就绪后按顺序为每一项 fork 一个分离会话，跑完就结束，
  崩了不会拉起——重启策略、依赖顺序、日志轮转是 runit / s6 的活。要做监督就得再存一份
  期望态，等于第二个需要 debug 的监督器。
- **判活不能用裸 pid**：pid 会被复用，必须用 `/proc/<pid>/cmdline` 里的
  `__daemon/__holder --name <别名>` 确认归属，否则 `start` 说在运行、`stop` 说已停止，
  别名就锁死了。
- **清场不能按 namespace id 乱杀**：ns id 是 nsfs 的 inode 号，会被内核复用；
  每个候选都要有归属证据（角色 cmdline 带本别名，或 `/proc/<pid>/root` 指向该实例 rootfs）。

## 磁盘模式为什么被整体删掉

`internal/loopdev`、`internal/e2fs`（含 go:embed 的静态 e2fsprogs）与 `abox img` 命令组
已在 0.2.2 一并删除，来源只剩 rootfs 目录。留这段是为了别再走回头路——结论都来自真机：

- **一加 NE2210（ColorOS，`5.10.236-android12-9-o-g3317261f9fa1`）**：loop 绑定成功、
  sysfs 与 `losetup -a` 都正常，但每个 bio 都回 `EIO`（随机内容与全零内容一样失败）。
  这台机器是 dm-default-key **元数据加密**（`ro.crypto.metadata.enabled=true`），
  不是 per-file FBE：镜像的加密策略 ioctl 回 `ENOTTY`，keyring 里密钥本来就在，
  镜像放 tmpfs 再绑照样 EIO，期间 0 行 `avc: denied`。也就是说内核就是不让
  userspace 新建的 loop 叠在加密文件上，而主密钥被 keystore/weaver 包着，取不出也不该取。
  开机时 apexd 绑的那批 loop 读得好好的——被废掉的只有「userspace 新建的」。
- **overlayfs 补不上这条路**：`/proc/filesystems` 有 `nodev overlay`，但用户态发起的
  挂载一律 `EOPNOTSUPP`（`upper fs does not support xattr`，加 `userxattr` 变 `EINVAL`）；
  退一步 `/data` 的 f2fs 没过 `nfs_export`，也过不了 overlay 的 fs 检查。
  系统自己在用的 18 个 overlay 全是 `init` 开机时挂的只读叠加。而且 overlay 只能叠目录，
  本来就挂不了 ext4 镜像文件。
- **能用的只有 `--bind` 与 `cp -al`**（reflink 不支持），所以真正的方向是
  「只读 base + bind」这种目录模式用法，不是用户态块设备。
  另一条 `dm-user`（`CONFIG_DM_USER=y` 是开的）代价是一整套协议实现，还得先验证它没被同一套策略拦住。
- **原厂机型上 loop 池还常被 APEX 占满**（NE2210 实测 49 个里 48 个被占），
  以及 `max_loop=0` 的内核需要 `LOOP_CTL_ADD` 自建节点、设备号按 `index*8` 分配
  （`loop116` 是 `7:928`，按 `(7,序号)` mknod 必然 `ENXIO`）——这些坑都已随包删除。

完整排查与修复过程在 [LOG.md](../LOG.md) 的 0.1.x 条目里。

