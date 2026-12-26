#!/bin/sh
# 交叉编译 ARM64 bionic 版 User-Mode Linux 内核（ARCH=um SUBARCH=arm64），
# 产物 dist/linux.uml，随 Abox App 装到 /data/local/abox/uml/linux.uml。
#
# 源码基于 https://github.com/liudaoziwa/linux-um-arm64（分支 um-arm64，GPL-2.0），
# 已打入 patches/um-arm64-bionic-smp.patch（Android/bionic 上 SMP 稳定性与 hostfs
# 属主修复）与 patches/um-arm64-hostswap.patch（memfd 支撑客户机内存，共享 Android
# zRAM swap），并重新打包成 _dl/linux-um-arm64.tar.gz 通过 Git LFS 入库。
# 构建方式沿用其 tools/um-arm64/harness/build-bionic.sh：用 clang shim 在 kbuild
# 的命令行末尾追加 --target=aarch64-linux-android30，让内核自己识别 bionic 并静态链接。
# clone 后执行 `git lfs pull` 即得打过补丁的源码包；本脚本完全离线编译，不再下载。
# _dl/ 常驻源码包、_src/ 常驻解压树，所以 dist 里没有产物时可以完全离线重编。
set -e

DIR=$(cd "$(dirname "$0")" && pwd)
DL="$DIR/_dl"
SRC="$DIR/_src"
BUILD="$DIR/_build"
OUT="$(cd "$DIR/.." && pwd)/dist"
TAR="$DL/linux-um-arm64.tar.gz"
PATCH="$DIR/patches/um-arm64-bionic-smp.patch"
PATCH_HOSTSWAP="$DIR/patches/um-arm64-hostswap.patch"
TARGET="$OUT/linux.uml"
API=${API:-30}

log() { echo "[uml] $*"; }
die() { echo "[uml] ERROR: $*" >&2; exit 1; }

setup_toolchain() {
  if [ -n "${ANDROID_NDK_HOME:-}" ] && [ -d "$ANDROID_NDK_HOME" ]; then
    NDK="$ANDROID_NDK_HOME"
  elif [ -n "${NDK:-}" ] && [ -d "$NDK" ]; then
    NDK="$NDK"
  elif [ -d "$HOME/Android/Sdk/ndk" ]; then
    NDK=$(ls -d "$HOME/Android/Sdk/ndk"/* | sort -V | tail -1)
  else
    die "找不到 Android NDK（设置 ANDROID_NDK_HOME 或安装到 ~/Android/Sdk/ndk）"
  fi
  TOOL="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
  [ -x "$TOOL/clang" ] || die "NDK 里找不到 $TOOL/clang"
  log "NDK=$NDK API=$API"
}

# 源码包随仓库以 Git LFS 分发，绝不联网下载；缺失或仍是 LFS 指针时直接报错。
check_tar() {
  if [ ! -s "$TAR" ]; then
    die "缺少 $TAR：请先执行 git lfs pull 获取打过补丁的 UML 内核源码包"
  fi
  if head -c 45 "$TAR" | grep -q 'version https://git-lfs.github.com/spec/v1'; then
    die "$TAR 是 Git LFS 指针文件：请先执行 git lfs pull（源码包不再联网下载）"
  fi
  log "源码包已存在：$TAR"
}

ensure_patch() {
  [ -f "$PATCH" ] || die "缺少补丁文件 $PATCH"
  [ -f "$PATCH_HOSTSWAP" ] || die "缺少补丁文件 $PATCH_HOSTSWAP"
  if ! grep -q '__real_malloc(size)' "$SRC/arch/um/os-Linux/main.c" ||
     ! grep -q 'cpu_key_ready' "$SRC/arch/um/os-Linux/smp.c" ||
     ! grep -q 'hostfs_owner' "$SRC/fs/hostfs/hostfs_kern.c"; then
    log "检测到未打 SMP/hostfs 补丁的源码，自动应用 $PATCH"
    (cd "$SRC" && patch -p1 -s < "$PATCH") || die "应用 UML 内核 SMP/hostfs 补丁失败"
  fi
  if ! grep -q 'host_swap_enabled' "$SRC/arch/um/os-Linux/mem.c"; then
    log "检测到未打 hostswap 补丁的源码，自动应用 $PATCH_HOSTSWAP"
    (cd "$SRC" && patch -p1 -s < "$PATCH_HOSTSWAP") || die "应用 UML 内核 hostswap 补丁失败"
  fi
}

extract() {
  check_tar
  mkdir -p "$SRC"
  if [ ! -f "$SRC/Makefile" ]; then
    log "解压打过补丁的源码到 $SRC"
    # -m 不恢复 mtime：某些文件系统（FUSE/沙箱）不支持 utime
    tar -xzmf "$TAR" -C "$SRC" --strip-components=1
  fi
  [ -f "$SRC/Makefile" ] || die "解压后找不到 Makefile"
  ensure_patch
}

build() {
  setup_toolchain
  extract
  mkdir -p "$BUILD/shim" "$OUT"
  cat > "$BUILD/shim/clang" <<EOF
#!/bin/sh
exec $TOOL/clang "\$@" --target=aarch64-linux-android$API
EOF
  chmod +x "$BUILD/shim/clang"
  cp "$BUILD/shim/clang" "$BUILD/shim/clang++"
  # 沙箱/FUSE 文件系统可能不支持 utime，kbuild 的 touch 戳文件会直接失败；
  # 一次性构建不依赖 mtime，用空实现代替（文件不存在时补一个空文件）。
  cat > "$BUILD/shim/touch" <<'EOF'
#!/bin/sh
for f in "$@"; do
  case "$f" in -*) continue ;; esac
  [ -e "$f" ] || : > "$f"
done
EOF
  chmod +x "$BUILD/shim/touch"
  for t in ld.lld llvm-ar llvm-nm llvm-objcopy llvm-objdump llvm-readelf llvm-strip; do
    ln -sf "$TOOL/$t" "$BUILD/shim/$t"
  done
  export PATH="$BUILD/shim:$TOOL:$PATH"
  # 宿主环境可能注入 rm 的 shell 函数（BASH_ENV），子进程 make 调 rm 时会失败；恢复为系统命令
  unset -f rm 2>/dev/null || true
  unset BASH_ENV 2>/dev/null || true
  HOST_ARGS="HOSTCC=/usr/bin/clang HOSTCXX=/usr/bin/clang++"
  export KBUILD_BUILD_TIMESTAMP="Thu Jan  1 00:00:00 UTC 1970"
  export KBUILD_BUILD_USER=um
  export KBUILD_BUILD_HOST=arm64

  cd "$SRC"
  log "defconfig（ARCH=um SUBARCH=arm64 LLVM=1）..."
  make O="$BUILD" ARCH=um SUBARCH=arm64 LLVM=1 $HOST_ARGS -j"$(nproc)" defconfig >/dev/null
  # 启用 SMP 让 UML 支持多核（ncpus= 引导参数决定实际核数）；
  # NR_CPUS 只是上限，设 8 足以覆盖手机/平板，运行时由 ncpus= 钳到 <= 宿主机核数。
  # 启用 task/delay/I/O accounting（iotop 等工具依赖）：
  # TASKSTATS -> TASK_DELAY_ACCT（提供 /proc/sys/kernel/task_delayacct）、
  #              TASK_XACCT -> TASK_IO_ACCOUNTING（提供 /proc/<pid>/io 与 taskstats netlink）。
  "$SRC/scripts/config" --file "$BUILD/.config" \
    -e STATIC_LINK -e UML_NET_VECTOR -e SMP -d VMAP_STACK --set-val NR_CPUS 8 \
    -e TASKSTATS -e TASK_DELAY_ACCT -e TASK_XACCT -e TASK_IO_ACCOUNTING
  make O="$BUILD" ARCH=um SUBARCH=arm64 LLVM=1 $HOST_ARGS -j"$(nproc)" olddefconfig >/dev/null
  log "编译内核（静态 bionic）..."
  make O="$BUILD" ARCH=um SUBARCH=arm64 LLVM=1 $HOST_ARGS -j"$(nproc)" linux
  [ -f "$BUILD/linux" ] || die "编译完成但没有产出 $BUILD/linux"
  cp "$BUILD/linux" "$TARGET"
  chmod 755 "$TARGET"
  file -b "$TARGET" | grep -q 'ARM aarch64' || die "$TARGET 不是 aarch64 ELF"
  log "产物 $TARGET（$(du -h "$TARGET" | cut -f1)）"
}

clean() {
  if [ -f "$SRC/Makefile" ] && [ -f "$BUILD/.config" ]; then
    (cd "$SRC" && make O="$BUILD" ARCH=um SUBARCH=arm64 clean >/dev/null 2>&1) || true
  fi
  rm -rf "$BUILD"
  rm -f "$TARGET"
  log "已清理编译产物，保留 $DL 与 $SRC"
}

case "${1:-all}" in
  fetch) check_tar ;;
  extract) extract ;;
  build) build ;;
  clean) clean ;;
  all) check_tar; build ;;
  *) sed -n '2,11p' "$0"; exit 1 ;;
esac
