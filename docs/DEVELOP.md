# abox 开发说明

面向贡献者：构建、测试、打包、实现结构。日常使用请看 [README.md](../README.md)。

## 目录

- [构建](#构建)
- [两个必须成立的前提](#两个必须成立的前提)
- [测试体系](#测试体系)
- [Magisk 模块打包](#magisk-模块打包)
- [实现结构](#实现结构)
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
sudo make e2e           # 本机 root 端到端验证（210 项检查）
make push               # 按设备 ABI 选产物，rename 覆盖 + md5 校验
make push-check         # 只检查设备 ABI 与本地产物是否匹配，不推送
make dist               # arm64 + arm32 全部 Android 产物
make module             # Magisk 模块 zip → dist/abox-module-v<版本>.zip
make module-install     # 推到设备并 magisk --install-module（之后重启）
make clean              # 清掉 bin/ 与 dist/
```

产物一律进 `bin/` 与 `dist/`，两者都在 `.gitignore` 里；`git add -An` 应该只列出源码文件。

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
| 单元测试 | `make test` | 8 个包：来源解析（`-r`/`-i`/位置参数）、别名与共享目录校验、loop 预检结论与文案、命名空间阶梯与退让说明、`check` 结论层、`umount`/`stop` 残留判定、DNS 内容与拼写校验、`-j` 帧协议 |
| PC 端到端 | `sudo make e2e` | 210 项：磁盘四步、三种启动形态、`exec`/`-j`/大量输出不截断、`enter`/`shell` 复用与回放、共享目录读写穿透、共享网络与 DNS、`kill -9` 自愈、双实例与单来源互斥、`-r` 目录模式、loop 预检、命名空间被拒的诊断、`umount`/`stop all`/`--keep`/`ps -a`、`check` 各结论分支（含非 root 与坏来源）、误写纠正、旧隔离网络残留的迁移清理 |
| 设备端 | `scripts/device-check.sh` | 真机验证（只依赖 toybox/mksh，不用 bash 扩展），失败项归类为 SKIP 并注明是 ROM 限制还是 abox 问题 |
| 设备兜底 | `scripts/device-reset.sh` | 崩溃 / 断电后手工清场 |

```bash
adb push scripts/device-check.sh /data/local/tmp/abox/
adb shell su -c /data/local/tmp/abox/device-check.sh   # 日志落 $ABOX_HOME/check-*.log

# 涉及全局的命令（不带 -n 的 umount、stop all）只在「运行中的实例全部属于本脚本」时才试，
# 避免把用户自己的实例停掉。
```

两个反复踩过的脚本坑，写新用例时注意：

- `pipefail` 下 `abox … | grep -q` 会因为 abox 非零退出而失败 → 用 `{ … || true; } |`。
- `kill -9 "$pid"` 里 pid 取空或为 `0` 会打中**整个进程组**（脚本自己就被杀了）→
  一律走 `killhard`，非纯数字或 ≤1 直接不动。

## Magisk 模块打包

源码在 `Abox-module/`，细节见 [Abox-module/README.md](../Abox-module/README.md)。

- `make module` 调 `scripts/build-module.sh`：把 `Abox-module/` 复制到
  `dist/module-stage/`，放入 `dist/abox-android-arm64 → system/bin/abox`、
  `dist/abox-android-arm → system/bin/abox.armv7`，从 `internal/cli/root.go` 的
  `Version` 注入 `module.prop` 的 `version` / `versionCode`（`0.2.10 → 20010`），
  删掉 `.gitkeep`，再 `zip -r9`（没有 `zip` 命令时退回 python 打包，保证最小环境能出包）。
- `customize.sh` 按 `ro.product.cpu.abi` 只保留匹配的二进制；认不出 ABI 时保留 arm64 并提示验证命令。
- `update-binary` 解压优先用管理器注入的 `BB`（内建 busybox），再退 `unzip` / `busybox unzip`。
  实测一加设备的 `toybox` **没有 unzip**，所以顺序不能反；都没有时明确报错而不是静默失败。
- `sepolicy.rule` 默认全是注释：`abox start` 需要的是 root 域的 mount/unshare，
  Magisk/APatch/KernelSU 的 su 域本来就允许，额外规则容易把设备策略搞乱。

## 实现结构

单二进制靠隐藏子命令分角色（`__daemon` / `__holder` / `__entry` / `__nsprobe`），
父子进程用 unix socket + 长度前缀帧通信（1 字节类型 + 4 字节大端长度）。

```
cmd/abox/main.go            入口，只做 os.Exit(cli.Run(...))
internal/cli/               命令分发、参数解析（-net / exec=cmd 这类写法）、客户端 attach
  root.go                   Cobra 命令树、分组帮助、版本、退出码传递
  compat.go                 PRD 老写法 -> 规范子命令的映射层（含单横线长开关）
  misuse.go                 误写识别（start -n X enter / -n X entert / abox X enter）
  start.go / img.go / instance.go / lifecycle.go / doctor.go / check.go / umount.go
internal/img/               ext4 磁盘创建/格式化/扩容、rootfs 解包与 mke2fs -d 灌盘
internal/inst/              实例状态：目录布局、meta.json、排他锁、别名与共享目录校验
internal/loopdev/           LOOP_CTL_GET_FREE / LOOP_CONFIGURE / 节点自愈 / 残留绑定回收 / 可用性预检
internal/mnt/               mount/bind/卸载子树、mountinfo 解析
internal/ptyx/              TIOCGPTN/TIOCSPTLCK 开伪终端、窗口尺寸
internal/netcfg/            DNS 上游发现 + 容器 resolv.conf + 无网络模式的 lo 编排
internal/wire/              帧协议（req/event/stdin/stdout/stderr/winch）
internal/daemon/
  supervisor.go             __daemon：挂 ext4（或直接用目录）→ 拉 __holder → 生命周期 → 回收
  holder.go                 __holder：unshare 出的命名空间里准备文件系统并常驻
  session.go                会话：pty/管道、输出缓冲与回放、多客户端广播
  entry.go                  __entry：setsid + TIOCSCTTY + chroot + 按容器内 PATH 解析命令
  reaper.go                 SIGCHLD 批量回收，避免僵尸与状态竞争
  nsprobe.go                命名空间阶梯与诊断（unshare 被拒时逐项探测 + 可照抄的出路）
  umount.go                 只卸载挂载与解绑 loop：残留归属判定、stray 扫描、安全清场
  netlegacy.go              旧版本隔离网络（veth + NAT 链）残留的迁移清理
```

两个常驻角色分工：

- `__daemon` 留在宿主命名空间，持有 ext4 挂载、loop 设备与实例锁；退出时负责擦干净。
- `__holder` 在 `unshare` 出的 mount/net/ipc/uts 命名空间里常驻，把 `/dev`（bind 宿主）、
  `devpts`、`proc`、`sysfs`、`tmpfs(/tmp,/run,/dev/shm)` 和用户指定的共享目录挂好，
  再为每个请求 fork 出 `__entry` 去 chroot 执行真正的命令。

几条实现约束，改代码前先看：

- **不用 `CLONE_NEWPID`**：unshare 出的 PID 命名空间处于「待激活」状态，Go 运行时创建线程
  会 `EINVAL`。
- **`unshare` 在子进程里测**：Go 是在 fork 之后、exec 之前调 unshare，所以探测必须靠
  隐藏角色 `__nsprobe`，当前进程自己 unshare 会把自己换出去。
- **不用 `LO_FLAGS_AUTOCLEAR`**：自动清理的设备在内核真正放开之前仍可能被
  `LOOP_CTL_GET_FREE` 发回来，紧接着的 `LOOP_CONFIGURE` 就 EBUSY；释放交给显式
  `LOOP_CLR_FD` + 重试。
- **loop 设备号要从 `/sys/class/block/loopN/dev` 读**：内核按 `index*8` 分配次设备号
  （`loop116` 可能是 `7:928`），用 `(7, 序号)` mknod 出来的节点打开必然 `ENXIO`；
  设备存在性以 sysfs 为准，占用与否用 `LOOP_GET_STATUS64` 判断（sysfs 会滞后）。
- **Android 的节点在 `/dev/block/loopN`**，手建的 `/dev/loopN` 打开会 `ENXIO`。
- **判活不能用裸 pid**：pid 会被复用，必须用 `/proc/<pid>/cmdline` 里的
  `__daemon/__holder --name <别名>` 确认归属，否则 `start` 说在运行、`stop` 说已停止，
  别名就锁死了。
- **清场不能按 namespace id 乱杀**：ns id 是 nsfs 的 inode 号，会被内核复用；
  每个候选都要有归属证据（角色 cmdline 带本别名，或 `/proc/<pid>/root` 指向该实例 rootfs）。
- **按镜像解绑 loop 前先确认归属**：多个别名可以指向同一个文件，
  `FreeBacking(path)` 是全局按路径解绑，会把别人正在用的文件系统抽走。

## 状态目录与 meta.json

```
$ABOX_HOME/                     # Android 默认 /data/local/tmp/abox，PC 默认 ~/.abox
  instances/<别名>/
    meta.json                   # 镜像、来源类型、网络、pid、状态、上次失败原因、退让说明
    lock                        # 排他锁：同一别名只允许一个守护进程
    rootfs/                     # ext4 镜像的挂载点（chroot 根）
    ctl.sock                    # 守护进程：status / sessions / stop
    session.sock                # 容器会话进程：exec / shell / kill
    daemon.log  holder.log      # 两个常驻角色的日志
    resolv.conf                 # 共享网络模式下生成，bind 进容器 /etc
```

优先级 `ABOX_HOME` > `/data/local/tmp/abox`（识别到 Android）> `~/.abox`。
状态目录必须落在真实存储上：`tmpfs` 里 loop 会报 `ENOTBLK`；unix socket 路径受 108 字节限制，
超长会明确提示换 `ABOX_HOME`。`-r` 目录模式不建 `rootfs/` 挂载点，容器根就是那个目录本身。

`abox stop` 成功后默认删除 `instances/<别名>/`（登记、socket、日志、resolv.conf），
所以 `abox ps` 立刻干净；`--keep` 保留，`abox ps -a` 查看。还有挂载没卸载、
或实例锁被活着的进程持有时故意不删并说明原因。

## 与 PRD 的对应关系

| PRD 目标 | 实现 |
| --- | --- |
| ~~网络空间隔离 + Net 技术做地址转换~~ | **0.2.0 移除**（`--net mode=nwic`：veth + iptables/nft MASQUERADE + DNS 中继）。实测 ROM 的 eBPF 丢掉容器 netns 的流量，做出来也用不了；现在只有「共享 Android 网络」与「只有 lo」 |
| ext4 虚拟磁盘管理（创建、扩容） | `abox img create` / `mkfs` / `resize`（稀疏文件 + `resize2fs`） |
| Ext4 磁盘 + Rootfs → 发行版磁盘 | `abox img rootfs`，走 `mke2fs -d`，不需要 loop、不需要 root |
| 基于共享内核的极简启动 | `mount/ext4` 或 `rootfs 目录` + `chroot` + `unshare(NEWNS|NEWUTS|NEWIPC[|NEWNET])`，不引入 init 系统 |
| 启动后被外部程序调用并收发 shell 信息 | `abox -n <别名> exec=<命令> [-j]`，unix socket + 帧协议 |
| 直接进入已启动发行版的 Shell 提示符 | `abox -n <别名> enter` / `shell [会话号]`，支持分离后接回并回放历史 |

PRD 之外补的能力：`-r` rootfs 目录模式（不占 loop）、`abox check` 结论层、
`abox umount` / `stop all` / `--keep` 与登记清理、Magisk 模块打包、误写纠正。

## 实测记录

- **PC（Arch，x86-64）**：`sudo make e2e` 210 项通过 / 0 失败。
- **一加 9 Pro（LE2121，`Linux 5.4.254-qgki`，arm64-v8a，APatch/Magisk，SELinux Enforcing，
  有 `/dev/loop-control` 与 `/system/bin/iptables`，无 `nft`）**：
  `scripts/device-check.sh` 118 项通过 / 0 失败 / 2 项环境受限跳过。
  实测 `max_loop=0`、69 个 loop 里 46 个已绑定、20 个空闲；隔离模式转发只放过 ICMP。
- **一加 10 Pro（NE2210，`Linux 5.10.236-android12`，原厂内核）**：
  `CONFIG_IPC_NS` 没编，`unshare(CLONE_NEWIPC)` 返回 `EINVAL`，
  所以旧版本在这里必然「启动容器会话进程失败」——现在自动退让为 `unshare(mount+uts[+net])`
  并在 `abox status` 的「退让」行标注。49 个 loop 里 48 个被 APEX 占用，
  剩一个是「僵尸空闲」（sysfs 看着空、`LOOP_CONFIGURE` 报 EBUSY），靠 `LOOP_CTL_ADD`
  动态新建解决。隔离模式下宿主连自己的 `10.99.0.2` 都 ping 不通 → 移除隔离的直接依据。
- 共享模式在两台真机上实测都能解析域名并 ping 通公网。

## 图标规范

- `Abox-app/logo.svg`：主图标，渐变玻璃质感，用于应用图标与 README 头部。
- `Abox-app/logo-flat.svg`：扁平变体，24 网格 / 28 安全边距 / 14 描边，
  概念元素只有一个「盒子 + 提示符」，16–24px 仍可辨认，适合启动器小尺寸与文档内联。
- 交付前必须自查小尺寸（别在 192px 上自我感觉良好）：

```bash
for s in 16 24 32 48; do rsvg-convert -w $s -h $s Abox-app/logo-flat.svg -o /tmp/logo-$s.png; done
```

预览图（`Abox-app/preview/`、`Abox-app/*.png`）不入库。

## 版本与日志约定

- 版本号只有一个来源：`internal/cli/root.go` 的 `const Version`，与 `LOG.md` 保持同步。
- `LOG.md` 按 Keep a Changelog 分「新增 / 变更 / 修复 / 移除 / 验证」，只写用户可感知的变化
  与影响使用/构建的决策；实现细节看代码。
- `make module` 与 `make version` 都从这个常量派生，改版本不需要动别处。
- 报障时先分清三类：**bug**（abox 该做到没做到）/ **设计如此**（如共享模式看到宿主网卡）/
  **环境限制**（ROM eBPF 丢包、内核没编某命名空间）。
