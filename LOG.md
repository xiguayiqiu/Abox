# 更新日志

本文件记录 abox 每个版本的变化。只列用户可感知的变化与影响使用/构建的决策，
实现细节请看代码与提交历史。版本号唯一来源是 `cmd/abox/main.go` 的 `const VERSION`。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

---

## [0.2.1] - 2026-12-08

> **本版概要：新增 Android APP 使用 Abox；删除 img 与 umount 模块。**
> 本版是一次**破坏性变更**：不再发布 Magisk / APatch / KernelSU 模块，二进制落点从
> 模块目录换到 `/data/local/abox/bin/abox`。装过旧模块的设备由 App 或 `make push` 自动迁移。
> 三条版本线并到一个号：abox 本体 `v0.2.1`、Abox App 随本体版本号出包、Abox-Terminal 从自走的
> `0.1.x` 对齐到 `0.2.1`（`versionCode` 201，大于 `v0.2-beta` 的 200）。
> 伴侣应用的变更见 [Abox-app/README.md](Abox-app/README.md) 与
> [Abox-terminal/README.md](Abox-terminal/README.md) 的「更新记录」。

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
