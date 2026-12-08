#!/usr/bin/env bash
# 交叉编译 e2fsprogs 静态二进制（Android arm64），go:embed 进 abox 本体，App 与 make push 带的都是它。
#
# 为什么需要：abox img create/mkfs/rootfs/resize 依赖真实 e2fsprogs
#   mke2fs（含 -d 目录播种）、e2fsck、resize2fs、debugfs、dumpe2fs、tune2fs，
#   busybox 的精简 mke2fs 不满足；stock Android 没有这些，故打进 App/模块。
#
# 依赖：Android NDK（clang/llvm-*）、make、网络（首次下载源码）。
# 产物：dist/e2fsprogs-android-<arch>/ 下的 6 个静态二进制 + mke2fs.conf + VERSION
#       同时拷一份到 internal/e2fs/data/<goarch>/，由 go:embed 打进 abox 本体。
#
# 用法：
#   ./scripts/build-e2fsprogs.sh            # 默认 arm64
#   ./scripts/build-e2fsprogs.sh arm64 arm  # 追加 armv7（可能需额外补丁）
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT="$ROOT/dist"
CACHE="$ROOT/.cache/e2fsprogs"
EMBED="$ROOT/internal/e2fs/data"
VERSION="${E2FSPROGS_VERSION:-1.47.4}"
SRC="e2fsprogs-${VERSION}"
API=21

# NDK 定位（与 Makefile 同策略）
SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$HOME/Android/Sdk}}"
NDK="${ANDROID_NDK_HOME:-$(ls -d "$SDK"/ndk/* 2>/dev/null | sort -V | tail -1)}"
[ -d "$NDK" ] || { echo "未找到 NDK（设 ANDROID_NDK_HOME 或装到 $SDK/ndk）" >&2; exit 1; }
TC="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
[ -d "$TC" ] || TC="$NDK/toolchains/llvm/prebuilt/darwin-x86_64/bin"
[ -d "$TC" ] || { echo "NDK 工具链目录不存在" >&2; exit 1; }

fetch_source() {
  mkdir -p "$CACHE"
  if [ -d "$CACHE/$SRC" ]; then return; fi
  echo "[e2fs] 下载源码 $SRC …"
  local base="https://cdn.kernel.org/pub/linux/kernel/people/tytso/e2fsprogs/v${VERSION}"
  ( cd "$CACHE" && curl -fL --retry 3 --max-time 600 -O "$base/${SRC}.tar.gz" )
  tar xf "$CACHE/${SRC}.tar.gz" -C "$CACHE"

  # bionic 兼容补丁：ismounted.c 无条件用 glibc 专有的 hasmntopt（MNTOPT_RO 由
  # bionic mntent.h 定义但无 hasmntopt），限定为仅 glibc 才走该分支。
  sed -i.bak 's|#ifdef MNTOPT_RO|#if defined(MNTOPT_RO) \&\& defined(__GLIBC__)|' \
    "$CACHE/$SRC/lib/ext2fs/ismounted.c"
  # getrandom/getentropy 在 API<28 的 bionic 未声明，交叉编译时 configure 无法探测，
  # 强制为无 → 退回 /dev/urandom。
  echo "[e2fs] 源码就绪：$CACHE/$SRC"
}

# 静态二进制要在 Android 12+ 上跑得同时满足两个对齐要求（详见 scripts/fix-e2fs-phdr.py）：
#   1) PT_LOAD >= 16KB：Android 15 起的 16KB 页内核会拒载 4KB 对齐的二进制。
#      只在链接这 6 个工具时加 -z max-page-size=16384，不塞进全局 LDFLAGS——
#      源码树里的 check/test 程序经不起这个组合（实测会连带炸掉 make libs）。
#   2) PT_TLS >= 64（arm64）：NDK r26 的 clang 用 emulated TLS，段里那 8 字节来自
#      bionic libc.a，链接期加对齐变量抬不上去，只能改 program header。
TOOL_LDFLAGS="-static -Wl,-z,max-page-size=16384"

build_arch() {
  local arch="$1" triple cc cxx outdir srcdir embeddir goarch
  case "$arch" in
    arm64) triple="aarch64-linux-android"; cc="aarch64-linux-android${API}-clang"; cxx="aarch64-linux-android${API}-clang++"; goarch="arm64" ;;
    # 32 位 NDK wrapper 叫 armv7a-linux-androideabi<api>-clang（没有 arm-linux-androideabi<api>-clang），
    # 但它接受 --host=arm-linux-androideabi 这套 triple。
    arm)   triple="arm-linux-androideabi"; cc="armv7a-linux-androideabi${API}-clang"; cxx="armv7a-linux-androideabi${API}-clang++"; goarch="arm" ;;
    *) echo "不支持 arch: $arch（arm64|arm）" >&2; return 1 ;;
  esac
  outdir="$OUT/e2fsprogs-android-$arch"
  embeddir="$EMBED/$goarch"
  srcdir="$CACHE/$SRC"
  fetch_source

  echo "[e2fs/$arch] configure …"
  (
    cd "$srcdir"
    export PATH="$TC:$PATH"
    export CC="$cc" CXX="$cxx" AR=llvm-ar RANLIB=llvm-ranlib STRIP=llvm-strip
    export CFLAGS=-O2
    export CXXFLAGS="$CFLAGS"
    export LDFLAGS=-static
    make distclean >/dev/null 2>&1 || true
    if ! ./configure \
      --build=x86_64-unknown-linux-gnu \
      --host="$triple" \
      --prefix=/usr \
      --disable-nls --disable-e2initrd-helper \
      ac_cv_func_getrandom=no ac_cv_func_getentropy=no \
      > "$CACHE/build-$arch-configure.log" 2>&1; then
      echo "[e2fs/$arch] configure 失败，最后几行：" >&2
      tail -5 "$CACHE/build-$arch-configure.log" >&2
      exit 1
    fi

    echo "[e2fs/$arch] make（只构建需要的目标，跳过 e4defrag/chattr 等）…"
    # 先把这 6 个产物删掉：换 LDFLAGS 不会让 make 觉得目标过期，
    # 不删就会复用上一次 4KB 对齐的旧二进制，验证阶段才发现设备拒载。
    rm -f misc/mke2fs misc/tune2fs misc/dumpe2fs e2fsck/e2fsck.static \
          resize/resize2fs debugfs/debugfs
    if ! { make libs                                        > "$CACHE/build-$arch.log" 2>&1 &&
           make -C misc LDFLAGS="$TOOL_LDFLAGS" mke2fs tune2fs dumpe2fs            >> "$CACHE/build-$arch.log" 2>&1 &&
           make -C e2fsck LDFLAGS="$TOOL_LDFLAGS" LDFLAGS_STATIC="$TOOL_LDFLAGS" e2fsck.static >> "$CACHE/build-$arch.log" 2>&1 &&
           make -C resize LDFLAGS="$TOOL_LDFLAGS" resize2fs                        >> "$CACHE/build-$arch.log" 2>&1 &&
           make -C debugfs LDFLAGS="$TOOL_LDFLAGS" debugfs                         >> "$CACHE/build-$arch.log" 2>&1; }; then
      echo "[e2fs/$arch] make 失败，最后几行：" >&2
      tail -5 "$CACHE/build-$arch.log" >&2
      exit 1
    fi
  )

  mkdir -p "$outdir"
  # bionic 对 PT_TLS 的最低对齐要求（arm64 是 64，32 位 ARM 是 8）。
  local need_tls=8
  [ "$arch" = arm64 ] && need_tls=64
  declare -A srcs=(
    [mke2fs]="$srcdir/misc/mke2fs"
    [tune2fs]="$srcdir/misc/tune2fs"
    [dumpe2fs]="$srcdir/misc/dumpe2fs"
    [e2fsck]="$srcdir/e2fsck/e2fsck.static"
    [resize2fs]="$srcdir/resize/resize2fs"
    [debugfs]="$srcdir/debugfs/debugfs"
  )
  local n=0
  for t in mke2fs e2fsck resize2fs tune2fs debugfs dumpe2fs; do
    local f="${srcs[$t]}"
    if [ -f "$f" ]; then
      "$TC/llvm-strip" "$f" 2>/dev/null || true
      python3 "$ROOT/scripts/fix-e2fs-phdr.py" "$f" --tls-align "$need_tls" >/dev/null ||
        { echo "[e2fs/$arch] $t 修 PT_TLS 对齐失败" >&2; return 1; }
      cp -f "$f" "$outdir/$t"; n=$((n+1))
    else
      echo "  ! 缺 $t（见 $CACHE/build-$arch.log）" >&2
    fi
  done
  cp -f "$srcdir/misc/mke2fs.conf" "$outdir/mke2fs.conf" 2>/dev/null || true
  echo "$VERSION" > "$outdir/VERSION"

  [ "$n" -eq 6 ] || { echo "[e2fs/$arch] 只产出 $n/6 个工具" >&2; return 1; }
  # 校验：必须是静态 ELF，且对齐过得了 bionic 加载器（对齐错了就是「刷进设备才发现跑不起来」）。
  for t in mke2fs e2fsck resize2fs tune2fs debugfs dumpe2fs; do
    local hdr tls page
    hdr=$("$TC/llvm-readelf" -l "$outdir/$t" 2>/dev/null) || { echo "[e2fs/$arch] $t 读不出 program headers" >&2; return 1; }
    echo "$hdr" | grep -q "LOAD" || { echo "[e2fs/$arch] $t 没有 LOAD 段" >&2; return 1; }
    if ! file -b "$outdir/$t" | grep -q "statically linked"; then
      echo "[e2fs/$arch] $t 非静态链接" >&2; return 1
    fi
    tls=$(awk '/TLS/ {print $NF; exit}' <<<"$hdr")
    tls=$(( tls ))
    if [ "$tls" -lt "$need_tls" ]; then
      echo "[e2fs/$arch] $t 的 PT_TLS 对齐是 $tls，设备要求 >= $need_tls（bionic 会拒绝执行）" >&2
      return 1
    fi
    page=$(awk '/LOAD/ {print $NF; exit}' <<<"$hdr")
    if [ "$(( page ))" -lt 16384 ]; then
      echo "[e2fs/$arch] $t 的 LOAD 段只对齐到 $page，16KB 页内核（Android 15+）会拒载" >&2
      return 1
    fi
  done
  # go:embed 的输入目录（abox 本体自带这些工具，不再依赖设备上的 e2fsprogs）。
  # 只放工具本体、mke2fs.conf 和 VERSION，.gitkeep 由 git 保留空目录用。
  mkdir -p "$embeddir"
  rm -f "$embeddir"/*
  for t in mke2fs e2fsck resize2fs tune2fs debugfs dumpe2fs mke2fs.conf VERSION; do
    [ -f "$outdir/$t" ] && cp -f "$outdir/$t" "$embeddir/$t"
  done
  echo "[e2fs/$arch] 产物: $outdir（6 个工具，e2fsprogs $VERSION，静态，TLS>=$need_tls / 页>=16K）"
  echo "[e2fs/$arch] 内置: $embeddir"
  ls -1 "$outdir" | sed 's/^/     /'
}

ARCHS=("${@:-arm64}")
for a in "${ARCHS[@]}"; do build_arch "$a"; done
echo "完成。"
