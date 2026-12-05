# abox —— 目标产物是 Android 可执行文件（静态、无 cgo）
#
# make            构建 Android arm64 二进制（默认目标）
# make host       构建 PC 本机二进制，只用于跑单测和 scripts/e2e.sh
# make push       adb push 到已 root 的设备
# make module     打包 Magisk 模块 zip（把 abox 装进 /system/bin，系统可直接调用）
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
VERSION    := $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/cli/root.go)
LDFLAGS    := -s -w -X abox/internal/cli.BuildTime=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)
GOFLAGS    := -trimpath
ANDROID64  := $(OUT)/$(BIN)-android-arm64
MODULE     := $(OUT)/$(BIN)-module-v$(VERSION).zip
ANDROID32  := $(OUT)/$(BIN)-android-arm
HOSTOS     := $(shell go env GOOS)
HOSTARCH   := $(shell go env GOARCH)

# gobuild 生成一条交叉编译命令：$(call gobuild,GOOS,GOARCH[,GOARM])
gobuild = CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2)$(if $(3), GOARM=$(3)) go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o

.DEFAULT_GOAL := build

.PHONY: help build android android-arm64 android-arm32 host test vet fmt lint e2e clean install 	push push-check dist module module-install version

help: ## 显示可用目标
	@echo "abox v$(VERSION)  目标平台: Android arm64（本机 $(HOSTOS)/$(HOSTARCH) 只用于测试）"
	@echo ""
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_-]+:.*?## / {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo ""
	@echo "  产物: $(ANDROID64) / $(ANDROID32) 是 Android 可执行文件；$(HOSTBIN)/$(BIN) 是 PC 测试用的"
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

dist: android-arm64 android-arm32 ## 打包全部 Android 产物
	@echo "Android 产物："
	@ls -lh $(OUT)

module: android-arm64 android-arm32 ## 打包 Magisk 模块 zip（刷完后 /system/bin/abox 进 PATH）
	@./scripts/build-module.sh

module-install: module ## 推到设备并调用 magisk --install-module 安装（需已装 Magisk）
	@adb push $(MODULE) /sdcard/dl-$(BIN)-module.zip >/dev/null
	@adb shell su -c 'magisk --install-module /sdcard/dl-$(BIN)-module.zip' ; \
		rc=$$?; adb shell rm -f /sdcard/dl-$(BIN)-module.zip; \
		if [ $$rc -ne 0 ]; then \
			echo "magisk 命令不可用：请在 Magisk App 里「模块 → 从本地安装」，zip 在 $(MODULE)"; \
			echo "APatch/KernelSU 用户可执行：adb push $(MODULE) /sdcard/ 后在各自管理器里安装"; \
		else echo "已安装，重启后生效：adb shell su -c 'abox version'"; fi
