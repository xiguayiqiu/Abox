# Abox App

ABox 的 Android 伴侣应用：在手机上管理 abox 容器。基于 **Wails v3**（Go + WebView）
开发，界面遵循 **Google Material 3** 设计规范（M3 基线紫色方案、明暗双主题、
NavigationBar / Card / Chip / Switch / Dialog 等标准组件与排版比例）。

包名：`com.yiqiu.gycore.abox`（Gradle `applicationId`，即系统可见包名）。
注意 **Java namespace 必须保持 `com.wails.app`**：libwails.so 的 JNI 导出符号
（`Java_com_wails_app_WailsBridge_*`）在 wails v3.0.0 里由 cgo `//export` 硬编码，
改 Java 包会让 `WailsBridge.nativeInit` 找不到实现、启动即 `UnsatisfiedLinkError`。
`am start` 组件因此是 `com.yiqiu.gycore.abox/com.wails.app.MainActivity`。

App 不重复实现容器逻辑，所有操作都通过设备上的 **abox 二进制**（由
[../](ABox Go 项目) 编译产物，Magisk 模块或 `make push` 安装）以子进程方式执行，
并解析其 `-j` JSON 输出。

## 内置安装（Abox 安装卡片）

`make app` 构建时会把 `dist/abox-android-arm64` 与 `dist/abox-magisk-<version>.zip`
嵌入 App（`embed/`，已 gitignore）。欢迎页 / 状态页 / 设置页的「Abox 安装」卡片：

1. **先检查**（全部经 su 以 root 执行）：
   - Root 授权状态（`id -u`）
   - abox Magisk 模块是否已安装：`/data/adb/modules/abox`、`/data/adb/ap/modules/abox`
     （APatch）、`/data/adb/ksu/modules/abox` 等，含 `remove`/`disabled` 标记与
     `module.prop` 版本对比（App 内置 zip 版本不一致时提示"更新模块"）
   - Root 管理器类型（`magisk` / `apd` / `ksud`）
   - `/system/bin/abox`（模块）、`/data/adb/abox/bin/abox`（持久快速安装）与旧的
     `/data/local/tmp/abox` 是否存在
2. **再安装**：内置字节通过 **su 的 stdin 直接管道写入**（`cat > /data/adb/abox/bin/abox`，
   模块 zip 仍先落 `/data/local/tmp` 当中转），
   不依赖应用可写暂存目录，也不要求 root 读应用私有目录。
   - 快速安装 / Magisk 模块安装都会弹出**实时日志对话框**（`install:log` 事件）：
     逐步显示 su 解析、写入目标目录、每个安装器的探测与
     输出、最终结果；关闭后可用「安装日志」按钮回看。
   - Magisk 模块：依次尝试 `magisk --install-module` / `apd module install` /
     `ksud module install`，每种都带绝对路径兜底（APatch 的 `apd`、KernelSU 的 `ksud`
     通常不在应用进程 PATH 里，只 `command -v` 会探测不到）；都不可用则把 zip 放到
     内部存储 `Download/`，提示在管理器 App 里「从本地安装」。装完需重启，
     `/system/bin/abox` 进 PATH
   - 卸载模块：删除各管理器目录下的 `modules/abox`，重启生效

## 自带 e2fsprogs（ext4 磁盘创建/管理）

`abox img create/mkfs/rootfs/resize` 依赖真实 e2fsprogs（`mke2fs -d` 目录播种、`e2fsck`、
`resize2fs`、`debugfs`、`dumpe2fs`、`tune2fs`），stock Android 没有、busybox 的 `mke2fs`
不支持 `-d`。**这套工具现在打进 abox 本体**（`internal/e2fs` + go:embed），不再依赖 App：

- **构建**：仓库根 `make e2fsprogs` → `scripts/build-e2fsprogs.sh` 用 NDK 交叉编译
  e2fsprogs 1.47.4 静态 arm64 + armv7，产物既落 `dist/e2fsprogs-android-<arch>/`，
  也落 `internal/e2fs/data/<goarch>/` 供 embed；`make app` 依赖它。
- **生效**：设备上第一次跑 `abox img` 时把内置工具解包到 `$ABOX_HOME/e2fs`
  （默认 `/data/adb/abox/e2fs`），`mke2fs` 通过 `MKE2FS_CONFIG` 读随包的
  `mke2fs.conf`。所以快速安装 / Magisk 模块 / `adb push` 三种装法都能直接做磁盘。
- **查找顺序**：`ABOX_E2FSDIR` > abox 内置 > PATH。App 执行层仍会给每条 su/sh 命令前置
  `PATH=/data/adb/abox/bin:$PATH`（旧位置 `/data/local/tmp/abox/bin` 排后面兼容），
  那是 PATH 兜底，不再是必需条件。
- **安装卡片「e2fsprogs 工具集」行**：保留给两种场景——设备上还是不带内置工具的旧 abox，
  或你希望容器/其它命令也能直接用这些工具。一键写入 `/data/adb/abox/bin`，
  也可一键**卸载**（只删自带目录里的已知工具与 `mke2fs.conf`，目录空则 rmdir，
  不动系统/发行版里的 e2fsprogs）。
- **交叉编译踩坑（脚本已固化）**：`getrandom/getentropy`（API<28 无）退回 `/dev/urandom`；
  `hasmntopt`（glibc 专有）用 `#if defined(MNTOPT_RO) && defined(__GLIBC__)` 跳过；只构建
  需要的目标绕开 `e4defrag` 的 `SYNC_FILE_RANGE_*`；`e2fsck` 用 `e2fsck.static` 保证静态；
  **PT_TLS 对齐要抬到 64、PT_LOAD 抬到 16KB**，否则 Android 12+/16KB 页内核直接 SIGABRT
  （见 `docs/DEVELOP.md` 的「内置 e2fsprogs」）。

## 磁盘工具（容器页对话框）

`AboxService` 暴露 `ImgCreate / ImgMkfs / ImgRootfs / ImgResize / ImgInfo`
（对应 `abox img create/mkfs/rootfs/resize/info`）。容器页右上「磁盘工具」按钮打开对话框，
分「创建 / 注入 rootfs / 扩容 / 信息」四个 tab；创建好的 `.ext4` 可在「新建容器」里选作来源。
依赖上面的 e2fsprogs。

## 云仓库（images.linuxcontainers.org）

容器页「云仓库」按钮打开三级浏览器：发行版（品牌色圆形徽标）→ 版本 → 最新 arm 镜像详情
（架构/变体/构建/大小）。`CloudService` 抓取站点 Apache 目录列表，优先 `arm64`、退回 `armhf`，
解析 `default` 变体的最新构建，rootfs 直链为 `<build>/rootfs.tar.xz`。点「下载 rootfs」由 Go HTTP
拉流（自动跟随镜像站 302）经 su stdin 写入 `/sdcard/Download/Abox/rootfs/<name>.rootfs.tar.xz`
（root 视角 `/data/media/0/Download/Abox/rootfs/`），`cloud:progress` 事件驱动进度条；
下载完「用作 rootfs」回填到磁盘工具的注入源。

## 页面

| 页面 | 说明 |
| --- | --- |
| 欢迎页 | 首次启动引导：环境探测（`abox version` / `abox check -j`）、三步上手、完成后进主页 |
| 状态首页 | 运行概览、环境可运行性（check）、`abox doctor -j` 详细自检对话框、实例摘要、快捷操作 |
| 容器管理 | `abox ps -j` 列表、`abox status -j` 详情、新建（start，含目录浏览）、停止 / 强制停止 / 卸载（umount）、磁盘工具（e2fsprogs）、云仓库（下载 arm rootfs） |
| 终端 | xterm.js 连接 `abox -n <别名> shell <会话号>`，PTY（`script -qfc`）或管道模式，输出经 Wails 事件流式回传 |
| 设置 | abox 路径 / su 提权 / ABOX_HOME / 主题 / 默认网络与 DNS / PTY 开关，持久化为 JSON |

## 目录结构

```
main.go                 应用入口：服务注册、窗口、事件类型
aboxservice.go          容器与环境管理（exec abox 并解析 -j）
terminalservice.go      终端会话（PTY/管道 + terminal:data / terminal:exit 事件）
settingservice.go       设置读写、二进制探测、su 校验
runner.go               统一的 abox 子进程执行层（su -c 安全引用拼装）
frontend/               Vue 3 + Vite + TypeScript 前端
  public/style.css      Material 3 设计令牌与组件样式
  src/components/       五个页面视图 + MIcon
  src/store.ts          全局状态 / 主题 / snackbar
  bindings/             wails3 generate bindings -ts 产物（勿手改）
build/android/          Wails Android 工程（Gradle）
  scripts/gen-android-icons.sh  由 logo.svg 生成分层启动图标（make app 自动调用）
  app/src/main/res/mipmap-*     ic_launcher 全套：legacy / adaptive(bg+fg+mono) / round
```

## 启动图标

`scripts/gen-android-icons.sh` 从 `logo.svg` 现生成，不入库模板 W 图标：

- **Adaptive（API 26+）**：`background` = 对角渐变（#3D55E8→#6236CC→#1E1B4B），
  `foreground` = 玻璃盒子生物缩放 62% 居中（落在 66% 安全区内），
  `monochrome` = 白色轮廓，支持 Material You 主题图标
- **Legacy（API 21–25）**：logo 圆角板整图 48/72/96/144/192 五档 + 圆形蒙版变体
- 自查预览：跑完脚本后用 PIL 拼一张多尺寸 + 蒙版模拟图检查（见脚本注释）

## 开发

```bash
# 桌面调试（Linux，需 GTK4/webkit 依赖）
task dev

# 重新生成前端绑定（改了 Go 服务方法后）
wails3 generate bindings -ts

# 前端单独构建
cd frontend && npm install && npm run build
```

## 构建 Android APK

推荐在仓库根目录使用 Makefile（自动探测 SDK/NDK/JDK，产物落 `dist/`）：

```bash
make app          # release APK → dist/aboxapp-<version>.apk
make app-install  # adb install 到已连接设备
make app-dev      # 桌面调试模式
make app-clean    # 清理 App 中间产物
```

前置：Android SDK（platform 35、build-tools）、NDK r26+、JDK 17/21、`wails3` CLI、
`task`（`go install github.com/go-task/task/v3/cmd/task@latest`）。也可直接在
本目录调用底层任务：

```bash
export ANDROID_HOME=~/Android/Sdk
export JAVA_HOME=/usr/lib/jvm/java-21-openjdk
task android:build          # 只编译 Go 共享库 + 前端
task android:package        # 完整 release APK（arm64，默认）
```

## su 提权与自动探测

不同 Root 方案给普通应用的 su 入口不同，App 默认**自动探测**（结果缓存，设置保存时失效）：
依次尝试 `su`（PATH）、`/system/bin/su`、`/system/xbin/su`、`/debug_ramdisk/su`、
`/sbin/su`、`/data/adb/ap/bin/su`（APatch）、`/data/adb/ksu/bin/su`（KernelSU），
以 `id -u == 0` 判定可用。设置里可手动指定 su 路径覆盖探测；「测试授权」会显示
实际生效路径与探测记录。root 不可用时，安装卡片仍展示已获得的部分状态 +
「查看诊断」（suProbeLog），而不是空白页。

## 设备要求

- 已 Root 的 Android（Magisk / APatch / KernelSU），首次执行 abox 会弹 Root 授权
- 设备上已安装 abox 二进制（推荐 `make module-install` 装成 `/system/bin/abox`）
- App 本身不需要联网，也不修改系统

## 更新记录

v0.2-beta（对应 abox 本体版本 `v0.2-beta`）。abox 本体的变更见仓库根的 [LOG.md](../LOG.md)。

### 新增

- **Abox App（`Abox-app/`）**：基于 Wails v3（Go + WebView）的 Android 伴侣应用，界面遵循
  Material 3 设计规范。App 不重复实现容器逻辑，全部通过设备上的 abox 二进制子进程执行并
  解析 `-j` 输出（su 提权）。App **内置 abox arm64 二进制与 Magisk 模块 zip**（`make app`
  构建时自动从 `dist/` 嵌入 `Abox-app/embed/`）：安装卡片先检查 root 授权、模块是否已安装
  （`/data/adb/{,ap/,ksu/,apatch/}modules/abox`，含禁用/待移除与版本对比），再提供
  「快速安装到 /data/adb/abox/bin/abox（免重启，v0.2-beta 起不再用会被开机清理的 /data/local/tmp）」与「安装/更新/卸载 Magisk 模块（需重启）」，
  模块自动安装依次尝试 `magisk --install-module` / `apd` / `ksud`（每种都带绝对路径兜底，
  APatch/KernelSU 的二进制不在应用 PATH 里），都不认时把 zip 放到
  内部存储 Download/ 提示手动安装。快速安装 / 模块安装都会弹出实时日志对话框
  （`install:log` 事件：su 解析、zip 就位、每个安装器探测与输出、最终结果），
  关闭后可用「安装日志」回看。页面：欢迎引导、状态首页（check/doctor）、容器管理
  （ps/status/start/stop/umount）、容器终端（xterm.js + PTY/管道，`shell` 会话流式事件）、
  设置（二进制路径、su、ABOX_HOME、主题、默认网络/DNS）。构建：`make app`（APK 落 `dist/`）、
  `make app-install`、`make app-dev`、`make app-clean`，详见 `Abox-app/README.md`。
  su 入口自动探测（PATH `su` → `/system/bin/su` → `/data/adb/ap/bin/su` 等 7 个候选，
  以 `id -u == 0` 判定，APatch 设备常见只有绝对路径可用）；探测失败时安装卡片
  仍显示部分状态与「查看诊断」日志，不再只有一句「无法读取设备状态」。
  包名 `com.yiqiu.gycore.abox`（applicationId；Java namespace 保持 `com.wails.app`，
  libwails.so 的 JNI 导出符号按它硬编码，改包会启动即 UnsatisfiedLinkError）；
  启动图标由 `Abox-app/scripts/gen-android-icons.sh` 从
  `logo.svg` 分层生成（adaptive 渐变背景+安全区前景+monochrome、legacy 五档与圆形变体），
  `make app` 自动执行，不再是 Wails 模板的 W 图标。
- **App 自带 e2fsprogs 工具集**：新增 `scripts/build-e2fsprogs.sh`，用 NDK 交叉编译
  e2fsprogs 1.47.4 的静态 arm64 二进制（`mke2fs/e2fsck/resize2fs/tune2fs/debugfs/dumpe2fs`
  + `mke2fs.conf`），产物落 `dist/e2fsprogs-android-arm64/`。`make e2fsprogs` 目标触发，
  `make app` 依赖它并嵌入 `Abox-app/embed/e2fs/`。安装卡片新增「e2fsprogs 工具集」行：
  一键经 su stdin 写入 `/data/adb/abox/bin`；同样可**一键卸载**（`UninstallE2fs`
  只删自带目录里的已知工具与 `mke2fs.conf`，目录空则 rmdir，不动系统/发行版里的 e2fsprogs，
  卸载后复核 `E2fsStatus`）。
  执行层给所有 su/sh 命令前置 `PATH=/data/adb/abox/bin:$PATH`（旧位置兼容排在后面），让 abox 的
  `exec.LookPath` 找到自带工具，`abox img`/`abox doctor` 在设备上即可用。
  交叉编译踩到的 bionic 坑已在脚本里固化：`getrandom/getentropy`（API<28 无）强制退回
  `/dev/urandom`、`hasmntopt`（glibc 专有）用 `#if defined(MNTOPT_RO) && defined(__GLIBC__)`
  跳过只读挂载检测、只构建需要的目标以绕开 `e4defrag` 的 `SYNC_FILE_RANGE_*`、
  `e2fsck` 用 `e2fsck.static` 保证静态。
- **容器页「磁盘工具」对话框**：`AboxService` 暴露 `ImgCreate/ImgMkfs/ImgRootfs/ImgResize/ImgInfo`
  （对应 `abox img create/mkfs/rootfs/resize/info`），UI 分「创建 / 注入 rootfs / 扩容 / 信息」
  四个 tab，创建后可直接在「新建容器」里选作来源。依赖上面的 e2fsprogs。
- **容器方案（一键启动）**：新增 `ProfileService`，把 name+来源+kind/net/dns/shares 存成可复用
  方案（`profiles.json`，在应用数据目录）。新建对话框默认勾选「保存为方案」；容器页新增
  「已保存方案」列表，每项一键「启动 / 编辑 / 删除」，解决"每次都要重填表单才能启动"。
  运行中的方案按钮自动变「停止」并显示状态 chip。
- **终端设置（设置页新增「终端」分组）**：`Settings` 增加 `termFontSize/termFontFamily/termTheme/
  termCursorBlink/termScrollback/termBell`；设置页可配 字号（滑块）、字体族、配色主题（跟随/深/浅）、
  光标闪烁、响铃、回滚行数；TerminalView 读取这些初始化 xterm，并在设置变化时实时套用。
- **版本更新检查（走 GitHub Releases）**：新增 `UpdateService`，从
  `api.github.com/repos/xiguayiqiu/Abox/releases`（依次经 gh-proxy.com / ghproxy.net /
  mirror.ghproxy.com / 直连兜底）拉发布列表；`Check` 比对当前 abox 版本给出是否有更新，
  `Changelog(tag)` 返回该 release 的发布说明，`Download(tag)` 取资产（优先 .apk，其次模块
  zip / arm64）经代理下载到 `/storage/emulated/0/Download/Abox/`，`update:log` 事件驱动进度。
  设置页新增「版本更新」卡片：检查、查看各版本发布说明、一键下载。
- **Android 工具条美化**：顶部 app bar 改为 logo + `Abox` 主标题 + 当前页副标题的双行品牌，
  去掉与底部导航重复的设置齿轮，加状态栏安全区与轻微阴影。
- **使用指南按真实 `abox --help` 重构**：`GuideView.vue` 六步内容对齐 CLI 实际用法
  （img create/mkfs/rootfs 的 `-o/--reformat`、start 的 `-i/-r/--net/--shell/--wait`、
  enter/shell/exec 区别、ps -a -j、status -j、stop --keep/--force、umount --force），
  新增「命令速查」tab 列出全部分组命令；说明两种来源（image 需 loop+e2fsprogs / dir 都不需）
  与网络语义（省略 --net 只有 lo / 裸写共享 Android 栈）。
- **命令调用对齐**：`StartRequest` 补 `shell` 字段，`AboxService.Start` 传 `--shell`；
  新建容器表单加「交互 shell」输入，方案保存/回填一并带上。
- **通用路径选择器 `PathPicker.vue`**：所有需要填路径的地方都加了「导入/浏览」按钮（复用 `ListDir`）：
  新建容器来源（目录或 .ext4）、磁盘工具的输出目录/rootfs 源/目标磁盘/信息路径、设置页的 abox 路径 /
  su 路径 / ABOX_HOME。按目标类型过滤可选文件（`ext4`/`rootfs`/`dir`/`image`/`any`），目录类支持
  「选择当前目录」。替换了原先容器页内嵌的浏览对话框。
- **云仓库（images.linuxcontainers.org）**：容器页新增「云仓库」按钮，`CloudService`
  抓取站点目录（发行版 → 版本 → 解析最新 arm64 构建，优先 arm64 退回 armhf），
  `Download` 用 Go HTTP 拉流经 su stdin 写入 `/sdcard/Download/Abox/rootfs/<name>.rootfs.tar.xz`
  （root 视角 `/data/media/0/Download/Abox/rootfs/`，先 mkdir -p），全程 `cloud:progress`
  事件驱动进度条；下载完可「用作 rootfs」直接回填到磁盘工具注入源。发行版列表用
  `distroBrand.ts` 的品牌色圆形徽标（AL/al/Ar/De…）。设备实测发行版/版本/镜像解析均正常
  （HTTP 自动跟随镜像站 302 重定向）。
- 容器页工具条改为图标按钮（云仓库/磁盘工具/刷新），配合 `.btn` 的 `white-space: nowrap`
  解决窄屏下「云仓\n库」「磁盘工\n具」折行；build 名展示做 URL 解码（`%3A`→`:`）。
- **云仓库发行版改用官方 logo**：内嵌 `frontend/src/distroLogos.ts`（Simple Icons 矢量路径 +
  品牌色，CC0-BY 4.0，18 个发行版：almalinux/alpine/archlinux/centos/debian/fedora/freebsd/
  gentoo/kali/mint/netbsd/nixos/opensuse/openwrt/rockylinux/slackware/ubuntu/voidlinux），
  白底圆形徽标渲染真实矢量标；无收录的（alt/amazonlinux/busybox/cachyos/devuan/openeuler/plamo）
  回退品牌色字母徽标 `distroBrand.ts`。设备实测官方 logo 正常显示。

### 变更

- **App「快速安装」不再写 `/data/local/tmp/abox`**：改成 `/data/adb/abox/bin/abox`，
  写完删掉旧位置的同名文件（只删文件，不动目录），并尽力在 PATH 目录里补软链接，
  让 `su -c abox` 立刻可用。二进制候选保留旧路径，且每次都会真跑一次 `abox version`
  再采信设置里记住的路径——路径已被清理时自动重新探测。

### 修复

- 终端连接崩溃 `panic: assignment to entry in nil map`：`TerminalService.Open` 往 `t.sess`
  写会话时该 map 从未初始化。改为在加锁段内惰性初始化。设备实测连接不再 panic。
- 状态页版本号显示成 `@@VER@@`：批量 `Info()` 用标记切分时没剥掉首个 `@@VER@@` 前缀。
  修正 `splitMarks`，设备实测徽章正常显示 `v0.1-beta`。
- 终端连接"闪退"：xterm 容器用 `v-if="termId"` 挂载，连接时元素尚未就绪导致 `term.open`
  时机不稳、视图空白。改为容器常驻（`v-show`/`visibility`）+ 未连接时覆盖引导层，
  `fit()` 失败延迟重试一次；设备实测连接不再空白/崩溃。
- 设置里 Magisk 模块版本显示双 `v`（`vv0.1-beta`）：版本串本身带 `v`，模板又加 `v`。
  新增 `ver()` 规范化（恰好一个前导 v），InstallCard 各处改用。
- 已保存方案卡片：运行中的实例按钮从「启动」改为「停止」（按 `instState` 判断），
  并显示运行状态 chip。
- 消息净化：App 无原生 Toast，但底层原始错误文本（`Binding call failed/panic/net::` 等）
  会经 snackbar 露出、形似系统弹窗。`toast()` 统一净化成友好中文，`main.ts` 加全局
  unhandledrejection/error 兜底，杜绝系统风格错误弹窗，全部走 App 内消息。
- 云仓库下载失败：`Download` 里把 `Latest()` 进程内返回的 `CloudImage` 结构体按
  `map[string]any` 断言 → 恒失败、URL 为空报 `unsupported protocol scheme`。改为按具体类型取值。
- 云仓库下载落盘路径：`/data/media/0/Download/...` 下 su 能 mkdir 但创建文件被 SELinux 拒
  （`Permission denied`）。改用 FUSE 挂载点 `/storage/emulated/0/Download/Abox/rootfs/`
  （实测 su 可写），UI 文案同步。
- 所有弹窗点遮罩空白处会误关闭：去掉各 `dialog-scrim` 的 `@click.self`，改为只经按钮关闭；
  容器详情对话框补上「关闭」按钮。云仓库标题「云仓库」折行：头部改为标题行 + 副标题分行。
- **全部弹窗接入 Android 返回手势**：新增 `useDialogBack(open, close)`（store.ts，基于
  history pushState/popstate 栈），接入全部 8 个对话框（容器详情/新建/磁盘工具、路径选择器、
  云仓库、doctor、安装日志、重启提示）；返回手势关闭最上层弹窗，按钮关闭时消费对应 history 记录。
  磁盘工具对话框底部另加「退出」按钮。
- **页面级返回手势**：App.vue 用同一 `useDialogBack` 栈接管 tab——不在「状态」页时，返回先回
  状态页；与弹窗栈共用，LIFO 正确（先关弹窗，再回状态页，再交系统退出）。全 APP 返回手势打通。
- `box` 图标路径其实是甲虫形（bug_report），容器空状态看着像虫子。换成归档盒图标，并新增
  `disk`（存储/磁盘阵列）图标，用于容器/状态页空状态与磁盘工具按钮。
- 系统级 Root 授权 toast 刷屏：App 代码没有原生 `alert/confirm`，用户看到的"系统 message 弹窗"
  实为 APatch/Magisk 每次 `su` 调用弹的系统提示。App 曾频繁 spawn su（`Info()` 一次约 5~8 次：
  detect 逐候选探测 + version + check + ps）。现改为：探测到的 abox 路径持久化到设置（不再每次
  启动重复探测），`Info()` 合并为单次 su 调用（`version`/`check -j`/`ps -j` 用标记一次取回）。
  稳态下打开状态页只 1 次 su，系统授权弹窗随之大幅减少。
- 安装日志对话框只显示标题、后端 `install:log` 一条不进：Go `EventManager.Emit` 在
  **单参数**时把负载直接作为 `ev.data`（不是数组），前端却按 `ev.data[0]` 取 → 恒为
  undefined，被 session 过滤丢弃。改为兼容两种形状的 `eventPayload(ev)`。同样的 bug 也
  影响容器终端的 `terminal:data`/`terminal:exit`（输出不刷新），一并修好。
- 欢迎页「开始使用」点击无反应：`finish()` 之前是 fire-and-forget 调用 `saveSettings`，
  一旦 `SettingsService.Set` 的 Promise reject 就静默失败（既不进主页也不弹 toast）。
  改为**先乐观置 `welcomeDone=true` 立即进主页**，持久化 best-effort 并 `.catch` 弹提示；
  `saveSettings` 内部也补 try/catch，设置页保存同样不再静默吞异常。
- 安装报「找不到可写的应用缓存目录」：原先把内置字节先写进应用暂存目录再 `su cp`，
  但 Android 上 `TMPDIR`/`/tmp`/`.` 都不可写。改为**通过 su 的 stdin 直接管道写入**
  `cat > /data/local/tmp/abox(-module.zip)`，不再依赖任何可写暂存目录，也不要求 root
  读应用私有目录。顺带把设置落盘路径改为移动端用 `Mobile.StoragePath()`（应用私有
  files 目录），并惰性解析，避免 `main()` 早期 bridge 未就绪导致设置存不进。
- 状态首页顶部概览卡片重做：原三列 `space-around` 在窄屏把数字挤成"00"、版本串（含
  构建时间戳）撑爆布局。改为 M3 hero 卡——`Abox` 标题 + 精简版本徽章（只取 `v0.1-beta`），
  下方 `运行中 / 已登记 / 可运行` 三列带彩色状态圆点与分隔线，数字用 tabular-nums 对齐。
- 状态首页「环境 / 实例 / 快捷操作」三卡片排版重做：环境行从「右对齐长值折行」改为
  标签列 + 左对齐值，支持来源/网络模式渲染成 chip 组，建议命令用等宽代码块；实例空状态
  从巨大图标换成带圆形图标容器 + 标题 + 副标题 + 填充按钮的卡片；快捷操作去掉满屏内联样式，
  统一 `.qa-item` 图标容器与 chevron。
- 容器 / 终端 / 设置三页排版统一打磨（共享样式加 `.empty-card`/`.page-toolbar`/`.inst-card`/`.set-card`）：
  容器页顶部工具条规整（分段+磁盘工具+刷新）、实例卡片加左侧状态色条 + 名称/状态 chip +
  等宽来源省略 + chip 组 + 右侧 chevron、空状态复用圆形图标卡片；终端页把裸 select 包成带图标的
  picker、会话号并入字段框、加「已连接 · PTY/管道」状态条、发送按钮改主色圆钮；设置页改成
  分组卡片（`执行方式` 等小节标题 + 开关行标题/副标题 + 行间分隔线），主题选择从 chip 换成
  全宽分段按钮，并修好「关于」卡片缺失的闭合标签。
- 深色主题绿色状态 chip（已授权/已安装/存在/可运行）文字看不见：`.chip-running`/`.chip-ok`/
  `.check-ok` 误用 `--m3-on-success`（深绿，配实心绿底用）压在同为深绿的 `--m3-success-container` 上。
  按 M3 补 `--m3-on-success-container`（浅 `#1e4607` / 深 `#b8f2a3`）并改用，设备实测文字可读。
- 开关（`.m3-switch`）不像 Material 3：选中态缺了 M3 标志性的滑块对勾，深色下就是浅紫底 + 深紫圆块，
  突兀。补上选中态滑块内的 primary 色 CSS 对勾（`::before` 旋转边框），未选中 16px / 选中 24px 滑块、
  按下加宽等 M3 交互一并做齐，桌面实测对勾清晰。
- 暗色下状态页「快捷操作」的图标圆底与右侧箭头几乎看不见：圆底 `surface-container-high` 与卡片近同色。
  改用带色调的 `secondary-container` 圆底 + `on-secondary-container` 图标色，箭头加 `on-surface-variant`
  明确色；危险项用 `error-container`。设备暗色实测清晰。
- 指南页头部没有 logo（暗色下"看不见"）：给 `guide-bar` 加上 `logo.svg`（自带紫色渐变底板，明暗皆显），
  圆角 + 阴影，置于返回按钮与标题之间。
- 磁盘工具对话框排版重做 + 分段按钮折行修复：`.segmented button` 加 `white-space: nowrap`，
  对话框里 tab 改全宽等分（创建/注入/扩容/信息，不再折成两行）；字段用 label + help 两行式；
  开关行标题单行、`--mkfs`/`--force`/`--reformat` 参数作 mono 小字提示另起，滑块右对齐带对勾。
