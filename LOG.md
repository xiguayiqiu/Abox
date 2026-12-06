# 更新日志

本文件记录 abox 每个版本的变化。只列用户可感知的变化与影响使用/构建的决策，
实现细节请看代码与提交历史。版本号唯一来源是 `cmd/abox/main.go` 的 `const VERSION`。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

---

## [0.2-beta] - 2026-12-06

> Abox App（伴侣应用，`Abox-app/`）自身的变更不记在这里，
> 见 [Abox-app/README.md](Abox-app/README.md) 的「更新记录」。

### 新增

- **e2fsprogs 内置进 abox 本体**：新增 `scripts/build-e2fsprogs.sh`（NDK 交叉编译 1.47.4 的静态 arm64/armv7）与 `internal/e2fs`，把这些工具用 `go:embed`
  按 GOARCH 打进 abox（`internal/e2fs/data/{arm64,arm}`），第一次用到时解包到
  `$ABOX_HOME/e2fs`（`ABOX_E2FSDIR` 可覆盖），查找顺序 `ABOX_E2FSDIR` > 内置 > PATH。
  效果：`make module` 刷完、或者 `adb push` 单个二进制，`abox img create/mkfs/rootfs/resize`
  就能用——不再依赖 Android toolbox/busybox 的任何 mkfs，也不需要先让 App 装工具集。
  `make e2fsprogs` 现在同时产 arm64 与 armv7 两份；`make module`、`make dist` 依赖它，
  `scripts/build-module.sh` 会校验二进制里真的 embed 进了工具（确需打包空版本时
  `ABOX_ALLOW_NO_E2FS=1` 跳过）。走内置 mke2fs 时用 `MKE2FS_CONFIG` 指向随包的
  `mke2fs.conf`，避免不同设备的默认特性漂移；PC（amd64 等）构建不内置，继续用
  发行版的 e2fsprogs。`abox doctor` 会说明当前用的是哪一份（内置版本/目录，还是 PATH）。
- **Magisk 模块开机脚本 `service.sh`**：magic mount 之外的 PATH 兜底。只在 root shell 里
  `command -v abox` 拿不到、而 `/data/adb/abox/bin/abox` 存在时，才把它软链接进
  `/sbin` 或 `/debug_ramdisk`（两者都是 tmpfs，所以每次开机重跑一次）。模块正常工作时
  这个脚本什么都不做，避免和 `/system/bin/abox` 互相覆盖。`update-binary` 会给它补
  `chmod 0755`。
- **模块产物名带 `magisk` 段**：`make module` → `dist/abox-magisk-v<版本>.zip`
  （原来是 `abox-module-v<版本>.zip`），`make module-install` 推的临时文件名同步改成
  `dl-abox-magisk.zip`。
- **`abox check` / `abox doctor` 彩色输出**（`internal/cli/color.go`）：通过绿、警告黄、
  不通过红，项名加粗，建议与「← 只影响磁盘方式」这类注释暗色；结论行的计数按级别上色，
  零计数走暗色避免抢注意力。开关顺序是 `ABOX_COLOR=1/0` 显式覆盖 > `NO_COLOR` 或
  `TERM=dumb`/空 > 标准输出是不是终端——最后这条保证 App 抓 `-j`、`abox check | tee`
  拿到的永远是干净文本（`-j` 分支根本不走着色）。同时修了两个渲染问题：`info` 级别的项
  之前打成空标记 `[]`；项名改按可见宽度补齐，「命名空间」这类中文名不再把表格推歪。
- **loop 绑定后校验真实读写**：`bind()` 成功后立刻从 loop 节点读 4KB，读不出来（EIO）
  就换下一个设备；全部失败时返回专门的 `ErrIOBlocked`。新增 `loopdev.SelfTest(dir)` 做
  「1M 探针文件 → 绑定 → 读 → 释放」的端到端自检，`abox check` 与 `abox doctor` 都会跑
  （非 root 时标成未自检）。原因：一加 NE2210（`5.10.236-android12`，`/data` 是 f2fs +
  `inlinecrypt` + dm-default-key 全盘加密）上 loop **能绑但每个 bio 都 EIO**，设备数量、
  sysfs、`losetup -a` 看着全正常。现在 `check` 直接报「能绑定但内核读写返回 I/O error」，
  结论里的来源方式只剩 `rootfs 目录`，照抄命令换成 `abox start -r`；`start` 也不再甩那句
  误导的「内核可能没有 ext4 或 loop 模块」，而是说清要么内核不让 loop 叠在加密文件上（走
  目录模式），要么镜像坏了（`img mkfs` 重建），并保留底层错误。
- **loop 分配改走 loop-control 四级链路**：`abox start` 需要设备时按
  `LOOP_CTL_GET_FREE` → `LOOP_CTL_ADD` 扩容 → 回收失效绑定（`LOOP_CLR_FD`）→ 扫描已有节点
  的顺序拿槽位，不再把 128 个节点试完才回一句 `device or resource busy`。
  「原厂机型 loop 被 APEX 占满」在 `max_loop=0` 的动态内核上由第 2 步直接解决；
  固定池子的内核靠第 3 步把崩溃/断电/镜像改名留下的僵尸绑定腾回来。
  `LOOP_CTL_GET_MAX`（0x4C83）x/sys 没定义，本地补上；`Status` 增加 `Ctl/Limit/Zombies`
  三个字段，`abox doctor`/`abox check` 会说明池子上限、动态与否、有多少槽位可以回收。
  需要 root 的链路补了用例（`internal/loopdev/loop_root_test.go`：僵尸回收往返、
  Attach/Detach 往返、池上限），非 root 自动跳过；已在真机（arm64，46 个 loop / 42 个被占用）
  跑通。详见 `docs/DEVELOP.md` 的「loop 分配：loop-control 优先」。

### 变更

- **README 顶部加技术徽章**：开源协议（GPL-3.0，链到 `LICENSE`）、版本、语言与形态
  （Go 1.27 / `CGO_ENABLED=0` 单个静态二进制 / 运行在已 Root 的 Android 与 Linux）、
  技术栈（Cobra、`golang.org/x/sys`、内置静态 e2fsprogs 1.47.4、Magisk/APatch/KernelSU、
  App 侧 Wails v3 + Vue 3 + TypeScript）。都是 shields.io 静态徽章，不依赖仓库是否有
  release 或 CI —— 同时说明「没有 CI/覆盖率徽章」的原因与实际验证手段。
- **日志分工**：`LOG.md` 只记 abox 本体（CLI / 守护进程 / Magisk 模块 / 构建），
  Abox App 的新增、变更与修复移到 [Abox-app/README.md](Abox-app/README.md) 的「更新记录」。
- **版本升到 `v0.2-beta`**（唯一来源 `cmd/abox/main.go` 的 `VERSION`）：Magisk 模块
  `versionCode` 从 00100 变成 00200，模块包名随之变成
  `dist/abox-magisk-v0.2-beta.zip`，`make module-install` 与 App 内嵌的 zip 都用这个名字。
- **README 明确两件事**：① 新增「磁盘模式的实测与取舍」，列出 loop 挂载试过的全部手段
  （`GET_FREE`/`ADD`/`GET_MAX` 扩容、失效绑定回收、设备号与 devtmpfs 竞态兜底、绑定后读校验、
  避开 `AUTOCLEAR`、内置 e2fsprogs），以及**没有实现**的两条路——`FS_IOC_ADD_ENCRYPTION_KEY`
  注入密钥（实测这台机器上镜像文件没有按文件加密策略、`.fscrypt` 密钥本来就在 keyring、
  换成 tmpfs 依旧 EIO，故无着力点；且不该由工具去取 vold 保管的密钥）与 overlayfs 叠加
  （userspace 挂载一律 `EOPNOTSUPP`，f2fs 没开 `nfs_export` 也过不了检查，且 overlay 本来就
  挂不了镜像文件）；可行但没做的只剩 `CONFIG_DM_USER`。② 声明 **`abox img` 磁盘模式可能在
  正式版废弃/移除**，主推 rootfs 目录（依赖 loop、要多带 6.9MB 工具、不能缩容、盘内内容对
  宿主不可见），并给出迁移做法。
- **状态目录默认值迁到 `/data/adb/abox`**：`inst.Home()` 优先级变成 `ABOX_HOME` >
  `/data/adb/abox`（有 `/data/adb` 就当是 Android）> `/data/local/tmp/abox`（是 Android
  但没有 `/data/adb`，doctor 会警告）> `~/.abox`。实例状态、磁盘的推荐存放位置、内置
  e2fsprogs 的解包目录（`$ABOX_HOME/e2fs`）都跟着挪。
- **`make push` 默认推到 `/data/adb/abox/bin/abox`**（原来推 `/data/local/tmp/abox/bin`），
  `--dir` 仍可覆盖。
- **`abox doctor` 新增两条判断**：状态目录落在会被清理的位置时警告；旧 `/data/local/tmp/abox`
  里还留着 instances / `*.ext4` / e2fs 时给出可照抄的 `mv` 搬迁命令。
- 帮助与示例里的设备路径统一改成 `/data/adb/abox`（`--help`、`img`/`start`/`doctor` 示例、报错提示）。
- **`make module` / `make dist` 现在依赖 `make e2fsprogs`**（需要 NDK）：模块里的 abox 必须
  自带工具，否则刷到 stock 设备上照样做不了盘。模块 zip 从 5.1MB 涨到 11MB（两个架构各自
  带一份 e2fsprogs）。确实要打包不带工具的版本：`ABOX_ALLOW_NO_E2FS=1 make module`。
- **`scripts/build-e2fsprogs.sh` 的产物多落一处**：除 `dist/e2fsprogs-android-<arch>/` 外，
  同时写入 `internal/e2fs/data/<goarch>/`（go:embed 的输入，已 gitignore，`make clean` 不清）。
  armv7 也补上了：NDK 的 32 位 wrapper 叫 `armv7a-linux-androideabi<api>-clang`，
  没有 `arm-linux-androideabi<api>-clang`。

### 修复

- **`img mkfs` 把整盘写实，不像 PC 上按需占用**：`mke2fs` 之前带的是
  `-E lazy_itable_init=0,lazy_journal_init=0`，格式化时就把全部 inode 表和日志零写进去。
  真机（arm64，f2fs）实测 2G 盘：`lazy=0` 实占 67344 KB，`lazy=1` 只占 1748 KB，
  而且挂载 25 秒后仍是 1748 KB（内核的 ext4lazyinit 没有立刻把它补满）。
  现在 `Mkfs` 与 `BuildRootfs` 统一用 `lazy_itable_init=1,lazy_journal_init=1`。
  旧版 abox 做出来的盘不会自动变稀疏（`/data/local/tmp/alpine.ext4` 就是 1G 实占 33MB）。
- **`img info` 的「已用」被当成磁盘被写满**：那个数字是 ext4 的元数据记账（inode 表 + 日志），
  空盘也能报 100M+，和文件真实占用完全是两回事。现在 `Show`/`img info` 同时给出
  逻辑大小与实占（`st_blocks`），稀疏/写满都会标明，差距大时补一行解释；
  `img create` 在目标文件系统不吃空洞时（fuse、`/sdcard`）当场说明会立刻占满标称大小。
- **NE2210 上 loop 挂不上的根因定位（并否掉了两个候选方案）**：真机测下来是
  「userspace 新建的 loop 不出数据」——开机时 apexd 绑的 loop 读得好好的，我们绑的
  每个 bio 都 EIO；镜像放 tmpfs 也一样，所以与 fscrypt 密钥无关（`FS_IOC_GET_ENCRYPTION_POLICY`
  回 ENOTTY、`/proc/keys` 里 `.fscrypt` 密钥本来就在，`ro.crypto.metadata.enabled=true`
  说明是元数据加密而非 per-file FBE），注入密钥那条路没有着力点。
  overlayfs 叠加同样试过：`mount -t overlay` 从 userspace 一律 `EOPNOTSUPP`
  （tmpfs/ramfs/bind 都正常），且 `/data` 的 f2fs 没开 `nfs_export` 也过不了 overlay 的
  文件系统检查。完整实验表见 `docs/DEVELOP.md`。
- **`loopdev.SelfTest` 每次都漏一个绑定**：读写校验失败时只返回错误、没解绑，设备上连跑
  25 次 `abox check` 就积了 25 个「绑着但没人用」的 loop 设备（`losetup -a` 里全是
  `loop-probe.img`），反而把池子占满。现在 `verifyIO` 失败会顺手 `LOOP_CLR_FD`。
  真机复验：跑 3 次 `check` 绑定数 48 → 48，探针文件无残留。
- **新建 loop 设备后 mknod 报 `file exists`**：devtmpfs 会在设备注册后异步补建
  `/dev/block/loopN`，和 abox 的 `mknod` 抢同一个路径，抢输就直接失败、这个设备等于白建。
  现在遇到 `EEXIST` 会回头确认节点的设备号：对得上就用内核建的那个，对不上（早期版本
  留下的错号节点）才删掉重建，最多试 3 次。真机用例（`TestReclaimZombieBinding`）能稳定复现。
- **`LOOP_CTL_REMOVE` 拆不掉僵尸绑定**：内核在 `lo_state == Lo_bound` 时对该 ioctl 直接回
  `EBUSY`，哪怕后端文件早就没了，所以「回收」不能只靠 REMOVE，必须先 `LOOP_CLR_FD` 解绑
  再把序号当空闲设备复用。另外 `LOOP_CONFIGURE` 不填 `Info.File_name` 时，`losetup -a`
  与回收判据只能看到「绑着但说不出文件」的设备——现在绑定会把镜像路径写进内核
  （走 `LOOP_SET_FD` 兜底时补一次 `LOOP_SET_STATUS64`，且先读回原信息避免清掉 offset/flags）。
  回收前先查 `/proc/mounts`：OTA 后常见「文件已删除但文件系统仍挂着」，这种看着像僵尸的设备不能拆，
  内核 EBUSY 只是最后一道保险。`lo_file_name` 只有 64 字节，真机验证时长路径会被截断，因此判据以 sysfs
  `backing_file`（会标 ` (deleted)`）为准，名字疑似被截时一律不回收。
- **重启之后 abox 就消失了**：Android 11+ 会在开机（以及文件闲置一段时间后）清理
  `/data/local/tmp`，而旧版的二进制（App 快速安装）和默认状态目录都在那里——刷完模块只装了
  `/system/bin/abox` 的设备不受影响，但用快速安装 + `/data/local/tmp/abox` 存状态/磁盘的，
  重启后 `abox` 命令和实例一起没。现在二进制与状态目录都迁到 `/data/adb/abox`（见上面「变更」），
  模块的 `service.sh` 负责开机补 PATH，`doctor` 负责把旧目录里的东西指出来。设备实测：
  `/data/adb/abox/bin/abox` 在 su 域可执行，`abox doctor` 报「旧状态目录 /data/local/tmp/abox
  里还有内容」并给出 mv 命令。
- **自带 / 内置的 e2fsprogs 在 Android 12+ 上根本执行不了**：NDK r26 静态链出来的
  `mke2fs` 只有 `PT_TLS p_align=8`，bionic 加载器直接 abort
  （`executable's TLS segment is underaligned: alignment is 8, needs to be at least 64
  for ARM64 Bionic`），设备上表现为 `abox img mkfs` 收到 SIGABRT。之前 App 写入
  `/data/local/tmp/abox/bin` 的那批工具是同一个链接结果，也就是说这条路一直没真跑通。
  NDK 默认走 emulated TLS（`__thread` 变量变成 `__emutls_v.*` 数据符号，根本不产生
  `.tbss`），链接期塞对齐用的变量抬不动，于是新增 `scripts/fix-e2fs-phdr.py` 直接把
  program header 的 `PT_TLS.p_align` 抬到 64（只改对齐、不动布局，成员相对偏移不变）。
  顺带补 `-Wl,-z,max-page-size=16384` 让 `PT_LOAD` 对齐到 16KB，兼容 Android 15+ 的
  16KB 页内核。三个坑一起记着：`e2fsck.static` 用的是 `LDFLAGS_STATIC` 而不是
  `LDFLAGS`，两处都要覆盖；换 `LDFLAGS` 不会让 make 觉得目标过期，必须先删旧产物；
  这些 flag 只给最终 6 个工具，塞进全局 `LDFLAGS` 会连带炸掉源码树里 check/test 程序的链接。
  构建脚本现在逐个数校验 `静态 / TLS / LOAD 对齐`，不达标直接失败。
  设备实测（arm64，一加）：`abox img create --mkfs` / `rootfs` / `resize` / `info` 全通过，
  `abox doctor` 显示 `abox 内置 e2fsprogs 1.47.4（arm64），解包在 /data/local/tmp/abox/e2fs`。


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
