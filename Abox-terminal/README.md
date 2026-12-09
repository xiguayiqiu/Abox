# Abox-Terminal

ABox 的**交互终端应用**，Android 原生（Kotlin）实现。原本是旧版 Wails App（已删除）里内嵌的
xterm.js 终端，现拆成独立应用：Abox 只管环境与容器，进容器敲命令请用它。

- 协议：GPL-3.0（与 abox 本体一致）；内含 vendored 的 [Termux](https://github.com/termux/termux-app)
  `terminal-view` / `terminal-emulator`（同为 GPL-3.0）。
- **与 Abox 主应用完全独立**：单独构建、单独安装、单独卸载，互不依赖。仓库根跑
  `make terminal` 产出 `dist/abox-terminal-<版本>.apk`，`adb install` 或分发即可。
  它读取的是设备上已有的 abox 二进制与实例，本身不捆绑、也不触发 Abox 的安装/卸载。

## 它能做什么

- 列出设备上的 ABox 实例（`abox ps -a -j`），点运行中的实例进入其主会话（会话 0），
  长按可选会话号新开一条。
- 全屏终端：顶部会话条（切会话 / 结束会话 / 新建 / 换容器）+ 底部特殊按键带，默认 14 颗
  （`ESC ↹ CTRL ALT — ↑ ↓` + `INS END SHIFT : ← ↓ →`），Ctrl/Alt/Shift 是粘键；
  单指上下翻回滚缓冲、粘贴、转屏后一键「适配」（向会话写 `stty` 重画）。
- 设置：字号、主题（深色 / 浅色 / 跟随系统）、列数变化后是否自动 `stty`、特殊按键表（增删与排序）。
- 直达：`abox-terminal://session?name=<别名>&session=<会话号>`（供 Abox 或 `adb` 拉起）。

## 实现要点

- **执行链路**：`su -c "export PATH=…; '<abox>' -n <别名> shell <会话号>"`。会话的 PTY 由
  abox 在容器里分配（shell 请求固定 `Tty=true`），App 这侧只需要裸字节管道，既不依赖
  设备上的 `script(1)`（Android 17 的 toybox 已经没有它），也不需要 NDK 原生 pty。
  探测不到 abox 时直接报「未找到 abox」，不会把命令丢给 sh 换个 127。
- **渲染**用 vendored 的 `terminal-view` + `terminal-emulator`。新增
  `PipeTerminalSession`（`terminal-emulator/.../PipeTerminalSession.java`）：把外部命令的
  stdout 管道喂进同一套仿真器管线，绕开 Termux 自带的 `JNI.createSubprocess`（无需 `.so`）。
  `TerminalSession` 相应从 `final` 放开以便子类接管 I/O。
- su / abox 路径探测与 Abox App 的 `terminal/.../AboxEnv.kt` 同一口径（两份独立实现，改一边要同步）。

## 目录结构

```
app/                     主应用（Kotlin）
  src/main/java/.../
    MainActivity.kt      实例列表：su + abox ps -j，点按/长按进入会话
    TerminalActivity.kt  全屏终端 + 双排按键 + 设置
    AboxEnv.kt           su/abox 探测与命令拼装
    Prefs.kt             字号/主题/回滚/stty 偏好
    SessionShortcutActivity.kt  abox-terminal:// 深链入口
terminal-view/           vendored Termux 终端视图（去原生 pty 依赖）
terminal-emulator/       vendored Termux 仿真器 + 新增 PipeTerminalSession
logo.svg                 启动图标设计源：与 Abox 同一轮廓同一玻璃底版，字腔换成终端屏幕
scripts/gen-android-icons.sh  由 logo.svg 现生成 mipmap-* 分层图标（改设计后重跑）
build.gradle settings.gradle gradle.properties
```

## 构建

独立 Gradle 工程（复用 Abox App（`Abox-app-android/`）同款 AGP 8.7.3 / Gradle wrapper）：

```bash
# 仓库根推荐（自动定位 SDK/NDK/JDK，产物落 dist/abox-terminal-<版本>.apk）
make terminal

# 或直接
ANDROID_HOME=~/Android/Sdk JAVA_HOME=/usr/lib/jvm/java-21-openjdk ./gradlew :app:assembleRelease
# 产物：app/build/outputs/apk/release/app-release.apk
```

`minSdk 24 / targetSdk 35`。签名策略与 Abox App（原生版）一致：设置 `ANDROID_KEYSTORE_FILE` 等
环境变量时用发布 keystore，否则 release 也用 debug keystore（仅供测试安装）。

## 更新记录

### 0.2.2（未发布）

- **会话管理**：终端顶部一行 `[实例名 ▾] [0 ×] [1 ×] … [＋]`——点号切会话（只换本地管道，容器里继续跑，
  接回回放历史）、点 × 直接结束那个会话、点实例名在**运行中的容器**之间切换、＋开下一个空闲号。
  列表走 `abox sessions -n <别名> -j`；拿不到列表时降级成只画当前号 + ＋。
- **键盘映射帮助页**：编辑页 toolbar 右上角问号，标准 108 键在 Linux 终端里发什么的对照表
  （粘键 / 有 @ 名的键 / Ctrl+字母八进制 / Ctrl+符号 / Alt 组合 / F1–F12 / 编辑区 / 方向键两种模式 /
  小键盘 / 不发字节的键 / 转义写法）。
- **设置页去掉全部描述文字**：说明段落与开关副标题清空；主题/字体/响铃/光标样式统一成
  「标题 + 当前值」行，点开是单选弹窗。新建/编辑按键的弹窗里也不再放写法说明。


- **特殊按键可自定义**：设置页新增「特殊按键」编辑页，能添加、删除、上下移，每行 7 颗自动换行。
  每颗键＝标签 + 发送内容 +（可选）长按内容；发送内容可以是 `@ctrl` 这类粘键、`@esc`/`@up` 这类功能键，
  或者带转义的文本（`\e` `\n` `\r` `\t` `\\`、`\003` 八进制＝Ctrl-C）。方向键请用 `@up`：
  写死 `\e[A` 在 vim/less 那种 cursor-app 模式的程序里是坏的。改一次立刻写盘，回终端页 `onResume` 生效；
  表存坏了或从没有这功能的版本升上来，一律回落出厂那 14 颗，不会把按键行清空。

- **abox 探测位置对齐到唯一落点**：候选顺序改成
  `/data/local/abox/bin/abox`（本项目已不再提供 root 模块，这是二进制唯一的写入位置）→
  历史位置 `/data/adb/modules/abox/system/bin/abox`、`/data/adb/modules/abox/bin/abox`、
  `/system/bin/abox`（只作只读兼容：旧版模块和它的 magic mount 视图）→ 更早的落点
  （`/data/adb/abox/bin/abox`、`/data/local/tmp/abox`），与 Abox App 侧同一份顺序。
  借用的 PATH 前置也同步：唯一落点排第一。
- **探测从「每个候选起一次 su」改成「一次 su 问完」**：没装 abox 的设备上原来要连打 6 次 su，
  每次都可能在 Root 管理器里弹一次授权，终端启动就卡在那儿。现在一条 shell 循环试完，
  并且只认输出里形状像路径的那一行，避免把 version 文本或告警当成路径缓存下来。


### 0.2.1

- **版本线并到本体**：从自走的 `0.1.x` 改为与 abox / Abox App 同步的 `0.2.1`，
  `versionCode` 一并跳到 201（仍单调递增，覆盖安装与 GitHub 资产名 `Abox-Terminal-<版本号>.apk`
  都对得上）。功能上没有额外变化，0.1.19 / 0.1.20 的条目就是这一版的内容。

### 0.1.20

- **新增「版本更新」**：设置页底部多一张卡片（当前版本 / 最新版本 / 检查更新 / 下载并安装 + 进度条）。
  走 GitHub Releases（`xiguayiqiu/Abox`），**只认 `Abox-Terminal-<版本号>.apk` 这个资产**；
  代理回退顺序与 Abox App 一致（gh-proxy.com → ghproxy.net → mirror.ghproxy.com → 直连）。
  版本比较用资产名里解析出的版本号，不用 release tag —— tag 跟的是 abox 本体（`v0.2-beta`），
  终端自己的版本线是 `0.1.x`，拿 tag 比会永远提示「有更新」。
  APK 下载到应用外部私有目录 `Download/updates/`，再经 FileProvider 调起系统安装页，
  不做静默安装；因此新增 `INTERNET` 与 `REQUEST_INSTALL_PACKAGES` 两个权限。

### 0.1.19

- **中英双语界面**：`values/` 改为英文默认、中文移入 `values-zh/`，带数量的文案改成 `plurals`
  （`2000 lines` / `2000 行`）；实例状态与网络模式那几条硬编码中文（运行中 / 残留 / 共享网络…）
  提成了资源。设置页「外观」下新增「语言」项：跟随系统 / 简体中文 / English，走 per-app locales
  （`AppCompatDelegate.setApplicationLocales` + `localeConfig` + `autoStoreLocales`），
  选完系统直接带着新配置重建页面，不需要 `recreate`，Android 13+ 还能在系统设置里单独改这个应用的语言。
  语言名用自称，两种界面下都显示「简体中文 / English」。

### 0.1.18

- **修掉「`/system/bin/sh: script: inaccessible or not found` + `[Process completed (code 127)]`」**：
  会话命令不再包一层设备上的 `script(1)`——Android 17（toybox）里已经没有这个工具，而会话的
  PTY 从来都是 abox 在容器里自己分配的，App 这侧只需要裸字节管道。探测不到 abox 时直接显示
  「未找到 abox」，而不是把字面量 `abox` 丢给 sh 换个 127。
- **修掉整 App 的状态栏重叠**：targetSdk 35 起系统强制 edge-to-edge，内容会画到状态栏底下，
  标题被时钟压住、顶栏动作被电量图标压住。三个页面统一把状态栏（含刘海）高度补进顶栏、
  手势条高度补进页面底部（`Insets.kt`）；状态栏图标配色按主题走，终端页恒深色所以不翻转。
- **终端顶栏动作换成图标按钮**（适配 / 粘贴 / 重连 / 设置 / 关闭），五个文字按钮不再把标题挤到
  折行；长按图标出名称提示，无障碍朗读用同一份文案。
- **修掉返回手势不生效**：targetSdk 35 起系统默认走预测式返回，`onBackPressed()` 根本不再被调用，
  于是「先收键盘、再问要不要断开」的逻辑整段失效。返回逻辑改挂 `OnBackPressedDispatcher`，
  manifest 显式声明 `enableOnBackInvokedCallback`。
- **修掉输入法盖住特殊按键行**：同一套 edge-to-edge 迁移漏了底部——键盘弹出时窗口不再自动让位，
  ESC/CTRL/方向键那两行被输入法压掉。底部 inset 改成取「键盘与手势条里更高的那个」。
- **启动图标改成 Abox 同族终端版**：同一条 A + 安卓脑袋轮廓、同一块玻璃底版，字腔换成屏幕。

