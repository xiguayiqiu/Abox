# abox —— 目标产物是 Android 可执行文件（静态、无 cgo）
#
# make            构建 Android arm64 二进制（默认目标）
# make host       构建 PC 本机二进制，只用于跑单测和 scripts/e2e.sh
# make push       adb push 到已 root 的设备
#
# 本项目不再提供 Magisk/APatch/KernelSU 模块：二进制由 App 原子写到
# /data/local/abox/bin/abox，root shell 的 PATH 靠软链接进管理器的持久 bin 目录。
#
# 版本号只有一个来源：cmd/abox/main.go 的 VERSION 常量（v0.2.1）。
#
# 两个必须记住的坑：
#   1. 必须 CGO_ENABLED=0：带 cgo 的二进制在 unshare 出的命名空间里
#      会 pthread_create: Invalid argument 直接崩掉。
#   2. 必须显式 GOOS/GOARCH：否则会悄悄编出本机 x86-64 二进制，
#      推到设备上报 "cannot execute binary file"。每个目标构建后都会校验 ELF 架构。

BIN        := abox
OUT        := dist
HOSTBIN    := bin
PKG        := ./cmd/abox
# 版本号唯一来源是 cmd/abox/main.go 的 VERSION 常量
VERSION    := $(shell sed -n 's/^const VERSION = "\(.*\)"/\1/p' cmd/abox/main.go)
LDFLAGS    := -s -w -X abox/internal/cli.BuildTime=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)
GOFLAGS    := -trimpath
ANDROID64  := $(OUT)/$(BIN)-android-arm64
ANDROID32  := $(OUT)/$(BIN)-android-arm
HOSTOS     := $(shell go env GOOS)
HOSTARCH   := $(shell go env GOARCH)

# Abox App：主程序现在是 Kotlin 原生（Compose + Material 3），产物名就是发布资产名 Aboxapp-<版本>.apk；
# 旧版 Wails v3 + Vue 框架保留在 Abox-app/，走 make app-old。
APPDIR     := Abox-app
APPNATIVE  := Abox-app-android
APK        := $(OUT)/Aboxapp-$(VERSION).apk
# 旧版产物刻意与原生版拉开名字（不能只靠大小写区分，且 aboxapp-* 会被更新检查当成发布资产）
APK_OLD    := $(OUT)/aboxapp-wails-$(VERSION).apk
# abox 本体 go:embed 的内置工具目录（按 GOARCH 分）
E2FS_DATA  := internal/e2fs/data
GOPATHBIN  := $(shell go env GOPATH)/bin
# Android SDK / NDK 定位（与 GYcore Makefile 同策略）：优先环境变量，其次默认路径。
# 若环境变量指向的 SDK 没有 NDK，但 ~/Android/Sdk 装了 NDK，则自动改用后者，
# 避免 Gradle/task 定位到 /opt/android-sdk 这类只有 platform-tools 的目录。
ANDROID_SDK_ROOT ?= $(shell echo "$${ANDROID_HOME:-$${ANDROID_SDK_ROOT:-$$HOME/Android/Sdk}}")
ANDROID_SDK_ROOT := $(shell \
	if [ -d "$(ANDROID_SDK_ROOT)/ndk" ]; then echo "$(ANDROID_SDK_ROOT)"; \
	elif [ -d "$(HOME)/Android/Sdk/ndk" ]; then echo "$(HOME)/Android/Sdk"; \
	else echo "$(ANDROID_SDK_ROOT)"; fi)
# NDK 取已安装的最新版本号（side-by-side 目录下 sort -V 最后一个）
NDK_HOME ?= $(shell \
	if [ -n "$$ANDROID_NDK_HOME" ] && [ -d "$$ANDROID_NDK_HOME" ]; then echo "$$ANDROID_NDK_HOME"; \
	else ls -d "$(ANDROID_SDK_ROOT)"/ndk/* 2>/dev/null | sort -V | tail -1; fi)
# Gradle 9 对过新的 JDK 支持有限，优先 21/17，都没有就用系统 java
JAVA_HOME    ?= $(shell for d in /usr/lib/jvm/java-21-openjdk /usr/lib/jvm/java-21 /usr/lib/jvm/java-17-openjdk; do [ -d "$$d" ] && { echo $$d; break; }; done)

# gobuild 生成一条交叉编译命令：$(call gobuild,GOOS,GOARCH[,GOARM])
gobuild = CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2)$(if $(3), GOARM=$(3)) go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o

.DEFAULT_GOAL := build

.PHONY: help build android android-arm64 android-arm32 host test vet fmt lint e2e clean install 	push push-check dist install-device version app app-install app-clean app-old app-old-install app-old-dev app-old-clean terminal e2fsprogs e2fsprogs-arm64 e2fsprogs-arm

help: ## 显示可用目标
	@echo "abox $(VERSION)  目标平台: Android arm64（本机 $(HOSTOS)/$(HOSTARCH) 只用于测试）"
	@echo ""
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_-]+:.*?## / {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo ""
	@echo "  产物: $(ANDROID64) / $(ANDROID32) 是 Android 可执行文件；$(HOSTBIN)/$(BIN) 是 PC 测试用的"
	@echo "        $(APK) 是 Abox 主程序（Kotlin 原生）安装包，make app 生成；旧版 Wails 框架走 make app-old；$(TERMAPK) 是 Abox-Terminal"
	@echo "  不确定设备该用哪个：make push-check（会打印设备 ABI 与需要的架构）"

build: android-arm64 ## 默认：构建 Android arm64 可执行文件

android: android-arm64 ## 同 build

android-arm64: ## Android arm64（APatch/KernelSU 的 64 位设备）
	@mkdir -p $(OUT)
	$(call gobuild,linux,arm64) $(ANDROID64) $(PKG)
	@file -b $(ANDROID64) | grep -q 'ARM aarch64' || { \
		echo "构建校验失败：$(ANDROID64) 不是 arm64 ELF（$$? 实际是 $$(file -b $(ANDROID64) | cut -d, -f2)）"; exit 1; }
	@echo "产物: $(ANDROID64)  [$$(file -b $(ANDROID64) | cut -d, -f1-3 | tr -d '\n')]"
	@ls -lh $(ANDROID64) | awk '{print "     大小: "$$5}'
	@echo "推到设备: make push"

android-arm32: ## Android 32 位 armv7（老设备）
	@mkdir -p $(OUT)
	$(call gobuild,linux,arm,7) $(ANDROID32) $(PKG)
	@file -b $(ANDROID32) | grep -q 'ARM, EABI5' || { \
		echo "构建校验失败：$(ANDROID32) 不是 armv7 ELF"; exit 1; }
	@echo "产物: $(ANDROID32)  [$$(file -b $(ANDROID32) | cut -d, -f1-3 | tr -d '\n')]"

host: ## 当前 PC 平台的二进制，只用于 make test / make e2e
	@mkdir -p $(HOSTBIN)
	$(call gobuild,$(HOSTOS),$(HOSTARCH)) $(HOSTBIN)/$(BIN) $(PKG)
	@echo "产物: $(HOSTBIN)/$(BIN)（$(HOSTOS)/$(HOSTARCH)，不是 Android 可执行文件）"

test: host ## 单元测试
	go test ./...

vet: ## go vet
	go vet ./...

fmt: ## 格式化
	gofmt -l -w cmd internal

lint: fmt vet test ## 格式化 + vet + 测试

# 故意不依赖 host：sudo make e2e 会把 bin/abox 变成 root 所有，之后普通用户再 make 就编不动了
e2e: ## 本机 root 端到端验证（先 make host；需要 sudo、e2fsprogs、一个 rootfs 压缩包）
	@test -x $(HOSTBIN)/$(BIN) || { echo "先执行 make host 生成 $(HOSTBIN)/$(BIN)"; exit 1; }
	ABOX_BIN=$(CURDIR)/$(HOSTBIN)/$(BIN) ./scripts/e2e.sh

install: host ## 安装 PC 版本到 /usr/local/bin（sudo make install）
	install -D -m 0755 $(HOSTBIN)/$(BIN) /usr/local/bin/$(BIN)
	@echo "已安装 $(BIN) $(VERSION)（$(HOSTOS)/$(HOSTARCH)）到 /usr/local/bin"

push: ## 按设备 ABI 选产物，rename 覆盖 + md5 校验（arm64/armv7/x86_64 自动匹配）
	@./scripts/push.sh

push-check: ## 只检查设备 ABI 与本地产物是否匹配，不推送
	@./scripts/push.sh --check

clean: ## 清理构建产物
	rm -rf $(HOSTBIN) $(OUT)
	@echo "已清理 $(HOSTBIN)/ 与 $(OUT)/"

version: ## 打印版本
	@echo $(VERSION)

dist: e2fsprogs android-arm64 android-arm32 ## 打包全部 Android 产物（含内置 e2fsprogs）
	@echo "Android 产物："
	@ls -lh $(OUT)

# 把 arm64 产物装到设备：原子 mv 到唯一落点，再补 root shell 的 PATH 软链接。
# 不 cp 原地覆盖——那会让正在跑的 daemon 的 /proc/self/exe 变成 (deleted)。
install-device: android-arm64 ## 推 arm64 二进制到设备唯一落点 /data/local/abox/bin/abox 并补 PATH
	@adb get-state >/dev/null 2>&1 || { echo "未检测到设备（adb devices 为空）"; exit 1; }
	@adb push $(ANDROID64) /data/local/tmp/abox.new >/dev/null
	@adb shell su -c 'mkdir -p /data/local/abox/bin && mv /data/local/tmp/abox.new /data/local/abox/bin/abox && chmod 755 /data/local/abox/bin/abox && /data/local/abox/bin/abox version'
	@adb push scripts/abox-path.sh /data/local/tmp/abox-path.sh >/dev/null
	@adb shell su -c 'mkdir -p /data/adb/service.d && cp /data/local/tmp/abox-path.sh /data/adb/service.d/abox-path.sh && chmod 755 /data/adb/service.d/abox-path.sh'
	@adb shell su -c 'sh /data/adb/service.d/abox-path.sh; command -v abox'
	@# 旧版是 Magisk 模块，留着会和管理器列表互相冒充，装完顺手清掉
	@adb shell su -c 'test -d /data/adb/modules/abox && rm -rf /data/adb/modules/abox && echo "已移除旧模块 /data/adb/modules/abox" || true'
	@# 模块删了，/system/bin/abox 就是它留下的孤儿 bind mount；它排在 PATH 最前面，
	@# 不卸载就永远敲到旧副本（umount 之后还要 rm 掉 tmpfs 里的 0 字节占位文件）
	@adb shell su -c 'if [ -e /system/bin/abox ] && [ ! -d /data/adb/modules/abox ]; then umount /system/bin/abox 2>/dev/null; rm -f /system/bin/abox 2>/dev/null; fi; command -v abox'
# ---------------------------------------------------------------------------
# Abox App（Wails v3，Android APK）
#   App 内置 abox 二进制与 Magisk 模块 zip（make app 自动生成到 Abox-app/embed/）。
#   依赖：wails3 CLI、go-task（go install github.com/go-task/task/v3/cmd/task@latest）、
#   Android SDK（platform 35 + build-tools + NDK r26+）、JDK 17/21、node/npm。
# ---------------------------------------------------------------------------

e2fsprogs: e2fsprogs-arm64 e2fsprogs-arm ## 交叉编译 e2fsprogs（arm64 + armv7），go:embed 打进 abox 本体

# 产物按 GOARCH 落到 internal/e2fs/data/，编 Android 二进制时自动带上；
# 已存在就跳过，重新生成请先删对应目录（脚本自己会重编）。
e2fsprogs-arm64: $(E2FS_DATA)/arm64/mke2fs ## 只编 arm64
e2fsprogs-arm: $(E2FS_DATA)/arm/mke2fs ## 只编 armv7

$(E2FS_DATA)/arm64/mke2fs:
	@ANDROID_NDK_HOME=$(NDK_HOME) ANDROID_HOME=$(ANDROID_SDK_ROOT) ./scripts/build-e2fsprogs.sh arm64

$(E2FS_DATA)/arm/mke2fs:
	@ANDROID_NDK_HOME=$(NDK_HOME) ANDROID_HOME=$(ANDROID_SDK_ROOT) ./scripts/build-e2fsprogs.sh arm

# Android 二进制必须带着内置工具重编，否则 App 装到设备上还是没 mke2fs：
# make 顺序执行，先触发 e2fsprogs 落地，再编出 embed 了工具的 abox 本体。
# App 自己不再单独打包 e2fsprogs——磁盘工具能力在 abox 本体里，App 只内置 abox。

# Abox-Terminal：Android 原生（Kotlin）终端应用，独立 Gradle 工程、独立安装。
# 与 Abox 主应用互不依赖：make terminal 只产出自己的 APK，不塞进 Abox App。
TERMDIR    := Abox-terminal
TERMVERSION := $(shell sed -n 's/.*versionName "\([^"]*\)".*/\1/p' $(TERMDIR)/app/build.gradle | head -1)
TERMRELAPK := $(TERMDIR)/app/build/outputs/apk/release/app-release.apk
TERMAPK    := $(OUT)/abox-terminal-$(TERMVERSION).apk

terminal: ## 构建 Abox-Terminal release APK（独立应用，产物在 dist/）
	@command -v java >/dev/null || [ -n "$(JAVA_HOME)" ] || { echo "缺少 JDK（Gradle 需要 17/21）"; exit 1; }
	@echo "构建 Abox-Terminal $(TERMVERSION)（JAVA=$(JAVA_HOME)）..."
	@cd $(TERMDIR) && ANDROID_HOME=$(ANDROID_SDK_ROOT) ANDROID_SDK_ROOT=$(ANDROID_SDK_ROOT) \
		$(if $(JAVA_HOME),JAVA_HOME=$(JAVA_HOME) PATH="$(JAVA_HOME)/bin:$$PATH") ./gradlew :app:assembleRelease --console=plain -q
	@mkdir -p $(OUT)
	@cp $(TERMRELAPK) $(TERMAPK)
	@echo "产物: $(TERMAPK)  [独立安装：adb install 或分发 APK]"

# ---------------------------------------------------------------------------
# Abox App —— 主程序（Kotlin 原生，Jetpack Compose + Material 3）
# ---------------------------------------------------------------------------

app: e2fsprogs android-arm64 ## 构建 Abox 主程序（Kotlin 原生）release APK，内置 abox 二进制，产物 dist/Aboxapp-<版本>.apk
	@command -v java >/dev/null || [ -n "$(JAVA_HOME)" ] || { echo "缺少 JDK（Gradle 需要 17/21）"; exit 1; }
	@echo "嵌入 abox $(VERSION) 到 $(APPNATIVE)/app/src/main/assets..."
	@mkdir -p $(APPNATIVE)/app/src/main/assets
	@cp $(ANDROID64) $(APPNATIVE)/app/src/main/assets/abox
	@# 欢迎页「查看完整条款」读的是这份随 APK 打包的副本，跟着仓库 LICENSE 走
	@cp LICENSE $(APPNATIVE)/app/src/main/assets/LICENSE.txt
	@# 发行版 logo 的真相在前端两张表里；每次构建重新生成，避免「前端有、原生没有」
	@$(APPNATIVE)/scripts/gen-distro-icons.sh >/dev/null
	@echo "构建 Abox 主程序（SDK=$(ANDROID_SDK_ROOT) JAVA=$(or $(JAVA_HOME),系统)）..."
	@cd $(APPNATIVE) && ANDROID_HOME=$(ANDROID_SDK_ROOT) ANDROID_SDK_ROOT=$(ANDROID_SDK_ROOT) \
		$(if $(JAVA_HOME),JAVA_HOME=$(JAVA_HOME) PATH="$(JAVA_HOME)/bin:$$PATH") ./gradlew :app:assembleRelease --console=plain -q
	@mkdir -p $(OUT)
	@cp $(APPNATIVE)/app/build/outputs/apk/release/app-release.apk $(APK)
	@echo "产物: $(APK)"
	@ls -lh $(APK) | awk '{print "     大小: "$$5}'
	@echo "安装到设备: make app-install"

app-install: app ## adb install 把 Abox 主程序（原生）装到已连接设备
	@adb get-state >/dev/null 2>&1 || { echo "未检测到设备（adb devices 为空）"; exit 1; }
	@adb install -r $(APK) && echo "已安装 $(APK)。首次操作容器会弹 Root 授权"
	@adb shell am force-stop com.yiqiu.gycore.abox 2>/dev/null || true
	@echo "已停止旧实例；重新打开 App 即是最新 UI（adb install -r 不会自动重启运行中的 App）"

app-clean: ## 清理 Abox 主程序（原生）构建中间产物（不动 dist 里的 APK）
	@rm -rf $(APPNATIVE)/app/build $(APPNATIVE)/build
	@echo "已清理原生 App 中间产物；重新构建：make app"

# ---------------------------------------------------------------------------
# 旧版框架：Abox App（Wails v3 + Vue3，产物 dist/aboxapp-<版本>.apk）
#
# 主程序已经换成 Kotlin 原生（make app）。这套保留到原生版功能对齐为止，
# 用来对照行为、验证旧设备上的安装，不再是默认构建路径。
# ---------------------------------------------------------------------------

app-old: e2fsprogs android-arm64 ## 构建旧版 Wails 框架的 Abox App（对照用，不进 make app 的默认路径）
	@command -v wails3 >/dev/null || [ -x $(GOPATHBIN)/wails3 ] || { \
		echo "缺少 wails3 CLI：go install github.com/wailsapp/wails/v3/cmd/wails3@latest"; exit 1; }
	@command -v task >/dev/null || [ -x $(GOPATHBIN)/task ] || { \
		echo "缺少 go-task：go install github.com/go-task/task/v3/cmd/task@latest"; exit 1; }
	@if [ -z "$(NDK_HOME)" ] || [ ! -d "$(NDK_HOME)" ]; then \
		echo "未找到 Android NDK（当前 SDK: $(ANDROID_SDK_ROOT)）。"; \
		echo "  安装：sdkmanager 'ndk;26.3.11579264'，或设置 ANDROID_NDK_HOME / ANDROID_HOME 指向含 ndk/ 的 SDK"; \
		exit 1; \
	fi
	@echo "嵌入 abox $(VERSION) 到旧版 App..."
	@mkdir -p $(APPDIR)/embed
	@cp $(ANDROID64) $(APPDIR)/embed/abox
	@rm -rf $(APPDIR)/embed/e2fs
	@# 欢迎页的「查看完整条款」读的是这个随 APK 打包的副本，跟着仓库 LICENSE 走
	@cp LICENSE $(APPDIR)/frontend/public/LICENSE.txt
	@$(APPDIR)/scripts/gen-android-icons.sh
	@echo "构建旧版 Abox App（SDK=$(ANDROID_SDK_ROOT) NDK=$(notdir $(NDK_HOME)) JAVA=$(or $(JAVA_HOME),系统)）..."
	@cd $(APPDIR) && PATH="$(GOPATHBIN):$$PATH" ANDROID_HOME=$(ANDROID_SDK_ROOT) \
		ANDROID_SDK_ROOT=$(ANDROID_SDK_ROOT) ANDROID_NDK_HOME=$(NDK_HOME) \
		$(if $(JAVA_HOME),JAVA_HOME=$(JAVA_HOME)) task android:package PRODUCTION=true ARCH=arm64
	@mkdir -p $(OUT)
	@cp $(APPDIR)/bin/aboxapp.apk $(APK_OLD)
	@echo "产物: $(APK_OLD)（旧版 Wails 框架）"
	@ls -lh $(APK_OLD) | awk '{print "     大小: "$$5}'

app-old-install: app-old ## adb install 旧版 Wails 框架的 Abox App（会和原生版互相覆盖安装）
	@adb get-state >/dev/null 2>&1 || { echo "未检测到设备（adb devices 为空）"; exit 1; }
	@echo "注意：与原生版同一个 applicationId，装上会覆盖现有安装"
	@adb install -r $(APK_OLD) && echo "已安装 $(APK_OLD)"
	@adb shell am force-stop com.yiqiu.gycore.abox 2>/dev/null || true

app-old-dev: ## 旧版 Abox App 桌面调试模式（Linux，需 webkit2gtk 依赖）
	@cd $(APPDIR) && PATH="$(GOPATHBIN):$$PATH" task dev

app-old-clean: ## 清理旧版 Wails App 构建中间产物（不动 dist 里的 APK）
	@rm -rf $(APPDIR)/bin $(APPDIR)/frontend/node_modules $(APPDIR)/frontend/dist
	@rm -rf $(APPDIR)/build/android/app/build $(APPDIR)/build/android/build $(APPDIR)/build/android/.gradle
	@find $(APPDIR)/build/android/app/src/main/jniLibs -name '*.so' -delete 2>/dev/null || true
	@echo "已清理旧版 App 中间产物；重新构建：make app-old"