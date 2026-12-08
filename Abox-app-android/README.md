# Abox App（Kotlin 原生）

Abox 的 Android 伴侣应用：把 abox 二进制装到设备、容器管理、更新检查。
**这一版是 Kotlin + Jetpack Compose（Material 3）原生实现**，取代原来的 Wails v3（Go + Vue3）版本；
`Abox-app/` 仍是旧的 Wails 实现，保留到功能对齐为止（构建走 `make app-old`），之后删除。

## 为什么重画一遍

- WebView 界面的状态栏/导航栏高度只能靠 CSS 猜，edge-to-edge 下反复出重叠；原生直接读 `WindowInsets`。
- 页面渲染在 WebView 里，`uiautomator dump` 拿不到 resource-id，自动化验证只能按像素点，容易点歪。
- 绑定要手工 `wails3 generate bindings`，漏 `-ts` 会删掉 `.ts` 重新生成 `.js`，是真实踩过的坑。
- Go 侧那套 `messages.go` + `uiLang` 回写是为了让后端文案跟着界面语言变；原生版 `getString`
  天然跟随 per-app locales，整套补丁可以删掉。

## 不变的边界

**容器语义只在 abox 二进制里。** App 只负责拼 `abox ... -j`、解 JSON、把结论画出来，
不在 Kotlin 里重写第二套容器实现。这条边界是这次重构的前提，也是它和「把 Go 翻译成 Kotlin」的区别。

## 构建

```
make app          # 产物 dist/Aboxapp-<版本号>.apk
make app-install  # 装到已连接设备
```

`make app` 会先把 `abox` 二进制拷进 `app/src/main/assets/abox`，再跑 Gradle
`assembleRelease`。没有这个资产时，安装卡片的按钮是禁用的（`hasEmbedded=false`）。

本项目**不再提供 Magisk / APatch / KernelSU 模块**：管理器的安装通道会被第三方
metamodule 拦住（模块 `module.prop` 里有 `metamodule=1` 且它处于停用/待重启状态时，
`apd`/`ksud` 在解包之前就拒绝任何模块安装），而 abox 本来就不需要挂载。

工具链：Gradle 9.2.1（wrapper，本机已缓存）、AGP 8.7.3、Kotlin 2.0.21、JDK 21
（`gradle.properties` 里写死 `org.gradle.java.home=/usr/lib/jvm/java-21-openjdk`；
本机默认 JDK 27，AGP 8.7 跑不起来）。`compileSdk/targetSdk=35`、`minSdk=24`。

## abox 二进制的落点

只有一个：`/data/local/abox/bin/abox`。App 把内置二进制先写进自己的 `cacheDir`，
再以 root `mkdir -p` + `mv` 落到这个位置、`chmod 755` 并跑一次 `version` 验证，
**装完不用重启就能用**。必须是 rename：daemon 用 `/proc/self/exe` 认自己，原地 `cp` 覆盖
正在运行的二进制会把它变成 `(deleted)`（`internal/daemon/holder.go`）。
root 域读不到应用私有目录时退一步：字节走 su 的 stdin 写到落点同目录的临时文件再 `mv -f`，
仍然是 rename。

能直接敲 `abox` 靠把这份二进制**软链接进 PATH**，只写 /data 上的两个持久目录：
`/data/adb/ap/bin`（APatch）与 `/data/adb/ksu/bin`（KernelSU）。`/sbin` 在很多 ROM 是
tmpfs 或不存在、`/debug_ramdisk` 建链接会被 SELinux 拒，都不再尝试。只有 Magisk 的机器
两个目录都没有：那种情况用 App 内终端或绝对路径。

没有模块就没有开机脚本，所以 App 会把补链接脚本装到 `/data/adb/service.d/abox-path.sh`
（三家管理器开机都以 root 跑那里的脚本，而它不是模块，不受 metamodule 拦截）；
真相文件是仓库的 `scripts/abox-path.sh`，App 内置同一份内容。

旧安装的位置（`/data/adb/modules/abox/system/bin/abox`、`/data/adb/abox/bin/abox`、
`/data/local/tmp/abox`）不再写入，只留在探测候选里兼容；安装末尾会顺手删掉旧模块目录、
指向旧位置的 PATH 链接，以及旧模块 bind mount 到 `/system/bin/abox` 的那份副本
（APatch 11289 实测：`rm` 会报 Device or resource busy，得先 `umount` 再删 tmpfs 里的占位文件；
它排在 PATH 最前面，不摘就一直挡住新落点）。

候选探测是**一次 su 调用问完**（`AboxBin.probe`），不是每个路径各起一次 su：逐个试的话
没装 abox 的设备上要连打 6 次，每次都可能在 Root 管理器里弹一次授权，界面就卡在
「正在检查设备状态」。输出只认形状像路径的那一行。

## 与旧版共享的东西

- `applicationId` 沿用 `com.yiqiu.gycore.abox`：覆盖安装能保住 su 授权、协议同意与设置。
- `settings.json` / `profiles.json` 同名同键，落在 `filesDir`，旧设置直接可用，不写迁移代码。
- 版本号跟 abox 本体同一条线（唯一来源 `cmd/abox/main.go` 的 `VERSION`）：更新检查是
  「设备上 abox 的 version」对「release tag」，而 release 资产名是 `Aboxapp-<版本号>.apk`，
  三者必须是同一个号，否则永远提示有更新或永远说已最新。

## 目录

```
app/src/main/java/com/yiqiu/gycore/abox/
  core/       Settings / SettingsStore / Outcome / Paths / Versions / LogBus / Tr / Language
  root/       RootShell（su 探测与执行引擎）、AboxBin（二进制候选探测）
  abox/       AboxCli（容器命令）与 JSON 模型
  install/    Installer（二进制安装/清理、PATH 软链、开机脚本、重启级别）、EmbeddedAssets
  update/     AppUpdater（GitHub Releases，只认 Aboxapp-*.apk）
  cloud/      CloudService（发行版索引浏览与 rootfs 下载）
  profile/    ProfileStore（启动方案）
  ui/         Compose：外壳、主题、页面与卡片
```

## 文案

- 键名规则：原 Go/Vue 的点键换成下划线（`install.reboot_soft` → `install_reboot_soft`）。
- `res/values/strings_services.xml`：后端消息（原 `messages.go`，119 键，中英对称）。
- `res/values/strings_ui.xml`：界面文案（原 `frontend/src/i18n/locales/{zh,en}/*.ts`，334 条含 4 个 plurals）。
- `res/values/strings_install.xml`：安装卡片（`install.*`，与后端消息表同名不同义的键加了 `_hint`/`_state_` 后缀区分）。
- 语言切换走 per-app locales（`AppCompatDelegate`），真相不在设置文件里；
  `settings.language` 只用于从旧版迁移时补设一次。

## 已知未完成

- 欢迎流程只实现了「同意条款」这一关，环境确认 / 安装 / 上手三步还没迁。
- 引导页（Guide）、目录选择器（PathPicker）、发行版下载界面（CloudRepo）、更新卡片界面、Doctor 弹窗未迁。
- 启动图标暂时用 `drawable/abox_logo.png`，没有自适应图标；需要按 `Abox-terminal/scripts/gen-android-icons.sh` 的路子补一个。
- 未真机跑过：二进制安装/清理、软重启兜底链、rootfs 下载都要在设备上验证。
