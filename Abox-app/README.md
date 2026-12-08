# Abox App（旧版框架）

> **主程序已重构为 Kotlin 原生**（Jetpack Compose + Material 3），在仓库的
> [`../Abox-app-android/`](../Abox-app-android/README.md)：`make app` / `make app-install` 现在构建的是原生版。
> 本目录保留到原生版功能对齐为止，用于对照行为与验证旧设备，构建走 **`make app-old`** /
> **`make app-old-install`**（产物 `dist/aboxapp-wails-<版本>.apk`，与原生版同一个 applicationId，会互相覆盖安装）。

ABox 的 Android 伴侣应用：在手机上管理 abox 容器。基于 **Wails v3**（Go + WebView）
开发，界面遵循 **Google Material 3** 设计规范（M3 基线紫色方案、明暗双主题、
NavigationBar / Card / Chip / Switch / Dialog 等标准组件与排版比例）。

包名：`com.yiqiu.gycore.abox`（Gradle `applicationId`，即系统可见包名）。
注意 **Java namespace 必须保持 `com.wails.app`**：libwails.so 的 JNI 导出符号
（`Java_com_wails_app_WailsBridge_*`）在 wails v3.0.0 里由 cgo `//export` 硬编码，
改 Java 包会让 `WailsBridge.nativeInit` 找不到实现、启动即 `UnsatisfiedLinkError`。
`am start` 组件因此是 `com.yiqiu.gycore.abox/com.wails.app.MainActivity`。

App 不重复实现容器逻辑，所有操作都通过设备上的 **abox 二进制**（由
[../](ABox Go 项目) 编译产物，App 的「Abox 安装」卡片装到 `/data/local/abox/bin/abox`，
或仓库根 `make push` 手工推）以子进程方式执行，并解析其 `-j` JSON 输出。

## 欢迎流程与协议同意（第一关）

欢迎页拆成四个独立步骤组件，`WelcomeView.vue` 只做宿主（步骤条 + 上一步/下一步）：

| 步骤 | 组件 | 内容 |
| --- | --- | --- |
| 1 协议 | `WelcomeConsent.vue` | GPL-3.0 与免责摘要、本应用会做什么、网络行为；勾选后才能「同意并继续」，另有「查看完整条款」在 App 内对话框显示 `/LICENSE.txt`（随 APK 打包的仓库 `LICENSE`） |
| 2 环境 | `WelcomeEnv.vue` | `abox version` 概览 + `abox check` 深入检查 |
| 3 安装 | `WelcomeInstall.vue` | 「Abox 安装」卡片（root 检查、二进制安装/重装与残留清理、实时日志） |
| 4 上手 | `WelcomeSteps.vue` | 三步上手 + 「轻松使用指南」入口 |

关键约束：

- **同意之前不碰设备**。协议页是第一关，后面的步骤组件此时还没挂载，所以不会有任何
  `su` / `abox version` / `abox check` 调用；点「不同意」只会留在原页并说明后果
  （App 不提供「退出」按钮——Wails v3 生产构建里 `App.Quit()` 在 Android 上没有实现）。
- **同意状态立刻落盘**：`agreedAt`（RFC3339）写进 `settings.json`，中途杀掉 App 也不会
  再问一次；`App.vue` 的门禁是 `!welcomeDone || !agreedAt`，所以老版本升级上来（没有
  `agreedAt`）会补这一次同意。
- 步骤条允许回看已解锁的步骤，但没同意前 2~4 步是禁用状态。

## 内置安装（Abox 安装卡片）

`make app-old` 构建时会把 `dist/abox-android-arm64` 嵌入 App（`embed/abox`，已 gitignore）。
本项目**不再提供 Magisk/APatch/KernelSU 模块**：安装就是把内置二进制写到唯一落点
`/data/local/abox/bin/abox`，再把同名软链接补进 root shell 的 PATH。
欢迎页 / 状态页 / 设置页的「Abox 安装」卡片：

1. **先检查**（`InstallService.Status`，全部经 su 以 root 执行）：
   - Root 授权状态（`id -u`）、实际生效的 su 路径与探测记录（`suProbeLog`）
   - 落点上的二进制是否存在且可执行（`installed`）与其 `version`
   - PATH 链接：`linkDirs` 已指向唯一落点，`staleLinkDirs` 还指着历史落点（重装即可修正）
   - 旧模块残留：`legacyModulePresent`（`/data/adb/modules/abox` 还在）、
     `systemBinPresent`（旧模块 bind mount 到 `/system/bin/abox` 的那份副本）
   - Root 管理器类型（`magisk` / `apd` / `ksud`，只作环境信息，不再用来刷模块）
2. **再安装**（`InstallService.Install`）：内置字节经 **su 的 stdin** 先写到暂存文件
   `/data/local/tmp/abox.new`，再 `mkdir -p /data/local/abox/bin` → `mv` → `chmod 755` →
   `<落点> version` 验证。不依赖应用可写暂存目录，也不要求 root 读应用私有目录。
   - **为什么 `mv` 而不是覆盖写**：abox 常驻进程靠 `/proc/self/exe` 认自己（本体
     `internal/daemon/holder.go`），`cp` 原地覆盖正在执行的那份会让它变成 `(deleted)`。
   - 验证通过后把落点软链接进 `/data/adb/ap/bin`、`/data/adb/ksu/bin`——只写这两个：它们在
     /data 上、重启后仍在，且本来就在 root shell 的 PATH 上。`/sbin` 在很多 ROM（含 LOS）不存在，
     `/debug_ramdisk` 在 tmpfs 上且 root 建链接会被 SELinux 拒，写进去也是白写。
     别的程序建的、指向别处的同名链接不抢；指向历史落点的改成新落点。
   - 末尾自动做一次 `CleanupLegacyModule`：删 `/data/adb/modules/abox` 和 PATH 里指向历史落点的
     软链接，并把旧模块 bind mount 到 `/system/bin/abox` 的那份副本摘掉——APatch 11289 实测它是
     逐个文件挂上来的，`rm` 直接报 Device or resource busy，得 `umount` 再删 tmpfs 里的占位文件。
     不摘就一直挡在新落点前面（`/system/bin` 在 PATH 里排在 `/data/adb/ap/bin` 之前）。
     模块目录还在时不动它：那是本次开机挂的，归管理器自己管。
   - 再装一份开机脚本 `/data/adb/service.d/abox-path.sh`（真相文件是 `scripts/abox-path.sh`）：
     没有模块就没有开机脚本，只靠 App 补一次的话，链接被清过或没开 App 直接进 root shell
     就还是敲不到。`/data/adb/service.d` 三家管理器开机都以 root 跑，且它不是模块，
     不受 metamodule 拦截。`Cleanup` 会把它一起删掉。
   - 全程弹出**实时日志对话框**（`install:log` 事件，session = `install` / `cleanup`）；
     关闭后可用「安装日志」按钮回看。
   - **不需要重启**：落点与链接目录都在 /data，装完当场 `abox version` 就是新版。
3. **清理**（`InstallService.Cleanup`）：删落点二进制、本 App 建的 PATH 链接、旧模块目录，
   落点目录空了顺手 `rmdir`。**绝不删 `/data/adb/abox`**——那是 ABOX_HOME，用户的实例都在里面。
   - 只有那份 `/system/bin/abox` 副本**没摘掉**（模块目录还挂着它）时才弹「选择重启方式」，两个按钮、没有「稍后再说」。
     软重启 = `su -c 'stop; sleep 2; start'`：只重启 Android 框架，kernel 不动，价值是**保住临时
     root**（APatch/KernelSU 这类内存补丁式 root 只在本次内核存活期间有效），但摘不掉那份挂载；
     硬件级重启 = `su -c 'reboot'`：完整开机，挂载视图彻底消失，代价是临时 root 掉掉。
     两个按钮的标签直接把这个取舍写在上面。
     两条命令真跑成功的话 App 自己就被框架带走了，所以正常路径看不到返回；失败原因逐条写进日志。
     **软重启不押单条命令**：Magisk / KernelSU / APatch 给的 SELinux 上下文不同，`stop`/`start`
     在有的机器上直接被拒（写不了 `ctl.*` 属性），所以按可用性退让：
     `stop; sleep 2; start` → `apd soft-reboot` → `setprop ctl.restart zygote` →
     `kill -9 $(pidof system_server)`。
     判据很硬：真跑成功的话框架就倒了、App 跟着被带走，函数根本不会返回；能拿到返回就说明这步没成，
     继续退下一条。全部被拒才报错，并且**弹窗不关**，让用户当场改选硬件级重启。

## 容器安装（rootfs 解压）

App **只支持目录模式（`-r`）启动容器**，不再支持 ext4 磁盘来源：「磁盘工具」对话框
（`ImgCreate / ImgMkfs / ImgRootfs / ImgResize / ImgInfo`）与「来源类型」选择器已整体删除，
`StartRequest.kind` 也移除，`Start` 对 `.ext4` 来源直接返回错误。这与 abox 本体的方向一致：
`img` 命令组已删除、`start` 不再支持 `-i`，发行版来源统一为 rootfs 目录（`abox rootfs` 解压）。

- `AboxService.UnpackRootfs(src, name)`：来源是 tar/tar.gz/tgz/tar.xz/txz/tar.zst/tzst 时，
  经 `abox rootfs <src> /data/local/Abox/Roofs/<name> --force` 完整解压到 **Roofs 目录区**，
  返回目标目录；来源本就是目录时原样透传。
- 「新建容器」的启动按钮（安装并启动）：压缩包 → 先解压（按钮显示「解压 rootfs…」）→
  按目录模式 `-r` 启动 → 保存方案时记录的是**解压后的目录**，二次启动不再重复解压。
- 别名会做白名单校验（字母数字与 `. _ -`，禁止点开头），杜绝路径穿越。
- 云仓库下载完的 rootfs 直接回填到新建容器表单的来源栏。
- 大压缩包解压超时放宽到 40 分钟；解包是纯 Go 实现，不需要 loop 与 e2fsprogs。
- 二进制选择：设置里持久化的 abox 路径可能指向旧版残留（没有 `rootfs` 子命令），
  `UnpackRootfs` 会探测并自动改用支持它的路径（唯一落点 `/data/local/abox/bin/abox` 优先），全都旧才报错。

## 终端（拆分为独立的 Abox-Terminal 应用）

App 内嵌的 xterm.js 终端（`TerminalService` + `TerminalActivity.vue`）已**整体删除**，
交互终端改由独立的 Android 原生应用 **Abox-Terminal**（仓库内 [`../Abox-terminal/`](../Abox-terminal/)）承担。

- **两个应用完全独立**：Abox 只管环境、实例与磁盘；进容器敲命令请用单独安装的 Abox-Terminal。
  二者互不依赖——Abox 不捆绑、不自动安装 Abox-Terminal，卸载其一也不影响其二。
- **各自构建、各自分发**：主程序构建（原生 `make app`／旧框架 `make app-old`）只产出 Abox 主应用；`make terminal` 只产出 Abox-Terminal，
  产物 `dist/abox-terminal-<版本>.apk`，单独 `adb install` 或分发即可。
- **直达通道**：Abox-Terminal 注册了 `abox-terminal://session?name=<别名>&session=<会话号>`，
  要从 Abox 或 adb 一键跳终端可直接用它。
- **执行链路不变**：仍是 `su -c "export PATH=…; script -qfc 'abox -n <别名> shell <会话号>' /dev/null"`
  （借设备上的 `script(1)` 分配 PTY）。渲染用 vendored 的 Termux `terminal-view` /
  `terminal-emulator`（GPL-3.0，与本项目同协议），新增 `PipeTerminalSession` 以「管道喂流」
  适配不依赖 NDK 原生 PTY 的路线。

## 云仓库（images.linuxcontainers.org）

容器页「云仓库」按钮打开三级浏览器：发行版（品牌色圆形徽标）→ 版本 → 最新 arm 镜像详情
（架构/变体/构建/大小）。`CloudService` 抓取站点 Apache 目录列表，优先 `arm64`、退回 `armhf`，
解析 `default` 变体的最新构建，rootfs 直链为 `<build>/rootfs.tar.xz`。点「下载 rootfs」由 Go HTTP
拉流（自动跟随镜像站 302）经 su stdin 写入 `/sdcard/Download/Abox/rootfs/<name>.rootfs.tar.xz`
（root 视角 `/data/media/0/Download/Abox/rootfs/`），`cloud:progress` 事件驱动进度条；
下载完「用作 rootfs」直接回填到「新建容器」表单的来源栏。

## 页面

| 页面 | 说明 |
| --- | --- |
| 欢迎页 | **四步向导**，一次只出现一步：① 协议同意 ② 环境状态 ③ 安装 abox ④ 三步上手（内含使用指南入口）；顶部是步骤条，可点已解锁的步骤。完成前不进主页 |
| 状态首页 | 运行概览、环境可运行性（check）、`abox doctor -j` 详细自检对话框、实例摘要、快捷操作 |
| 容器管理 | `abox ps -j` 列表、`abox status -j` 详情、新建（start，来源为 rootfs 压缩包或目录，压缩包先解压到 `/data/local/Abox/Roofs/<别名>` 再目录模式启动；**App 仅目录模式，不支持 ext4 磁盘启动**）、停止 / 强制停止、云仓库（下载 arm rootfs）。进容器执行命令请改用 **Abox-Terminal** |
| 设置 | M3 标签页分四组（安装 / 环境 / 外观 / 容器），标签条 sticky 固定在顶部；改动统一在最后保存，未保存时底部吸附保存条。含 abox 路径与 su 探测、ABOX_HOME、主题、容器默认网络/DNS，持久化为 JSON |

## 目录结构

```
main.go                 应用入口：服务注册、窗口、事件类型
aboxservice.go          容器与环境管理（exec abox 并解析 -j）
settingservice.go       设置读写、二进制探测、su 校验
runner.go               统一的 abox 子进程执行层（su -c 安全引用拼装）
frontend/               Vue 3 + Vite + TypeScript 前端
  public/style.css      Material 3 设计令牌与组件样式
  src/components/       三个标签页视图（状态/容器/设置）+ 欢迎四步向导
                        + MIcon / InstallCard / UpdateCard / CloudRepo / PathPicker / InlineError
  src/store.ts          全局状态 / 主题 / 就地消息 useMsg
  bindings/             wails3 generate bindings -ts -i 产物（勿手改）
build/android/          Wails Android 工程（Gradle）
  scripts/gen-android-icons.sh  由 logo.svg 生成分层启动图标（make app-old 自动调用）
  app/src/main/res/mipmap-*     ic_launcher 全套：legacy / adaptive(bg+fg+mono) / round
```

## 启动图标

`scripts/gen-android-icons.sh` 从 `logo.svg` 现生成，不入库模板 W 图标：

- **Adaptive（API 26+）**：`background` = 对角渐变（#3D55E8→#6236CC→#1E1B4B），
  `foreground` = 玻璃盒子生物缩放 62% 居中（落在 66% 安全区内），
  `monochrome` = 白色轮廓，支持 Material You 主题图标
- **Legacy（API 21–25）**：logo 圆角板整图 48/72/96/144/192 五档 + 圆形蒙版变体
- 自查预览：跑完脚本后用 PIL 拼一张多尺寸 + 蒙版模拟图检查（见脚本注释）

## 界面语言（i18n）

中英双语，切换口径与主题一致：设置页「语言」三档（跟随系统 / 简体中文 / English），默认跟随系统。

- **前端**：`frontend/src/i18n/index.ts` 提供 `t(key, args?)`，不引第三方依赖。词典按命名空间拆到
  `frontend/src/i18n/locales/{zh,en}/<ns>.ts`（common / status / install / update / containers /
  settings / guide / welcome / cloud / labels），由 `locales/zh.ts`、`locales/en.ts` 合并。
  **两边键集合必须完全一致**：中文缺键回落英文，两边都缺就原样显示键名，漏翻一眼能看出来。
  占位符写 `{name}`；英文单复数写成 `"one form|other form"` 并传 `{count: n}`，中文不带竖线。
  脚本里的静态文案数组必须包成 `computed(() => [...])`，否则切语言不会重渲染。
- **后端**：Go 服务返回给界面的 `Result.Message` / `Result.Error` 与安装日志走
  `runner.T(key, args...)`（`i18n.go` + `messages.go`）。用户偏好存在 `Settings.Language`
  （system/zh/en），前端把**解析后的实际语言**回写进 `Settings.UiLang`（zh/en，空=中文），
  Go 侧只认 `UiLang`；两个字段都在 `settingservice.go` 里做白名单校验。
- **不翻译的东西**：abox 二进制的 stdout/stderr、`err.Error()` 原文、路径、发行版名、版本号——
  那是设备侧数据，只能作为参数插进文案模板；`LICENSE.txt` 法律正文按英文原文随包，
  欢迎页只做中文摘要。语言名（简体中文 / English）是自称，两种界面语言下都保持原样。
- 「跟随系统」在 WebView 里取 `navigator.language`；`<html lang>` 由 `store.applyLanguage()` 同步，
  `index.html` 里的默认值写 `en`。

## 开发

```bash
# 桌面调试（Linux，需 GTK4/webkit 依赖）
task dev

# 重新生成前端绑定（改了 Go 服务方法后；-i 出 interface，与仓库里的产物一致）
wails3 generate bindings -ts -i

# 前端单独构建
cd frontend && npm install && npm run build
```

## 构建 Android APK

推荐在仓库根目录使用 Makefile（自动探测 SDK/NDK/JDK，产物落 `dist/`）：

```bash
make app-old        # 旧版 Wails APK → dist/aboxapp-wails-<version>.apk（不含终端）
make app-old-install# adb install 旧版到已连接设备（会覆盖原生版）
make terminal       # 独立构建 Abox-Terminal → dist/abox-terminal-<version>.apk（单独安装）
make app-old-dev    # 桌面调试模式
make app-old-clean  # 清理旧版 App 中间产物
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
- 设备上已安装 abox 二进制（推荐用「Abox 安装」卡片装到唯一落点
  `/data/local/abox/bin/abox`，装完即用、不需要重启；能不能直接敲 `abox` 取决于 PATH 里那条
  软链接，没有就用绝对路径或仓库根 `make push`）
- App 本身不需要联网，也不修改系统

## 更新记录

当前版本 `v0.2.1`（对应 abox 本体版本 `v0.2.1`，App 的 APK 直接跟着本体版本号出包）；
abox 本体的变更见仓库根的 [LOG.md](../LOG.md)。下面的条目按时间累积，`v0.2-beta` 起的均为历史。

> **终端已拆分为独立应用 Abox-Terminal**：本 App 的 `TerminalService`、
> `TerminalActivity.vue`、xterm.js 依赖与全部终端设置项已删除，交互终端改由原生应用
> Abox-Terminal 承担（见上文「终端」章节）。下文更新记录里凡提到 App 内终端的条目
> 均为**历史**，描述的是拆分前的实现，保留备查。

### 新增

- **软重启改成可用性退让链**：`stop; sleep 2; start` → `setprop ctl.restart zygote` →
  `kill -9 $(pidof system_server)`，逐条试、每步都写进安装日志。起因是 KernelSU 路线上
  `stop`/`start` 直接被拒（root shell 的上下文写不了 `ctl.*` 属性），而 Magisk 上是好的——
  所以不按管理器分支，只按「这条命令在这台机器上成没成」退让。
  三条全失败时弹窗保持打开，错误文案直接指向「这次只能走硬件级重启」。

- **模块装完顺手把新版 abox 落到持久目录**：`InstallModule` 成功后接着调用 `stageBinary`
  （原「快速安装」的核心，抽成共用函数）——写模块目录 `/data/adb/modules/abox/system/bin/abox`、跑一次 `version` 验证、
  需要时补 PATH 软链。因为二进制探测优先这个目录，**软重启（保住临时 root、不重跑 magic mount）
  之后 `abox` 命令就已经是新版**，只有 `/system/bin/abox` 那个挂载落点要等完整重启。
  `UninstallModule` 对称地删掉持久目录里那份和 App 自己建的 PATH 软链（只删指向持久目录的链接，
  不碰模块挂载出来的 `/system/bin/abox`），避免旧版继续冒充「已装」。
- **模块改动后的重启方式弹窗**：安装 / 重装 / 卸载 Magisk 模块成功后都弹，只有
  「系统软重启」和「硬件级重启」两个按钮（不给「稍后再说」——不重启就是没生效）。
  软重启走 `stop; start`、硬件级走 `reboot`，**弹窗正文与按钮标签把两者的取舍写清楚**：软重启的价值是
  保住临时 root（kernel 不动，APatch/KernelSU 的内存补丁式 root 延续），但模块这次不生效；
  硬件级重启让模块立刻生效，代价是临时 root 会掉、下次开机要重新 patch/授权。
  新增 `InstallService.Reboot(kind)`，用 `runner.startDetached` 发出即返回，
  因为这两条命令会把 App 自己一起带走，等待只会让绑定调用永远拿不到返回。

- **中英双语界面（i18n）**：设置页「外观」下新增「语言」分段（跟随系统 / 简体中文 / English），
  保存后立即生效、不需要重启。前端文案全部外提到 `src/i18n`（约 320 键，按界面模块分命名空间），
  Go 服务返回的消息与安装日志同步走 `runner.T()`；`Settings` 增加 `language`（偏好）与
  `uiLang`（前端解析后的实际语言）两个字段。abox 二进制自身的输出、路径、版本号仍按原样透传，
  不做机器翻译。详见「界面语言（i18n）」。

- **容器页补「终端」按钮**：运行中的实例卡片右下角、已保存方案卡片的操作行各一个，
  `@click.stop` 直达该容器的终端 activity，不必先进详情对话框。
- **长按选择补原生工具栏（方案 1）**：前端递选区文本 → Java 起浮动 ActionMode（复制 / 取消），
  复制走 `ClipboardManager`，完成后回调前端清高亮；`NATIVE_TOOLBAR` 一个开关可关。
  新增的 Java 改动需要重新 `make app-old` 才生效。
- **终端长按 = 系统原生选择**：开 `screenReaderMode` 并放开 `.xterm-accessibility` 的
  `pointer-events`，长按直接由 WebView 给出拖拽柄和复制工具栏（Termux 同款）。
  自己画选区的那套（选择模式、覆盖层、行列换算、已选 N 行工具条）连同
  `TerminalService.CopyText/PasteText` 全部删除：粘贴改走输入法剪贴板 → xterm 隐藏 textarea，
  与打字同路。按键行相应只剩 `Ctrl Alt Esc Tab Home End ⇞ ⇟` + `← ↑ ↓ →` + `适配`。
  触摸滚动手势加了长按守卫（按住 350ms 后不再 `preventDefault`），否则拉选区会被当成滚动。
- **终端在键盘弹出时自动让位**：新增 `compact`（= 键盘弹出且已连接会话）状态，隐藏工具条与
  会话 chip 行、收起副标题、按键行压矮到 30px、画面 `min-height` 归零；键盘收起自动恢复。
  之前真机截图里画面被挤得只剩十几行高的空壳，就是这个叠加造成的。
- **终端改成独立全屏 activity + 双排特殊按键**：`TerminalView.vue` 换成
  `TerminalActivity.vue`（`position: fixed; inset: 0; z-index: 55`，自带返回条），
  底部导航从 4 格收成 3 格（状态 / 容器 / 设置）——终端要同时装下画面、双排按键和软键盘，
  挤在标签页里谁都不够用。入口三处：状态页「快捷操作 → 打开终端」、容器页工具条的终端图标、
  实例详情里的「进入终端」。关掉 activity 不结束会话（Go 侧缓冲还在，再进来重放即原样）；
  系统返回键先关终端再回状态页。按键排成两行：上排 `Ctrl Alt Esc Tab ⏎ Del Home End ⇞ ⇟`
  + 复制/粘贴/适配，下排方向键 + `| ~ ` $ / \ . - @ > < & *`，都不抢焦点。
- **欢迎页拆成四步向导 + 协议同意页**：`WelcomeView.vue` 变成宿主（步骤条 + 上一步/下一步），
  内容拆到 `WelcomeConsent` / `WelcomeEnv` / `WelcomeInstall` / `WelcomeSteps` 四个组件。
  第一关是协议页：GPL-3.0 与免责摘要、本应用会做什么、网络行为，勾选后才能「同意并继续」，
  「查看完整条款」在 App 内对话框读随 APK 打包的 `/LICENSE.txt`（仓库 `LICENSE` 的副本，
  `make app-old` 每次构建前重新拷贝，不会和协议文本脱节）。同意状态记在 `Settings.agreedAt`
  并**立刻落盘**，`App.vue` 的门禁是 `!welcomeDone || !agreedAt`，所以老版本升级也会补一次同意。
  顺序上保证**同意前不碰设备**：环境/安装步骤此时还没挂载，不会有任何 `su` / `abox` 调用。
  「不同意」只说明后果，不做退出——Wails v3 生产构建的 `App.Quit()` 在 Android 上没有实现。
- **Abox App（`Abox-app/`）**：基于 Wails v3（Go + WebView）的 Android 伴侣应用，界面遵循
  Material 3 设计规范。App 不重复实现容器逻辑，全部通过设备上的 abox 二进制子进程执行并
  解析 `-j` 输出（su 提权）。App **内置 abox arm64 二进制与 Magisk 模块 zip**（`make app`
  构建时自动从 `dist/` 嵌入 `Abox-app/embed/`）：安装卡片先检查 root 授权、模块是否已安装
  （`/data/adb/{,ap/,ksu/,apatch/}modules/abox`，含禁用/待移除与版本对比），再提供
  「安装 / 更新 / 卸载 Magisk 模块（装完需重启，`/system/bin/abox` 进 PATH）」，
  模块自动安装依次尝试 `magisk --install-module` / `apd` / `ksud`（每种都带绝对路径兜底，
  APatch/KernelSU 的二进制不在应用 PATH 里），都不认时把 zip 放到
  内部存储 Download/ 提示手动安装。模块安装会弹出实时日志对话框
  （`install:log` 事件：su 解析、zip 就位、每个安装器探测与输出、最终结果），
  关闭后可用「安装日志」回看。页面：欢迎引导、状态首页（check/doctor）、容器管理
  （ps/status/start/stop）、容器终端（xterm.js + PTY/管道，`shell` 会话流式事件）、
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
- **磁盘工具交给 abox 本体**：e2fsprogs（`mke2fs/e2fsck/resize2fs/tune2fs/debugfs/dumpe2fs`
  + `mke2fs.conf`）由 NDK 交叉编译（`scripts/build-e2fsprogs.sh`）后 go:embed 打进 abox，
  App 不再单独打包（见仓库根 LOG.md 与 `docs/DEVELOP.md` 的「内置 e2fsprogs」）。
  执行层给所有 su/sh 命令前置 `PATH=/data/adb/modules/abox/system/bin:$PATH`（旧位置兼容排在后面），
  候选探测合并成一次 su 调用（`probeBins`），不再每个路径各起一次 su 触发授权弹窗。
  让 root shell 与 App 终端里直接敲 `abox` 就能用。
- **容器页「磁盘工具」对话框**：`AboxService` 暴露 `ImgCreate/ImgMkfs/ImgRootfs/ImgResize/ImgInfo`
  （对应 `abox img create/mkfs/rootfs/resize/info`），UI 分「创建 / 注入 rootfs / 扩容 / 信息」
  四个 tab，创建后可直接在「新建容器」里选作来源。依赖 abox 自带的磁盘工具。
- **容器方案（一键启动）**：新增 `ProfileService`，把 name+来源+kind/net/dns/shares 存成可复用
  方案（`profiles.json`，在应用数据目录）。新建对话框默认勾选「保存为方案」；容器页新增
  「已保存方案」列表，每项一键「启动 / 编辑 / 删除」，解决"每次都要重填表单才能启动"。
  运行中的方案按钮自动变「停止」并显示状态 chip。
- **终端设置（设置页新增「终端」分组）**：`Settings` 增加 `termFontSize/termFontFamily/termTheme/
  termCursorBlink/termScrollback/termBell`；设置页可配 字号、字体族、配色主题（跟随/深/浅）、
  光标闪烁、响铃、回滚行数；终端读取这些初始化 xterm，并在设置变化时实时套用。
  字号与回滚行数用 `StepperField`（`−` / 值 / `+` 大按钮 + 长按连调 + 滑轨），
  不再是裸 `<input type=range>`：4px 细轨道按不准，而且竖向滑页面时手指压在滑条上
  会把值「顺带改掉」。滑轨统一 `touch-action: pan-y`，竖向手势交还给页面滚动，
  只吃横向拖动，误触从根上消掉。
- **终端页整体重做（长连接 / 特殊按键 / 键盘避让 / 剪贴板）**：
  1. 会话改成**真正的长连接**——`TerminalService` 每条会话留 256KB 原始输出缓冲（裁到行首），
     新增 `Replay(id)`；同一 (容器, 会话号) 再次 `Open` 复用现有会话（`reused`）。
     终端页首次进入后常驻（`v-if` 挂载 + `v-show` 切换），`onBeforeUnmount` 不再 `Close`，
     切页、弹键盘都不动会话，回来按字节重放还原成原样。
  2. 特殊按键排两行且**只留软键盘给不了的**：上排 `Ctrl Alt Esc Tab Home End ⇞ ⇟`，
     下排 `← ↑ ↓ →` + 复制/粘贴/适配；字符键与 ⏎/Del 全部去掉（软键盘符号层和退格已有，
     留着只是重复并压高度）。按键一律 `@pointerdown.prevent` 不抢焦点。
     另外补上**触摸滚动**：手势位移换算成行距喂 `scrollLines()`，拖动时 `preventDefault`
     （监听器 `passive:false` + 画面 `touch-action:none`），否则手机上根本滚不动、
     或者一拖就选中满屏。
  3. 复制 / 粘贴走 `app.Clipboard`（Android 经 WailsBridge）：选中才有「复制」，
     「粘贴」写进会话不自动回车；读不到剪贴板时退回「长按输入框粘贴」的引导。
  4. 软键盘避让：`adjustResize` 下用高度回落 + 宽度不变判定键盘弹出（转屏/分屏重置基线），
     `.kb-open` 让底部导航 `translateY(100%)` 收起、终端页留白同步缩到 8px。
  5. PTY 尺寸：`Open(name, session, cols, rows)` 在 `script` 的伪终端里先 `stty rows cols`
     再执行 abox，避免容器按 80 列折行；键盘开合后点「适配」才重发，不在 shell 里刷命令。
  输入全部走 xterm 自己的隐藏 textarea（点终端即弹软键盘、输入法候选直接落在会话里），
  页面下方那条「输入命令并发送」的独立输入行已删除。新增 `terminal_test.go`
  覆盖缓冲裁剪与 `stty` 前缀（App 侧第一份 Go 测试）。
- **版本更新检查（走 GitHub Releases）**：新增 `UpdateService`，从
  `api.github.com/repos/xiguayiqiu/Abox/releases`（依次经 gh-proxy.com / ghproxy.net /
  mirror.ghproxy.com / 直连兜底）拉发布列表；`Check` 比对当前 abox 版本给出是否有更新，
  `Changelog(tag)` 返回该 release 的发布说明，`Download(tag)` 取资产（优先 .apk，其次模块
  zip / arm64）经代理下载到 `/storage/emulated/0/Download/Abox/`，`update:log` 事件驱动进度。
  设置页新增「版本更新」卡片：检查、查看各版本发布说明、一键下载。
- **更新只认 `Aboxapp-<版本号>.apk`**：`Download` 不再按「.apk → .zip → arm64」随便挑一个资产
  （挑到模块 zip 会「下载成功但版本没变」），只认这个前缀的 APK；release 里有别的资产但没有它时，
  提示改成「该版本没有 Aboxapp-<版本号>.apk 资产」。列表里的 `hasApk` 用同一判定。
  顺带修掉「当前版本」显示成 `vabox version v0.2-beta (2026-…)`：`abox version` 的整行输出里
  只有版本号那段参与比较（`parseVersion`），否则时间戳的 2026 会被当成补丁号、永远判成「已最新」。
- **顶部改成紧凑品牌条**：v0.2-beta 一度做成 logo + `Abox` 主标题 + 当前页副标题的双行 app bar
  （56px + 阴影），先整条删掉、后又只把「身份」留回来：现在是一条 40px 的窄条，只有 24px logo
  与 `Abox` 文字，**除状态栏安全区外不设任何留白**（无副标题、无阴影、无额外 padding），
  剩下的空间全给内容。安全区由这条自己用 `padding-top: env(safe-area-inset-top)` 占掉，
  `.m3-content` 因此回到干净的 `padding-top: 8px`。
- **零浮动消息（原生 + App 内气泡全部删除）**：两层一起摘掉。
  原生层：`WailsBridge.showToast` 改成空实现（方法留着，Go 按名字调用它，删了会让调用方抛异常）、
  `showMessageDialog` 直接按「未选择任何按钮」回调（不再画 `AlertDialog`，调用方的 Promise
  也不会悬着）、`postNotification` 只记一条日志并发 `ok:false` 事件；前端 `main.ts` 接管
  `window.alert/confirm/prompt`——它们在 WebView 里由系统绘制，长得就是原生对话框。
  App 内层：那条 M3 snackbar 整条删掉（`snack` 状态、`App.vue` 里的渲染、`.snackbar` 样式与
  `snack-in` 动画全部移除），`toast()` 退化成纯 console 出口。
  取而代之的是**就地消息**：`store.ts` 的 `useMsg()` + `InlineError.vue`，容器页、设置页、
  安装卡片、终端 activity、云仓库、路径选择器、更新卡片、欢迎向导都各有一条可关闭的页内消息，
  失败不再「弹一下就消失」。唯一去不掉的是 Root 管理器的授权框（系统级 UI，不归本应用管）。
- **设置页改成 M3 标签页**：`安装 / 环境 / 外观 / 容器 / 终端` 五个分组（Primary tab，
  图标+标签变体：56px 高、等宽平分、活动项主色 + 底部 3px 指示条），点标签进对应分组，
  **改动统一在最后保存**。标签条 `position: sticky; top: 0` 固定在内容区顶部，滚动时长表单
  也不会把它推走；设置页把 `.m3-content` 的顶内边距归零（`content-settings`）并让标签条左右
  负 margin 通栏，所以它**实打实贴在 toolbar 下面**，不留缝，也不会有内容从缝隙里穿行。草稿存在模块作用域，切走标签（组件卸载）再回来接着改；
  有未保存改动时底部导航之上吸附一条保存条（放弃 / 保存），键盘弹出时跟着导航一起让位。
  「重新查看欢迎页」这类即时动作不算表单项，点了直接写回。
- **使用指南按真实 `abox --help` 重构**：`GuideView.vue` 六步内容对齐 CLI 实际用法
  （img create/mkfs/rootfs 的 `-o/--reformat`、start 的 `-i/-r/--net/--shell/--wait`、
  enter/shell/exec 区别、ps -a -j、status -j、stop --keep/--force），
  新增「命令速查」tab 列出全部分组命令；说明两种来源（image 需可用 loop / dir 都不需）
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

- **跟着本体去掉 umount**：容器详情对话框不再有「卸载挂载」按钮，`AboxService.Umount` 与
  相应文案、绑定一并删除（目录模式的挂载随 holder 的 mount namespace 一起消失，
  回收是 `abox stop` 的职责）。同时修掉「卸载模块」成功却报失败：卸载脚本结尾的
  `[ "$removed" = 0 ] && echo NOTHING` 在删除成功时返回 1，整段 shell 非零退出，
  界面就把 `REMOVED /data/adb/modules/abox` 报成「卸载失败」；现在按
  REMOVED / FAILED / NOTHING 标记判定，并补了「模块目录删不掉」这条真实失败分支。

- **删掉安装卡片的两行二进制位置检查**（`/data/adb/abox/bin/abox`、
  `/data/local/tmp/abox`（旧位置））：绝大多数设备这两行永远显示「不存在」，
  只是噪音。`InstallStatus.PersistentInstalled/TmpInstalled` 与检查脚本里的
  `ADB_OK/TMP_OK` 探测一并移除；「已装版本」改为在 runner 真的解析到可用 abox
  二进制时才查询（`detect()`），旧版快速安装 / `adb push` 装过的设备照常显示版本，
  候选路径列表本身没动。
- **删掉安装卡片的「e2fsprogs 工具集」行**：e2fsprogs 已 go:embed 打进 abox 本体，App 侧的
  `E2fsStatus/InstallE2fs/UninstallE2fs`、`embed/e2fs/` 嵌入与 `make app` 的拷贝步骤一并移除
  （少 6 个二进制 ≈ 少几十 MB APK）。老设备上如果之前用该行装过
  `/data/adb/abox/bin/{mke2fs,e2fsck,resize2fs,tune2fs,debugfs,dumpe2fs,mke2fs.conf}`，
  现在用不上了，可自行删除；`abox` 自身的二进制还在同一目录，删之前看清。
  执行层前置的 PATH 保留（改名 `withAboxPath`），用途变成让 root shell / App 终端直接敲 `abox`。
- **去掉「快速安装」按钮**：安装卡片只留「安装 / 更新 / 卸载 Magisk 模块」一个入口，免重启
  那条路改由仓库根 `make push` 覆盖。`/data/adb/abox/bin/abox` 仍是二进制探测候选（旧版快速
  安装装过的设备照常能用），且每次都会真跑一次 `abox version` 再采信设置里记住的路径，
  路径被开机清理时自动重新探测。`InstallService.QuickInstall` 暂时保留，UI 已不再调用。

### 修复

- **暗色主题下箭头图标几乎看不见**：`MIcon` 的 `<svg>` 没写 `fill`，只有 `.icon-btn svg`、
  `.btn svg`、`.list-item .li-graphic svg` 这些容器规则各自补了 `fill: currentColor`；
  裸用的 `<MIcon name="chevron" class="qa-chev" />`（快捷操作右侧、实例卡片右侧的 `>`）
  落不到任何规则上，按 SVG 默认值填成黑色。改成在 `MIcon.vue` 的 `<svg>` 上直接
  `fill="currentColor"`，一处修好所有图标，容器规则留着只管尺寸。
- **容器停止后终端还留着旧画面，要重启 App 才恢复**：会话结束（`terminal:exit`）时前端只写一行
  「会话结束」而不清屏，看着像还连着；`Open` 又会按 (容器, 会话号) 复用那条已经退出的僵尸会话，
  `Replay` 把旧缓冲重放回去，于是永远出不来。现在：
  `AboxService.Stop/StopAll/Umount` 成功后调用 `closeByName/closeAll` 主动收掉该容器的会话；
  `Sessions()` 顺手摘掉子进程已退出的条目；`dead()` 判定统一（`Open` 不复用、`Replay` 报 `gone`、
  前端 `attach` 遇到 `gone` 直接回未连接态）；前端结束会话时 `term.reset()` 清屏，
  覆盖层给出「哪个容器 / 会话号 / 退出码 / 时间」；切回终端页时重新对一次 `Instances` + `Sessions`。
  新增 `TestSessionDead` 覆盖判定。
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
- 消息净化：早期版本里底层原始错误文本（`Binding call failed/panic/net::` 等）会直接露出、
  形似系统弹窗，`toast()` 统一净化成友好中文并由 `main.ts` 兜住未捕获异常。
  （后续这条 snackbar 也被删掉了，见「零浮动消息」。）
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
