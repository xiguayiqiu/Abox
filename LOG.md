# 更新日志

本文件记录 abox 每个版本的变化。只列用户可感知的变化与影响使用/构建的决策，
实现细节请看代码与提交历史。版本号见 `internal/cli/root.go` 的 `const Version`。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

---

## [未发布]

### 新增

- 无。

## [0.2.0] - 2026-12-05

### 移除

- **网络隔离（`--net mode=nwic`：独立 netns + veth + iptables/nft MASQUERADE + 宿主侧 DNS 中继）
  整条链路移除**。原因是一实测就撞墙：一加 NE2210（`5.10.236-android12`）上 iptables 规则、
  veth 地址、中继监听全都正常，但**宿主连自己那个 `10.99.0.2` 都 ping 不通**；一加 9 Pro 上
  转发只放过 ICMP，TCP/UDP（含 53）全被丢。ROM 的 eBPF（`prog_oplus-netd_*`）只承认应用
  socket 的流量，这不是 abox 能改的事情，留着一个「配置正确但一定不通」的模式只会误导。
  具体删掉的东西：
  - `internal/netcfg` 的 veth 编排、NAT 后端（iptables 与 nft）、DNS 中继、`ip_forward` 开关
  - `inst.Meta` 的 `GuestIP` / `Gateway` / `HostVeth` / `GuestVeth` / `Subnet` / `NetIndex` 字段
  - `inst.NetIsolated` 这一档网络模式，以及 `--probe` / `--no-probe` 网络实测开关（没有可测的东西）
  - `abox doctor` 的 NAT 工具与 `ip_forward` 两项检查、隔离实例网络实测
  - `abox umount` 的「未处理：veth / NAT 规则」提示（abox 不再产生这类残留）
- 保留的网络能力只有两种：**省略 `--net` = 独立 netns 里只有 lo（出不去）**，
  **`--net` = 共享 Android 网络栈**。DNS 仍由 abox 负责：共享模式下容器里没有可用
  `nameserver` 时补一份（`--dns` / `ABOX_DNS` 可指定），发行版自己配好的不动。
- 老写法不会静默改变行为：`-net mode=nwic` / `--net nwic` / `--net isolated` 会被明确拒绝，
  并说明功能已移除、给出 `-net`（共享）与省略（只有 lo）两种替代。
- 从此 abox **完全不碰转发**：不创建 veth、不下发 iptables/nft 规则、不改 `ip_forward`，
  停止实例后系统里不留任何 abox 相关的网络痕迹（e2e 有断言）。

### 新增

- **Magisk 模块打包**：新增 `Abox-module/`（`module.prop`、按 ABI 选二进制并自检的
  `customize.sh`、只依赖 sh+unzip 的最小 `update-binary`、默认全注释的 `sepolicy.rule`）
  与 `make module` / `make module-install`。刷完后 `abox` 就是 `/system/bin/abox`，
  root shell 与用 root 调命令的 App 都能直接执行，不用再记推送路径。
  不注册服务、不开机自启：常驻角色仍由 `abox start` 自己拉起。
- **README 接入图标**：头部使用 `Abox-app/logo.svg`；另加扁平变体
  `Abox-app/logo-flat.svg`（24 网格 / 28 安全边距 / 14 描边，16–24px 仍可辨认），
  小尺寸自查命令写在 README 的「图标」小节。
- **`.gitignore` 覆盖全部产物与测试文件**：`bin/`、`dist/`、模块 zip 与打包时塞进
  `Abox-module/system/bin/` 的二进制（保留 `.gitkeep`）、镜像与 rootfs 压缩包、
  各类 `*.log`/`*.test`/coverage、图标预览、编辑器与系统临时文件。
  `git add -An` 只会列出 67 个源码文件。
- **rootfs 目录模式 `abox start -r <目录>`**：跳过 ext4 与 loop，直接 chroot 一个解包好的
  rootfs 目录。第 1 个位置参数是目录时等价于 `-r`，是 `.ext4` 时等价于 `-i`，
  所以 `abox start <磁盘或目录> -n 别名` 一种写法就够。这条路线不需要 loop 设备，
  也不需要 `mke2fs`/`debugfs`，因此原厂系统把 loop 占满的机器照样能跑发行版；
  容器里的改动直接落在目录里，`/etc/resolv.conf` 之类仍是 bind 进来、停止后恢复原状。
  目录放在 `/sdcard`（fuse）上会直接拒绝并提示改用 `-s` 共享。
- **启动磁盘前先分析 loop 设备**：`abox start <磁盘>` 会先判断这台机器能不能拿到空闲
  loop：有空闲就挑一个挂载；现有设备全被占用但内核允许动态新建（`max_loop=0`）时打印提示
  并申请新设备；一个都拿不到时**当场优雅退出**——不写元数据、不拉守护进程，并给出可直接
  照抄的 `abox start -r <rootfs 目录> -n <别名>` 出路。守护进程侧遇到「僵尸空闲」
  （`LOOP_CONFIGURE` 报 EBUSY）时用的是同一段提示。
- **`abox check [-i <磁盘或目录>] [-j]`**：运行条件的结论层，回答「这台机器现在能不能跑 abox、
  以什么方式跑」。退出码 0=可以启动、1=起不来；结论行给出可用的来源方式（ext4 / rootfs 目录）、
  可用的网络模式、一条现在真能跑通的照抄命令。判定分底线（root + 挂载命名空间 + 状态目录）与
  能力集（loop/ext4 只影响磁盘方式，NET_NS 与 iptables/ip_forward 只影响网络方式），
  非 root 时不会把 `unshare` 被拒误报成「内核没编命名空间」。逐项细节仍然是 `abox doctor`。
- **`abox doctor -i <目录>`**：按目录模式自检（有没有发行版、所在文件系统能不能 chroot）。
  loop 相关结论也分三档报：有空闲 / 全占但可动态新建（警告）/ 全占且固定池（不通过）。
- **`abox umount [-n <别名>] [--force] [-j]`**：只卸载 abox 用的挂载点并释放它占用的 loop 设备，
  用于守护进程被 kill -9、断电或状态卡住后「磁盘还挂在系统上」的残留。不带 `-n` 时检查所有已登记
  别名，并额外报告两类残留：`instances/` 下没有归属的挂载（`--force` 会卸掉）与不属于任何别名的
  loop 绑定（只报告，让用户自己 `losetup -d`）。默认不碰运行中的实例；网络（veth/NAT）不在本命令
  职责内，发现残留会提示改用 `abox stop`。
- **`abox stop all`（等价 `abox stop --all`）**：一次停掉所有 running / starting / 状态残留 /
  仍有资源的别名，输出「已停止 N 个，失败 M 个；现在还有 K 个在运行」，有失败时退出码非 0。
- **`abox doctor` 新增「容器 DNS」检查**：运行中的实例如果 `instances/<别名>/resolv.conf`
  里没有拼写正确的 `nameserver` 行就判不通过——这类实例里 `ping <域名>` 只会报
  `bad address`，而错误信息在容器里看不出来。

- **命名空间预检与启动阶梯**：`abox doctor` 现在逐项探测 mount/net/ipc/uts 能不能建
  （隐藏角色 `__nsprobe`：unshare 由 Go 在 fork 之后、exec 之前调用，所以必须放在子进程里测）。
  holder 起不来时按 `mount+uts+ipc(+net)` → `mount+ipc(+net)` → `mount+uts(+net)` → `mount(+net)`
  退让重试，并且第一档失败后先做一次探测，直接把带被拒空间的档位去掉（NE2210 这类
  `CONFIG_IPC_NS` 缺失的内核因此一次就落到 `mount+uts(+net)`，不会白跑两次 fork）。
  只放弃 uts/ipc 这种不影响 chroot 安全性的隔离；**网络空间不参与退让**，
  因为「独立网络空间」和「共享 Android 网络」是两种承诺，只能让用户自己选。
  退让结果写进 `meta.json` 的 `degrade_note`，`abox start` 输出与 `abox status` 里都有「退让」一行。
- **失败一定要给出路**：「没有可用 loop」→ 指向 `-r` 目录模式；
  「启动容器会话进程失败（unshare 被拒）」→ 列出试过的组合、逐项探测结论，
  并按被拒的空间给出可照抄的替代命令（`-net` 共享网络 / 先 su 提权）。

### 变更

- **README 重写为使用者文档**：开头讲清楚 abox 是 GYcore 的派生项目——GYcore 渗透智能体
  在 Android 上的 Linux 运行时只有 DroidSpaces 可选，而它依赖内核改造，对拿不到内核源码的
  设备不友好，于是有了这个「只做类 chroot、不改内核」的方案。README 现在只有：定位、
  前置条件、5 分钟上手、日常用法、网络两种模式、排障表、能力边界、命令速查。
  构建目标、测试体系、实现结构与内部约束、模块打包细节、实测记录、图标规范全部移到
  **`docs/DEVELOP.md`**。
- **`abox stop` 成功后默认清除该别名的登记**（删除 `instances/<别名>/` 整个目录：meta.json、
  两个 socket、日志、resolv.conf），`abox ps` 立刻干净。以前停止后条目会一直留在列表里，
  换过 `ABOX_HOME` 或反复测试时攒出一堆幽灵别名。
  新增 `abox stop --keep`（`-k`）保留登记与日志用于排查，`abox ps -a` 显示这些保留条目
  （`ps -j` 用同一口径过滤）；对已停止的别名再执行一次 `abox stop` 就是清除登记。
  还有挂载没卸载、或实例锁被活着的进程持有时故意不删并说明原因——删了就没人知道那块盘挂在哪儿。
- `abox start -n 别名 enter` / `abox -n 别名 entert` / `abox alpine enter` 这三类误写现在会被识别并给出
  正确写法（以前分别报「磁盘不可用: stat .../enter」、「unknown shorthand flag: 'n'」、
  「unknown command "alpine"」，用户完全看不出自己只是想进实例）。别名写在前面
  （`abox alpine enter`）现在等价于 `abox -n alpine enter`。
- `abox status` 多一行「退让」（仅在命名空间被降级时出现）；`meta.json` 新增 `degrade_note` 字段。
- `selfPath()` 去掉 `/proc/self/exe` 末尾的 ` (deleted)`：`cp` 原地覆盖正在使用的二进制很常见，
  留着后缀会让 holder 以 ENOENT 起不来。
- **共享网络（`--net`）也会给容器补 `/etc/resolv.conf`**：Alpine/Debian 的 rootfs 里那份
  往往是空的，Android 又没有系统级 resolv.conf 可继承，之前共享模式下解析必定失败。
  现在按 `--dns` > `ABOX_DNS` > 默认路由网关 > 公共 DNS 的顺序写入最多 3 个上游
  （带 `options timeout:2 attempts:1 rotate`）；发行版自己已经配好 nameserver 时不动它。
- `abox ps` 的「磁盘」列改叫「来源」，rootfs 目录带尾斜杠；`abox status` 对目录实例显示
  `rootfs` 而不显示 `块设备`。
- loop 设备全部被占用时，`abox doctor` 的建议从「这台机器不适合 abox」改成
  「改用目录模式 `abox start -r`」。

### 修复

- **旧版本隔离网络的残留有人清理了**：`Meta` 里的 `host_veth` / `subnet` / `net_index`
  随功能一起删掉后，升级前启动的实例留下的 `abx-h*` 网卡与 `abox<i>` 链就没人认领了。
  现在 `legacyNetOf` 直接从 `meta.json` 读这些旧字段，`Residue` 据此判定「还有残留」，
  `Cleanup` 删除 veth 与 iptables/nft 链并说明清理了什么；守护进程还活着时仍由旧代码自己收尾。
  设备与 e2e 都做了迁移回归（伪造一个 `net: isolated` 的 meta + veth + NAT 链，
  `abox stop` 之后两者都不存在）。
- 判断「二进制自身不可用」时不再用 `os.ErrPermission` 比较：`syscall.Errno.Is` 把 EPERM 也算成
  权限错误，而 `unshare` 被拒恰好返回 EPERM，会被误报成「abox 自己的文件坏了」。
  现在只按 ENOENT / EACCES / ENOEXEC 判路径与可执行问题，其余错误回到命名空间诊断。
- **按镜像解绑 loop 之前先确认归属**：多个别名的 meta 可以指向同一个文件（复制过、崩溃留下的
  残留）。以前 `Cleanup`/`umount` 会按路径把 loop 解开，等于把**另一个正在运行的实例**的文件系统
  从底下抽走。现在 `Residue`/`Cleanup`/`Umount` 都先问一句「这块来源有没有别的运行中别名在用」，
  有就保持不动并说明。
- **清场不再按 namespace id 乱杀进程**：`killNamespace` 以前只要 `/proc/<pid>/ns/mnt` 等于
  meta 里记的 id 就杀。namespace id 是 nsfs 的 inode 号，空间销毁后会被内核复用，于是
  「一个已停止别名的残留 meta」能把「另一个正在运行的实例」整个打死（批量 `umount` 时实测踩过）。
  现在每个候选都要再有一条归属证据：命令行里带着本别名的 `__daemon/__holder`，
  或者 `/proc/<pid>/root` 正好是该实例的 rootfs；证明属于别人就跳过并说明。
- **容器里没有任何有效 `nameserver` 时不再默默失败**：见过 `nameaerver` 这类拼错的键名
  （旧版本二进制生成或手工改过的 `instances/<别名>/resolv.conf`），容器里表现为
  `ping: bad address` 而看不出错。现在 abox 按「行首必须是 `nameserver` + 合法 IP」判断，
  共享模式不会把这种文件当成已配置好，`abox doctor` 会直接点名是哪个别名。
  注意：已经启动的实例要 `abox stop` 后用新版本重启才会重新生成。
- 判断 rootfs 目录/容器内的 `/bin/sh` 是否存在时改用 `Lstat` 兜底：Alpine 里
  `/bin/sh` 是指向 `/bin/busybox` 的**绝对**符号链接，从宿主 `stat` 会解析到宿主根目录而失败，
  导致目录模式被误判成「没装发行版」或探测不到可用 shell。

### 验证

- 单元测试：新增 `abox check` 的结论层用例（`TestDecideAllGreen`、`TestDecideNoLoopKeepsDirMode`、
  `TestDecideNoNetNS`、`TestDecideNoNatTool`、`TestDecideNotRoot`、`TestDecideSourceChecks`），
  覆盖共享 DNS 内容、`HasNameserver` 拼写、来源解析（`-r`/`-i`/位置参数）、
  目录来源持久化、loop 预检结论表与提示文案（`TestStatusUsable`、`TestUnavailableMessage`、
  `TestPreflightLoop`）等用例。
- PC 端到端 `scripts/e2e.sh`：通过 210 项，失败 0 项（新增目录模式、共享网络 DNS、loop 预检、
  命名空间探测与启动失败诊断（用 `capsh --drop=cap_sys_admin` 保持 uid 0 但拒掉 unshare，
  真实复现这条失败路径）、`umount` 与 `stop all`，以及两条回归：namespace id 复用不得误杀
  别的实例、NAT 链残留不得挡住下一个隔离实例）。
- 一加 10 Pro（NE2210，`Linux 5.10.236-android12`，原厂内核）实测：`CONFIG_IPC_NS` 没编，
  `unshare(CLONE_NEWIPC)` 返回 EINVAL，所以旧版本在这里必然「启动容器会话进程失败」。
  新版本 `abox start -r alpine/ -n alpine -net` 与 `-i alpine.ext4` 都起来了，退让一行是
  `unshare(mount+uts)：IPC 隔离没有生效`；容器内 `ping baidu.com` 实测通（共享模式）。
  `abox doctor` 准确报出 `[WARN] 命名空间 ipc … 内核没编译这个命名空间`，`abox stop all` 一次收干净。
  这台机器的隔离模式（`mode=nwic`）能建 netns、能拿到 10.99.0.2 与 resolv.conf，但 ping 宿主网关不通
  （同样是 ROM 转发限制），要上网请用共享模式。
- 一加 9 Pro（LE2121）`scripts/device-check.sh`：移除网络隔离**之前**是 118 项通过 / 0 失败；
  移除后尚未重跑（无线 adb 掉线），脚本已同步改掉隔离用例并新增「只有 lo」「共享模式不新增
  veth/NAT 链」「`mode=nwic` 被明确拒绝」等断言。
- 一加 10 Pro（NE2210）用移除后的构建定点验证：`-net mode=nwic` 被明确拒绝并给出两种替代；
  省略 `--net` 时容器里只有 `lo`（+内核隧道设备）且回环可用；`-r alpine/ -net` 下
  `ping baidu.com` 正常（39ms）；`abox ps` 把仍在运行的旧隔离实例标成「旧隔离」；
  `abox umount` 跳过运行中的实例；`abox doctor` 不再出现 NAT 工具与 `ip_forward` 两行。
  （隔离模式下 ROM 的 eBPF 只放行 ICMP，属已知限制）。这台机器实测
  `max_loop=0`、69 个 loop 设备里 46 个已绑定、20 个空闲，预检走的是「有空闲直接挂」分支；
  同一次 `abox doctor` 还准确点出了那个用旧二进制启动、resolv.conf 无效的实例。
- `make push` 改为「推到 /sdcard → su 复制到同目录临时文件 → rename 覆盖 → md5 校验」，
  并修掉两类静默失败：adbd 在 root:root 0771 的 `/data/local/tmp` 里建不了文件却仍打印
  “1 file pushed”；以及实例正在执行旧二进制时 `cp` 报 Text file busy。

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

### 修复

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
