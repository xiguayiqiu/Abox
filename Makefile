# abox —— 目标产物是 Android 可执行文件（静态、无 cgo）
#
# make            构建 Android arm64 二进制（默认目标）
# make host       构建 PC 本机二进制，只用于跑单测和 scripts/e2e.sh
# make push       adb push 到已 root 的设备
#
# 本项目不再提供 Magisk/APatch/KernelSU 模块：二进制由 App 原子写到
# /data/local/abox/bin/abox，root shell 的 PATH 靠软链接进管理器的持久 bin 目录。
#
# 版本号有两个来源：abox 二进制取 cmd/abox/main.go 的 VERSION 常量（v0.3.5），
# App 取 Abox-app-android/app/build.gradle 的 versionName（带 +pN 修订号）。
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

# arun：容器内的服务管理器，独立 Go module（Arun/），跟着 App 装进容器
ARUN        := arun
ARUNDIR     := Arun
ARUN64      := $(OUT)/$(ARUN)-android-arm64
ARUN32      := $(OUT)/$(ARUN)-android-arm
ARUNHOST    := $(HOSTBIN)/$(ARUN)
ARUNMAN_EN  := $(OUT)/arun.8.gz
ARUNDOK_ZH  := $(OUT)/arun.zh.txt
# 随 arun 一起装进容器的东西（手册页等）改了就把这个 +1：
# 它是 arun.version 的一部分，容器里那份标记不匹配就会重新安装，不必先升 arun 版本
ARUN_PAYLOAD := p11
ARUNVERSION := $(shell sed -n 's/^const VERSION = "\(.*\)"/\1/p' $(ARUNDIR)/main.go)

# Abox App：主程序是 Kotlin 原生（Compose + Material 3），产物名就是发布资产名 Aboxapp-<App 版本>.apk。
APPNATIVE  := Abox-app-android
APPVERSION := $(shell sed -n 's/^[[:space:]]*versionName "\(.*\)"/\1/p' $(APPNATIVE)/app/build.gradle)
APK        := $(OUT)/Aboxapp-v$(APPVERSION).apk
# Android SDK 定位（与 GYcore Makefile 同策略）：优先环境变量，其次默认路径。
# 环境变量可能指向 /opt/android-sdk 这类只有 platform-tools 的目录，Gradle 需要完整 SDK，
# 所以 ~/Android/Sdk 存在时优先用它。
ANDROID_SDK_ROOT ?= $(shell echo "$${ANDROID_HOME:-$${ANDROID_SDK_ROOT:-$$HOME/Android/Sdk}}")
ANDROID_SDK_ROOT := $(shell \
	if [ -d "$(ANDROID_SDK_ROOT)/platforms" ]; then echo "$(ANDROID_SDK_ROOT)"; \
	elif [ -d "$(HOME)/Android/Sdk/platforms" ]; then echo "$(HOME)/Android/Sdk"; \
	else echo "$(ANDROID_SDK_ROOT)"; fi)
# Gradle 9 对过新的 JDK 支持有限，优先 21/17，都没有就用系统 java
JAVA_HOME    ?= $(shell for d in /usr/lib/jvm/java-21-openjdk /usr/lib/jvm/java-21 /usr/lib/jvm/java-17-openjdk; do [ -d "$$d" ] && { echo $$d; break; }; done)

# gobuild 生成一条交叉编译命令：$(call gobuild,GOOS,GOARCH[,GOARM])
gobuild = CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2)$(if $(3), GOARM=$(3)) go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o

.DEFAULT_GOAL := build

.PHONY: help build android android-arm64 android-arm32 arun arun-arm64 arun-arm arun-man arun-host host test vet fmt lint e2e clean install 	push push-check dist install-device version app app-install app-clean qemu qemu-clean vm-e2e

help: ## 显示可用目标
	@echo "abox $(VERSION)  目标平台: Android arm64（本机 $(HOSTOS)/$(HOSTARCH) 只用于测试）"
	@echo ""
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_-]+:.*?## / {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo ""
	@echo "  产物: $(ANDROID64) / $(ANDROID32) 是 Android 可执行文件；$(ARUN64) / $(ARUN32) 是容器内的 arun ($(ARUNVERSION))；$(HOSTBIN)/$(BIN) 是 PC 测试用的"
	@echo "        $(APK) 是 Abox 主程序（Kotlin 原生）安装包，make app 生成"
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

arun: arun-arm64 arun-arm arun-man ## 构建容器内服务管理器 arun（arm64 + armv7 + 手册页）

arun-man: $(ARUNMAN_EN) $(ARUNDOK_ZH) ## 打包 arun 的文档（英文 man 页 + 中文纯文本）

$(ARUNMAN_EN): $(ARUNDIR)/man/arun.8.en.roff
	@mkdir -p $(OUT)
	@gzip -9 -n -c $< > $@
	@echo "产物: $(ARUNMAN_EN)（装到容器 /usr/share/man/man8/arun.8.gz）"

$(ARUNDOK_ZH): $(ARUNDIR)/doc/arun.zh.txt
	@mkdir -p $(OUT)
	@cp $< $@
	@echo "产物: $(ARUNDOK_ZH)（装到容器 /usr/share/doc/arun/arun.zh.txt；中文不做 man 页，groff 排版会拉出空格洞）"

arun-arm64: ## Android arm64 版 arun
	@mkdir -p $(OUT)
	@cd $(ARUNDIR) && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(GOFLAGS) -ldflags '-s -w' -o ../$(ARUN64) .
	@file -b $(ARUN64) | grep -q 'ARM aarch64' || { \
		echo "构建校验失败：$(ARUN64) 不是 arm64 ELF"; exit 1; }
	@echo "产物: $(ARUN64) ($(ARUNVERSION))  大小=$$(ls -lh $(ARUN64) | awk '{print $$5}')"

arun-arm: ## Android armv7 版 arun
	@mkdir -p $(OUT)
	@cd $(ARUNDIR) && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build $(GOFLAGS) -ldflags '-s -w' -o ../$(ARUN32) .
	@file -b $(ARUN32) | grep -q 'ARM, EABI5' || { \
		echo "构建校验失败：$(ARUN32) 不是 armv7 ELF"; exit 1; }
	@echo "产物: $(ARUN32) ($(ARUNVERSION))"

arun-host: ## 本机 arun，只用于跑单测与 scripts/e2e.sh
	@mkdir -p $(HOSTBIN)
	@cd $(ARUNDIR) && CGO_ENABLED=0 go build $(GOFLAGS) -o ../$(ARUNHOST) .
	@echo "产物: $(ARUNHOST)（$(HOSTOS)/$(HOSTARCH)，不是 Android 可执行文件）"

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

test: host arun-host ## 单元测试（abox 与 arun 两个 module）
	go test ./...
	@cd $(ARUNDIR) && go test ./...

vet: ## go vet
	go vet ./...
	@cd $(ARUNDIR) && go vet ./...

fmt: ## 格式化
	gofmt -l -w cmd internal
	@cd $(ARUNDIR) && gofmt -l -w .

lint: fmt vet test ## 格式化 + vet + 测试

# 故意不依赖 host：sudo make e2e 会把 bin/abox 变成 root 所有，之后普通用户再 make 就编不动了
e2e: ## 本机 root 端到端验证（先 make host；需要 sudo 和一个 rootfs 压缩包）
	@test -x $(HOSTBIN)/$(BIN) || { echo "先执行 make host 生成 $(HOSTBIN)/$(BIN)"; exit 1; }
	ABOX_BIN=$(CURDIR)/$(HOSTBIN)/$(BIN) ./scripts/e2e.sh

vm-e2e: host ## 本机验证 abox vm（用假 QEMU 跑通 start/ps/status/console/stop；需要 sudo）
	@sudo ABOX=$(CURDIR)/$(HOSTBIN)/$(BIN) ./scripts/vm-e2e.sh

install: host ## 安装 PC 版本到 /usr/local/bin（sudo make install）
	install -D -m 0755 $(HOSTBIN)/$(BIN) /usr/local/bin/$(BIN)
	@echo "已安装 $(BIN) $(VERSION)（$(HOSTOS)/$(HOSTARCH)）到 /usr/local/bin"

push: ## 按设备 ABI 选产物，rename 覆盖 + md5 校验（arm64/armv7/x86_64 自动匹配）
	@./scripts/push.sh

push-check: ## 只检查设备 ABI 与本地产物是否匹配，不推送
	@./scripts/push.sh --check

clean: app-clean qemu-clean ## 彻底清理编译产物（Go/App/QEMU），保留全部源码与工具链 → 可完全离线重编
	rm -rf $(HOSTBIN) $(OUT)
	@echo "已清理 $(HOSTBIN)/ $(OUT)/、App 构建目录与嵌入 assets、QEMU 编译产物（约 3GB）"
	@echo "保留：Go/App 源码、$(QEMU_DIR)/{build.sh,patches,patches-fs,setjmp-aarch64,_dl,_src,_venv}（离线编译所需）"
	@echo "重新构建：make（abox）→ make app（APK，缺 QEMU 运行时会自动先编）"

version: ## 打印版本
	@echo $(VERSION)

dist: android-arm64 android-arm32 arun-arm64 arun-arm arun-man ## 打包全部 Android 产物（含容器内的 arun）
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
# Abox App —— 主程序（Kotlin 原生，Jetpack Compose + Material 3）
# ---------------------------------------------------------------------------

# ---------------------------------------------------------------------------
# QEMU 运行时 —— 从源码交叉编译（NDK / bionic / 静态链接），abox vm 用它跑虚拟机
# ---------------------------------------------------------------------------
QEMU_DIR := qemu-src
QEMU_TAR := $(OUT)/qemu-android-arm64.tar.gz

qemu: ## 交叉编译 QEMU 运行时（Android arm64，静态），产物 dist/qemu-android-arm64.tar.gz
	@cd $(QEMU_DIR) && ./build.sh all
	@ls -lh $(QEMU_TAR) | awk '{print "     大小: "$$5}'

# dist 里没有运行时才构建（只在文件缺失时触发，不会每次 app 都重编）：
# 源码包常驻 $(QEMU_DIR)/_dl，所以这一步可以完全离线跑
$(QEMU_TAR):
	@echo "dist/qemu-android-arm64.tar.gz 不存在，先交叉编译 QEMU 运行时（离线，源码在 $(QEMU_DIR)/_dl）..."
	@$(MAKE) --no-print-directory qemu

qemu-clean: ## 清 QEMU 编译产物（_build/_prefix/_toolchain/日志 ≈3GB），保留源码 _dl+_src 与 _venv → 离线可重编
	@rm -rf $(QEMU_DIR)/_build $(QEMU_DIR)/_prefix $(QEMU_DIR)/_toolchain $(QEMU_DIR)/_*.log
	@# 旧位置（v0.3.5 之前在 third_party/qemu）的残留，没有脚本引用了，顺手清掉
	@rm -rf third_party/qemu
	@echo "已清编译产物；保留：$(QEMU_DIR)/_dl（源码包）$(QEMU_DIR)/_src（源码树）$(QEMU_DIR)/_venv（meson/ninja）→ 仍可离线重编"
	@echo "重新构建：make qemu"


app: android-arm64 arun-arm64 arun-man $(QEMU_TAR) ## 构建 Abox 主程序（Kotlin 原生）release APK，内置 abox / arun / QEMU 运行时，产物 dist/Aboxapp-<App 版本>.apk
	@command -v java >/dev/null || [ -n "$(JAVA_HOME)" ] || { echo "缺少 JDK（Gradle 需要 17/21）"; exit 1; }
	@echo "嵌入 abox $(VERSION) 与 arun $(ARUNVERSION) 到 $(APPNATIVE)/app/src/main/assets..."
	@mkdir -p $(APPNATIVE)/app/src/main/assets
	@cp $(ANDROID64) $(APPNATIVE)/app/src/main/assets/abox
	@echo $(VERSION) > $(APPNATIVE)/app/src/main/assets/abox.version
	@cp $(ARUN64) $(APPNATIVE)/app/src/main/assets/arun
	@cp $(ARUNMAN_EN) $(APPNATIVE)/app/src/main/assets/arun.8.gz
	@cp $(ARUNDOK_ZH) $(APPNATIVE)/app/src/main/assets/arun.zh.txt
	@echo $(ARUNVERSION)+$(ARUN_PAYLOAD) > $(APPNATIVE)/app/src/main/assets/arun.version
	@# 欢迎页「查看完整条款」读的是这份随 APK 打包的副本，跟着仓库 LICENSE 走
	@# QEMU 运行时是前置目标 $(QEMU_TAR)：dist 里没有就先离线交叉编译（源码常驻 $(QEMU_DIR)/_dl），
	@# 所以 make app 出来的一定是完整 APK（abox + arun + QEMU 运行时），不会漏嵌
	@# 资产名不能带 .gz：aapt2 会自动解压并改名，App 就找不到它了（内容仍是 gzip）
	@cp $(QEMU_TAR) $(APPNATIVE)/app/src/main/assets/qemu-runtime.bin
	@echo "嵌入 QEMU 运行时 $(QEMU_TAR)（$$(du -h $(QEMU_TAR) | cut -f1)）"
	@rm -f $(APPNATIVE)/app/src/main/assets/qemu.tar.gz $(APPNATIVE)/app/src/main/assets/qemu.tar
	@cp LICENSE $(APPNATIVE)/app/src/main/assets/LICENSE.txt
	@# 发行版 logo 的真相在 $(APPNATIVE)/scripts/distroLogos.ts 与 distroBrand.ts 两张表里；
	@# 每次构建重新生成，避免「表里有、 drawable 没有」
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

# make app 会拷进 assets 的构建产物；clean 时一并删掉（LICENSE.txt 是仓库 LICENSE 的副本，留着）
APP_ASSETS := $(addprefix $(APPNATIVE)/app/src/main/assets/,\
	abox abox.version arun arun.8.gz arun.zh.txt arun.version qemu-runtime.bin qemu.tar.gz qemu.tar)

app-clean: ## 清理 Abox 主程序（原生）构建中间产物与嵌入的 assets 二进制（不动 dist 里的 APK）
	@rm -rf $(APPNATIVE)/app/build $(APPNATIVE)/build
	@rm -f $(APP_ASSETS)
	@echo "已清理原生 App 中间产物与嵌入 assets；重新构建：make app"
