#!/bin/sh
# 交叉编译 ARM64 bionic 版 User-Mode Linux 内核（ARCH=um SUBARCH=arm64），
# 产物 dist/linux.uml，随 Abox App 装到 /data/local/abox/uml/linux.uml。
#
# 源码来自 https://github.com/liudaoziwa/linux-um-arm64（分支 um-arm64，GPL-2.0）；
# 构建方式沿用其 tools/um-arm64/harness/build-bionic.sh：用 clang shim 在 kbuild
# 的命令行末尾追加 --target=aarch64-linux-android30，让内核自己识别 bionic 并静态链接。
# _dl/linux-um-arm64.tar.gz 源码包通过 Git LFS 入库（256M，超 GitHub 100MB 单文件限制），
# clone 后执行 `git lfs pull` 即得真实源码包；_dl/ 常驻源码包、_src/ 常驻解压树，
# 所以 dist 里没有产物时可以完全离线重编。
set -e

DIR=$(cd "$(dirname "$0")" && pwd)
DL="$DIR/_dl"
SRC="$DIR/_src"
BUILD="$DIR/_build"
OUT="$(cd "$DIR/.." && pwd)/dist"
TAR="$DL/linux-um-arm64.tar.gz"
URL="https://codeload.github.com/liudaoziwa/linux-um-arm64/tar.gz/refs/heads/um-arm64"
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

fetch() {
  mkdir -p "$DL"
  if [ -s "$TAR" ]; then
    # 未装 git-lfs 的 clone 拿到的是 LFS 指针文本，不是真源码包
    if head -c 45 "$TAR" | grep -q 'version https://git-lfs.github.com/spec/v1'; then
      die "$TAR 是 Git LFS 指针文件：请先执行 git lfs pull（或删除该文件后联网重新下载）"
    fi
    log "源码包已存在：$TAR"
    return
  fi
  log "下载 UML 内核源码 $URL"
  curl -fSL --retry 5 -C - -o "$TAR" "$URL"
}

extract() {
  [ -s "$TAR" ] || die "缺少 $TAR（先跑 ./build.sh fetch）"
  mkdir -p "$SRC"
  if [ ! -f "$SRC/Makefile" ]; then
    log "解压源码到 $SRC"
    # -m 不恢复 mtime：某些文件系统（FUSE/沙箱）不支持 utime
    tar -xzmf "$TAR" -C "$SRC" --strip-components=1
  fi
  [ -f "$SRC/Makefile" ] || die "解压后找不到 Makefile"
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
  "$SRC/scripts/config" --file "$BUILD/.config" -e STATIC_LINK -e UML_NET_VECTOR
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
  fetch) fetch ;;
  extract) fetch; extract ;;
  build) build ;;
  clean) clean ;;
  all) fetch; extract; build ;;
  *) sed -n '2,13p' "$0"; exit 1 ;;
esac
