#!/usr/bin/env bash
# 从源码交叉编译 QEMU（Android arm64 / bionic / 静态链接）。
#
#   ./build.sh fetch     下载并校验源码包（_dl 里已有且哈希对就跳过，不联网）
#   ./build.sh extract   解压源码包到 _src（只用 _dl 里已有的包，离线可用）
#   ./build.sh deps      构建依赖（zlib/libiconv/libffi/pcre2/glib/pixman/libfdt/libslirp）
#   ./build.sh fstools   构建容器内的磁盘工具（e2fsprogs：mke2fs/e2fsck/resize2fs）
#   ./build.sh qemu      打补丁 + configure + ninja，产物装到 _prefix/qemu
#   ./build.sh package   打成 dist/qemu-android-arm64.tar.gz（bin + share/qemu 固件）
#   ./build.sh all       以上全跑
#
# 完全离线：_dl/（10 个源码包，sha256 校验）、_src/（解压后的源码树）、
# _venv/（meson/ninja）常驻 qemu-src/，make clean 不删它们；
# 只有 _build/ _prefix/ _toolchain/ 才是编译产物。
#
# 依赖全部静态链接进两个二进制（qemu-system-x86_64 / qemu-system-aarch64），
# 设备上只需要拷 bin 与 share/qemu，不需要 LD_LIBRARY_PATH。
#
# Android 适配补丁与 aarch64 的 setjmp 垫片取自 Termux 的 qemu-system-*-headless 配方
# （GPL-2.0，与 QEMU 同许可），放在 patches/ 与 setjmp-aarch64/。
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DL="$HERE/_dl"
SRC="$HERE/_src"
BUILD="$HERE/_build"
PREFIX="$HERE/_prefix"
TCDIR="$HERE/_toolchain"
VENV="$HERE/_venv"
DIST="$HERE/../dist"

API="${ABOX_QEMU_API:-24}"
NDK="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-$HOME/Android/Sdk/ndk/26.3.11579264}}"
LLVM="$NDK/toolchains/llvm/prebuilt/linux-x86_64"
TRIPLE="aarch64-linux-android${API}"
HOSTPFX="aarch64-linux-android"

QEMU_VERSION=11.1.4
JOBS="${JOBS:-$(nproc)}"

# 源码包：名字 → URL 与 sha256。哈希必须与上游一致，改版本时一起改。
SOURCES=(
  "qemu-${QEMU_VERSION}.tar.xz|https://download.qemu.org/qemu-${QEMU_VERSION}.tar.xz|2ec793f6eb71425797906837e05f7539df2ba580810d5bcfcbb06f2dc9b07458"
  "glib-2.90.2.tar.xz|https://download.gnome.org/sources/glib/2.90/glib-2.90.2.tar.xz|edf473b4f5ee70a31d2410622ee605dc4a2c8c46dbc0ec53c9abbaf3960232fd"
  "libffi-3.8.3.tar.gz|https://github.com/libffi/libffi/releases/download/v3.8.3/libffi-3.8.3.tar.gz|ec4eced49619165c5a18a66b00a0a501250e74eb1b0e7b6547c8beabf95a98e2"
  "pcre2-10.49.tar.bz2|https://github.com/PCRE2Project/pcre2/releases/download/pcre2-10.49/pcre2-10.49.tar.bz2|53c156e1ba416a20da8e65395daa132da0d80e76910424caca3fcdae7831d384"
  "libslirp-v4.9.7.tar.gz|https://gitlab.freedesktop.org/slirp/libslirp/-/archive/v4.9.7/libslirp-v4.9.7.tar.gz|d2567fa06a6357c7755d61c67293b2c0bf069b3f2173bde6b76cf768529a1938"
  "zlib-1.3.1.tar.gz|https://github.com/madler/zlib/releases/download/v1.3.1/zlib-1.3.1.tar.gz|9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23"
  "pixman-0.46.0.tar.gz|https://www.cairographics.org/releases/pixman-0.46.0.tar.gz|02d9ff7b8458ef61731c3d355f854bbf461fd0a4d3563c51f1c1c7b00638050d"
  "dtc-1.8.1.tar.gz|https://github.com/dgibson/dtc/archive/refs/tags/v1.8.1.tar.gz|74b50bb19134f6562490afea53e59953dd6c4afb17e5ccb60be32221262d3390"
  "libiconv-1.17.tar.gz|https://ftp.gnu.org/pub/gnu/libiconv/libiconv-1.17.tar.gz|8f74213b56238c85a50a5329f77e06198771e70dd9a739779f4c02f65d971313"
  "e2fsprogs-1.47.3.tar.gz|https://cdn.kernel.org/pub/linux/kernel/people/tytso/e2fsprogs/v1.47.3/e2fsprogs-1.47.3.tar.gz|7d4612f4e4f7ca6c2f669679028bcb02763e3b6280c9c19b2cf168eaf65e88af"
)

# meson wrap 依赖：glib 在 bionic 上没有系统 libintl，meson 会回退到 proxy-libintl，
# 而 meson 对 wrap 的默认行为是联网下载 —— 那样就断不了网。
# 把它并入源码包清单（同样进 _dl、同样校验 sha256），构建前由 sync_wraps() 拷进
# glib 的 subprojects/packagecache，meson 见到缓存就不再发起网络请求。
WRAPS=(
  "proxy-libintl-0.5.tar.gz|https://github.com/frida/proxy-libintl/archive/refs/tags/0.5.tar.gz|f7a1cbd7579baaf575c66f9d99fb6295e9b0684a28b095967cfda17857595303"
)

log() { printf '\033[36m==>\033[0m %s\n' "$*"; }
die() { printf '\033[31mabox-qemu: %s\033[0m\n' "$*" >&2; exit 1; }

need_ndk() {
  [ -x "$LLVM/bin/${TRIPLE}-clang" ] || die "找不到 NDK clang：$LLVM/bin/${TRIPLE}-clang
先装 NDK 26，或用 ANDROID_NDK_HOME 指向它。"
}

# venv 里放 meson/ninja：不污染系统 Python，也不需要 sudo。
# 顺序是「已有 venv → 系统自带 → 才联网装」：离线环境只要 _venv 还在就不用网络。
need_meson() {
  if [ -x "$VENV/bin/meson" ] && [ -x "$VENV/bin/ninja" ]; then
    MESON="$VENV/bin/meson"
    NINJA="$VENV/bin/ninja"
  elif command -v meson >/dev/null 2>&1 && command -v ninja >/dev/null 2>&1; then
    MESON="$(command -v meson)"
    NINJA="$(command -v ninja)"
  else
    log "准备 meson/ninja（$VENV）"
    python3 -m venv "$VENV" || die "建 venv 失败（python3 -m venv $VENV）"
    "$VENV/bin/pip" install -q meson ninja \
      || die "装 meson/ninja 失败：离线时请保留 $VENV，或先联网跑一次 ./build.sh deps"
    # QEMU 的 configure 会自建 pyvenv，把父环境（就是这个 _venv）的包当「系统包」复用；
    # tooling 组要 setuptools/wheel/pip/qemu.qmp/pycotap，其中几个不在 QEMU 自带的
    # python/wheels 里。趁这里本来就要联网，一次装齐 —— 否则 _venv 一旦被删，
    # 下次离线构建会卡死在 QEMU configure。
    "$VENV/bin/pip" install -q setuptools wheel || true
    local whl
    for whl in "$SRC"/qemu-*/python/wheels; do
      [ -d "$whl" ] && "$VENV/bin/pip" install -q --no-index --find-links "$whl" pycotap qemu-qmp || true
    done
    MESON="$VENV/bin/meson"
    NINJA="$VENV/bin/ninja"
  fi
  export MESON NINJA
}

fetch() {
  mkdir -p "$DL"
  # SOURCES 与 WRAPS 格式相同（名字|URL|sha256），一起下载校验
  for entry in "${SOURCES[@]}" "${WRAPS[@]}"; do
    IFS='|' read -r name url sum <<<"$entry"
    if [ -f "$DL/$name" ] && echo "$sum  $DL/$name" | sha256sum -c - >/dev/null 2>&1; then
      log "已有 $name"
      continue
    fi
    log "下载 $name"
    curl -fL --retry 5 --retry-delay 3 -C - -o "$DL/$name" "$url" \
      || die "下载失败：$url"
    echo "$sum  $DL/$name" | sha256sum -c - >/dev/null || die "$name 校验失败（上游换了包？）"
  done
}

# 把 wrap 源码包放进 glib 的 meson 包缓存：meson 优先用缓存，缺了才联网。
# 这是「完全离线编译」的关键一步，每次构建前调用（幂等，只在不一致时拷贝）。
sync_wraps() {
  local pc="$SRC/glib-2.90.2/subprojects/packagecache" entry name
  mkdir -p "$pc"
  # 上次失败留下的 0 字节临时文件，留着只会让 meson 误判
  rm -f "$pc"/tmp*
  for entry in "${WRAPS[@]}"; do
    IFS='|' read -r name _ _ <<<"$entry"
    [ -f "$DL/$name" ] || die "缺少 $name（先跑 ./build.sh fetch）"
    cmp -s "$DL/$name" "$pc/$name" || cp "$DL/$name" "$pc/$name"
  done
  log "meson wrap 缓存就绪（$pc）"
}

extract() {
  mkdir -p "$SRC"
  for entry in "${SOURCES[@]}"; do
    IFS='|' read -r name _ _ <<<"$entry"
    dir="${name%.tar.gz}"; dir="${dir%.tar.xz}"; dir="${dir%.tar.bz2}"
    [ -d "$SRC/$dir" ] || { log "解压 $name"; tar xf "$DL/$name" -C "$SRC"; }
  done
}

# toolchain 准备：环境变量 + 给 QEMU configure 用的 <triple>-* 软链。
setup_toolchain() {
  need_ndk
  mkdir -p "$TCDIR" "$PREFIX"
  for t in ar ranlib strip objcopy objdump nm readelf; do
    ln -sf "$LLVM/bin/llvm-$t" "$TCDIR/${HOSTPFX}-$t"
  done
  ln -sf "$LLVM/bin/${TRIPLE}-clang" "$TCDIR/${HOSTPFX}-gcc"
  ln -sf "$LLVM/bin/${TRIPLE}-clang++" "$TCDIR/${HOSTPFX}-g++"
  # QEMU 的 configure 会用 ${cross_prefix}pkg-config 找包；NDK 没有这个工具，
  # 用一层包装把 PKG_CONFIG_LIBDIR（已指向 _prefix）带给宿主 pkg-config。
  {
    echo '#!/bin/sh'
    echo 'exec pkg-config "$@"'
  } >"$TCDIR/${HOSTPFX}-pkg-config"
  chmod +x "$TCDIR/${HOSTPFX}-pkg-config"
  export CC="$LLVM/bin/${TRIPLE}-clang"
  export CXX="$LLVM/bin/${TRIPLE}-clang++"
  export AR="$LLVM/bin/llvm-ar"
  export RANLIB="$LLVM/bin/llvm-ranlib"
  export STRIP="$LLVM/bin/llvm-strip"
  export NM="$LLVM/bin/llvm-nm"
  export OBJCOPY="$LLVM/bin/llvm-objcopy"
  export CFLAGS="-O2 -fPIC -I$PREFIX/include"
  export CXXFLAGS="$CFLAGS"
  export PKG_CONFIG_LIBDIR="$PREFIX/lib/pkgconfig"
  unset PKG_CONFIG_PATH
  export PATH="$TCDIR:$PATH"
  # bionic 没有 librt（rt 的函数都在 libc 里），但 QEMU 的 meson 会 required 地
  # 找 librt；给一个空归档让它链接得过，shm_open 由 Termux 的补丁自己实现。
  mkdir -p "$PREFIX/lib"
  printf '!<arch>\n' >"$PREFIX/lib/librt.a"
}

cross_file() {
  mkdir -p "$BUILD"
  cat >"$BUILD/android-aarch64.ini" <<EOF
[binaries]
c = '$CC'
cpp = '$CXX'
ar = '$AR'
ranlib = '$RANLIB'
strip = '$STRIP'
objcopy = '$OBJCOPY'
pkg-config = 'pkg-config'

[built-in options]
c_args = ['-O2', '-fPIC', '-I$PREFIX/include']
cpp_args = ['-O2', '-fPIC', '-I$PREFIX/include']
c_link_args = ['-L$PREFIX/lib']
cpp_link_args = ['-L$PREFIX/lib']

[properties]
# 不要设 sys_root：meson 会把 pkg-config 给的绝对 -I 路径再拼一次 sysroot 前缀，
# 我们自己的 _prefix 不在 NDK sysroot 里，一拼就找不到 glib.h 了。
# NDK 的 clang 自己就知道 sysroot，不需要 meson 再告诉它。
pkg_config_libdir = '$PREFIX/lib/pkgconfig'
needs_exe_wrapper = true

[host_machine]
system = 'android'
cpu_family = 'aarch64'
cpu = 'aarch64'
endian = 'little'
EOF
  echo "$BUILD/android-aarch64.ini"
}

# ---- 依赖 -------------------------------------------------------------------

build_zlib() {
  log "zlib"
  cd "$SRC/zlib-1.3.1"
  # 源码包里自带一个「请先跑 ./configure」的占位 Makefile，不能拿它当配置完成的标志
  [ -f .abox-configured ] || { ./configure --prefix="$PREFIX" --static; touch .abox-configured; }
  make -j"$JOBS" >/dev/null
  make install >/dev/null
}

build_libiconv() {
  log "libiconv"
  cd "$SRC/libiconv-1.17"
  [ -f .abox-configured ] || { ./configure --prefix="$PREFIX" --host="$HOSTPFX" --enable-static \
    --disable-shared --disable-nls --disable-rpath; touch .abox-configured; }
  make -j"$JOBS" >/dev/null
  make install >/dev/null
  # libiconv 自己不发 .pc，而 glib 用 dependency('iconv') 找它（只认 pkg-config）。
  # Libs 里必须带上 charset：glib 链接时两个都要。
  mkdir -p "$PREFIX/lib/pkgconfig"
  {
    echo "prefix=$PREFIX"
    echo 'libdir=${prefix}/lib'
    echo 'includedir=${prefix}/include'
    echo
    echo 'Name: iconv'
    echo 'Description: character set conversion'
    echo 'Version: 1.17'
    echo 'Libs: -L${libdir} -liconv -lcharset'
    echo 'Cflags: -I${includedir}'
  } >"$PREFIX/lib/pkgconfig/iconv.pc"
}

build_libffi() {
  log "libffi"
  cd "$SRC/libffi-3.8.3"
  if [ ! -f .abox-configured ]; then
    ./configure --prefix="$PREFIX" --host="$HOSTPFX" --enable-static --disable-shared \
      --disable-docs --disable-multi-os-directory ac_cv_func_memfd_create=no
    # Android 不允许 mmap 出同时可写可执行的页，libffi 得走它自己的写时拷贝路径
    echo "#define FFI_MMAP_EXEC_WRIT 1" >> fficonfig.h
    touch .abox-configured
  fi
  make -j"$JOBS" >/dev/null
  make install >/dev/null
}

build_pcre2() {
  log "pcre2"
  cd "$SRC/pcre2-10.49"
  [ -f .abox-configured ] || { ./configure --prefix="$PREFIX" --host="$HOSTPFX" --enable-static \
    --disable-shared --enable-jit --disable-docs; touch .abox-configured; }
  make -j"$JOBS" >/dev/null
  make install >/dev/null
}

# glib 要构建两次：宿主那份提供 glib-genmarshal 等代码生成工具，目标那份才是链接用的。
build_glib_host() {
  log "glib（宿主工具）"
  sync_wraps
  local hp="$BUILD/glib-host"
  rm -rf "$hp"
  (
    unset CC CXX AR RANLIB STRIP NM OBJCOPY CFLAGS CXXFLAGS PKG_CONFIG_LIBDIR
    cd "$SRC/glib-2.90.2"
    "$MESON" setup "$hp" --prefix="$BUILD/host-prefix" --buildtype=release \
      --default-library=static -Dintrospection=disabled -Dnls=disabled \
      -Dman-pages=disabled -Ddocumentation=false -Dtests=false \
      -Dinstalled_tests=false -Dlibmount=disabled -Dselinux=disabled \
      -Dsysprof=disabled -Ddtrace=disabled -Dsystemtap=disabled -Dlibelf=disabled \
      -Dglib_debug=disabled -Doss_fuzz=disabled -Dxattr=false -Dgtk_doc=false
    "$NINJA" -C "$hp" install >/dev/null
  )
}

build_glib_target() {
  log "glib（目标 arm64）"
  sync_wraps
  local bp="$BUILD/glib-target"
  rm -rf "$bp"
  (
    cd "$SRC/glib-2.90.2"
    PATH="$BUILD/host-prefix/bin:$PATH" "$MESON" setup "$bp" --cross-file "$(cross_file)" \
      --prefix="$PREFIX" --buildtype=release --default-library=static \
      -Dintrospection=disabled -Dnls=disabled -Dman-pages=disabled \
      -Ddocumentation=false -Dtests=false -Dinstalled_tests=false \
      -Dlibmount=disabled -Dselinux=disabled -Dsysprof=disabled -Ddtrace=disabled \
      -Dsystemtap=disabled -Dlibelf=disabled -Dglib_debug=disabled \
      -Doss_fuzz=disabled -Dxattr=false -Dgtk_doc=false
    PATH="$BUILD/host-prefix/bin:$PATH" "$NINJA" -C "$bp" install >/dev/null
  )
}

build_pixman() {
  log "pixman"
  local bp="$BUILD/pixman"
  rm -rf "$bp"
  cd "$SRC/pixman-0.46.0"
  "$MESON" setup "$bp" --cross-file "$(cross_file)" --prefix="$PREFIX" \
    --buildtype=release --default-library=static -Dtests=disabled -Ddemos=disabled \
    -Dgtk=disabled -Dlibpng=disabled
  "$NINJA" -C "$bp" install >/dev/null
}

build_libfdt() {
  log "libfdt"
  cd "$SRC/dtc-1.8.1/libfdt"
  rm -f ./*.o libfdt.a
  for f in ./*.c; do "$CC" $CFLAGS -I. -c "$f" -o "$(basename "${f%.c}").o"; done
  "$AR" rcs "$PREFIX/lib/libfdt.a" ./*.o
  mkdir -p "$PREFIX/include" "$PREFIX/lib/pkgconfig"
  # QEMU 的探测会 include libfdt_env.h，只拷 libfdt.h/fdt.h 会让它判定「库不可用」
  cp ./*.h "$PREFIX/include/"
  cat >"$PREFIX/lib/pkgconfig/libfdt.pc" <<EOF
prefix=$PREFIX
libdir=\${prefix}/lib
includedir=\${prefix}/include

Name: libfdt
Description: Flat Device Tree manipulation
Version: 1.8.1
Libs: -L\${libdir} -lfdt
Cflags: -I\${includedir}
EOF
}

build_libslirp() {
  log "libslirp"
  local bp="$BUILD/libslirp"
  rm -rf "$bp"
  cd "$SRC/libslirp-v4.9.7"
  "$MESON" setup "$bp" --cross-file "$(cross_file)" --prefix="$PREFIX" \
    --buildtype=release --default-library=static
  "$NINJA" -C "$bp" install >/dev/null
}

# Android 的 setjmp 不保存全部寄存器，QEMU 的协程切换会踩坏现场：
# 用 Termux 那份 aarch64 setjmp 垫片盖掉 libc 里的同名符号。
build_setjmp() {
  log "android-setjmp"
  local d="$BUILD/setjmp"
  rm -rf "$d"; mkdir -p "$d/private"
  cp "$HERE/setjmp-aarch64/setjmp.S" "$d/"
  for h in "$HERE"/setjmp-aarch64/private-*.h; do
    cp "$h" "$d/private/$(basename "${h#*private-}")"
  done
  (cd "$d" && "$CC" $CFLAGS -I. -c setjmp.S -o setjmp.o && "$AR" rcs libandroid-setjmp.a setjmp.o)
  mkdir -p "$PREFIX/lib"
  cp "$d/libandroid-setjmp.a" "$PREFIX/lib/"
}

# e2fsprogs：mke2fs / e2fsck / resize2fs / dumpe2fs。
# 磁盘工具跑在用户态、直接对镜像文件操作（不需要 loop），mke2fs -d 还能把 rootfs
# 一次性写进文件系统，正好覆盖「格式化 + rootfs 注入」。
# 与 QEMU 一样动态链接 bionic（静态 bionic 在 Android 17 上不可用）。
build_fstools() {
  log "e2fsprogs（磁盘工具）"
  cd "$SRC/e2fsprogs-1.47.3"
  if [ ! -f .abox-patched ]; then
    # bionic 缺 glibc 的 mntent/hasmntopt 等接口：沿用 Termux 的 Android 补丁
    for p in "$HERE"/patches-fs/*.patch; do
      patch -p1 -N -s -i "$p" || echo "  （补丁跳过：$(basename "$p")）"
    done
    { grep -rl '@TERMUX_PREFIX@' . 2>/dev/null || true; } \
      | xargs -r sed -i 's|@TERMUX_PREFIX@|/data/local|g'
    touch .abox-patched
  fi
  if [ ! -f .abox-configured ]; then
    ./configure --host="$HOSTPFX" --prefix="$PREFIX/fs" \
      --sbindir="$PREFIX/fs/bin" --enable-symlink-install \
      --disable-nls --disable-elf-shlibs --disable-defrag \
      --disable-e2initrd-helper --disable-fsck --enable-libuuid \
      --enable-libblkid --disable-uuidd --with-crond_dir=/data/local/tmp \
      --disable-fuse2fs \
      ac_cv_path_LDCONFIG=/bin/true
    touch .abox-configured
  fi
  make -j"$JOBS" >/dev/null
}

deps() {
  setup_toolchain
  need_meson
  build_zlib
  build_libiconv
  build_libffi
  build_pcre2
  build_glib_host
  build_glib_target
  build_pixman
  build_libfdt
  build_libslirp
  build_setjmp
}

# ---- QEMU -------------------------------------------------------------------

qemu() {
  setup_toolchain
  need_meson
  local src="$SRC/qemu-${QEMU_VERSION}"
  [ -d "$src" ] || die "先跑 ./build.sh fetch"
  cd "$src"

  if [ ! -f .abox-patched ]; then
    log "打 Android 补丁"
    # 解压出来的源码树不是 git 仓库，直接用 patch；补丁是按 11.1.4 写的，
    # 换版本时先确认这一串还能不能干净打上。
    for p in "$HERE"/patches/*.patch; do
      patch -p1 -s -i "$p" || die "补丁失败：$(basename "$p")"
    done
    touch .abox-patched
  fi
  # Termux 补丁里把临时目录写成 @TERMUX_PREFIX@/tmp/ 占位，由它的构建框架替换；
  # 我们把它映射到设备上真实存在、可写的 /data/local（shm 是易失文件，放这里没问题）。
  { grep -rl '@TERMUX_PREFIX@' . 2>/dev/null || true; } | xargs -r sed -i 's|@TERMUX_PREFIX@|/data/local|g'

  log "configure（${TRIPLE}，静态）"
  # --disable-download 是离线的关键：它给 meson 加 --wrap-mode=nodownload，
  # 并且不给 mkvenv 传 --online（否则 QEMU 会自建 pyvenv 去 PyPI 装
  # setuptools/wheel/pip/qemu.qmp —— 那几个不在自带的 python/wheels 里）。
  # 这些包已预装进 ../_venv，mkvenv 视其为父环境的「系统包」直接复用，不发起安装。
  # LDFLAGS 只能在这里导出（不能全局）：-l:libandroid-setjmp.a 要等 deps 全部构建完才有，
  # 提前导出会让前面那些 autotools 的 configure 检查因为找不到它而误判。
  # 动态链接 bionic（Android 上静态 bionic 会因 TLS 对齐/自搬迁问题崩掉，
  # 且这不是我们能在二进制里补的）；第三方依赖（glib/pixman/libfdt/libslirp）仍是静态。
  # QEMU 的 meson 用 c_link_args 里的 -L 去找 librt（bionic 没有，用空归档顶上）。
  export LDFLAGS="-L$PREFIX/lib -l:libandroid-setjmp.a"
  rm -rf "$BUILD/qemu"
  mkdir -p "$BUILD/qemu"
  (
    cd "$BUILD/qemu"
    # QEMU 的 configure 自己找 meson/ninja/代码生成工具：venv 与宿主 glib 的 bin 要在 PATH 上
    export PATH="$VENV/bin:$BUILD/host-prefix/bin:$PATH"
    # 只需要 x86_64 与 aarch64 两个 system 目标；user 模式与一堆外设/显示后端全不要，
    # 设备上跑的是无 GUI 的服务器型客户机。
    "$src/configure" \
      --prefix="$PREFIX/qemu" \
      --libdir="$PREFIX/lib" \
      --disable-download \
      --cross-prefix="$TCDIR/${HOSTPFX}-" \
      --cc="$CC" --cxx="$CXX" --objcc="$CC" --host-cc=gcc \
      --without-default-features \
      --target-list=x86_64-softmmu,aarch64-softmmu \
      --enable-tcg --enable-kvm \
      --enable-slirp --enable-fdt=system --enable-vnc \
      --enable-virtfs --enable-attr \
      --enable-tools --enable-pixman \
      --disable-plugins --disable-guest-agent --disable-docs \
      --disable-stack-protector \
      --audio-drv-list= \
      --enable-trace-backends=nop \
      --with-pkgversion="abox-qemu ${QEMU_VERSION}"
  )

  log "ninja"
  "$NINJA" -C "$BUILD/qemu" -j"$JOBS"
  "$NINJA" -C "$BUILD/qemu" install >/dev/null
}

# ---- 打包 -------------------------------------------------------------------

package() {
  setup_toolchain
  local stage="$BUILD/stage"
  rm -rf "$stage"; mkdir -p "$stage/bin" "$stage/share"
  for b in qemu-system-x86_64 qemu-system-aarch64 qemu-img; do
    [ -f "$PREFIX/qemu/bin/$b" ] || die "缺少 $b（先跑 ./build.sh qemu）"
    cp "$PREFIX/qemu/bin/$b" "$stage/bin/"
    "$STRIP" --strip-all "$stage/bin/$b"
  done
  # Android 的 bionic 会检查 PT_TLS 的 p_align 必须 >= 64；NDK r26 链接出来的
  # 静态二进制是 8，直接跑会被 linker 以 "TLS segment is underaligned" 拒绝。
  # 这里把 p_align 改成 64（只是段基址对齐，变量偏移不变）。
  python3 - "$stage"/bin/* <<'PYEOF'
import struct, sys
for path in sys.argv[1:]:
    d = bytearray(open(path, 'rb').read())
    if d[:4] != b'\x7fELF' or d[4] != 2 or d[5] != 1:
        continue
    phoff = struct.unpack_from('<Q', d, 32)[0]
    ents = struct.unpack_from('<H', d, 54)[0]
    num = struct.unpack_from('<H', d, 56)[0]
    for i in range(num):
        off = phoff + i * ents
        if struct.unpack_from('<I', d, off)[0] == 7:  # PT_TLS
            struct.pack_into('<Q', d, off + 48, 64)
            break
    open(path, 'wb').write(d)
    print("PT_TLS p_align -> 64:", path)
PYEOF
  # 只带运行时真正会读的固件：SeaBIOS（q35 引导）、-kernel 直接引导用的 option ROM、
  # kvmvapic。edk2/UEFI 固件有几十 MB，我们默认走 BIOS/direct-kernel，不为此膨胀安装包。
  mkdir -p "$stage/share/qemu"
  # aarch64 的官方云镜像都是 UEFI 引导：edk2 固件必须带上（64MB 但几乎全是零，gzip 后 ~1.6MB）
  for f in bios-256k.bin bios.bin kvmvapic.bin linuxboot.bin linuxboot_dma.bin multiboot.bin \
           vgabios-stdvga.bin vgabios.bin vgabios-virtio.bin \
           edk2-aarch64-code.fd edk2-arm-vars.fd; do
    [ -f "$PREFIX/qemu/share/qemu/$f" ] && cp "$PREFIX/qemu/share/qemu/$f" "$stage/share/qemu/"
  done
  [ -f "$stage/share/qemu/bios-256k.bin" ] || die "缺少 SeaBIOS（bios-256k.bin），x86_64 客户机无法引导"
  # VNC 启动时要按键位表把键码翻成客户机键码，没有 keymaps 会直接起不来
  [ -d "$PREFIX/qemu/share/qemu/keymaps" ] && cp -r "$PREFIX/qemu/share/qemu/keymaps" "$stage/share/qemu/"

  # 磁盘工具（e2fsprogs）：与 QEMU 同目录，动态链接 bionic，strip 后每个 ~200KB。
  # abox vm disk 靠它们做格式化与 rootfs 注入，不需要 loop 设备。
  for t in mke2fs e2fsck resize2fs dumpe2fs debugfs; do
    case "$t" in
      mke2fs|dumpe2fs) fsbin="$SRC/e2fsprogs-1.47.3/misc/$t" ;;
      debugfs)         fsbin="$SRC/e2fsprogs-1.47.3/debugfs/$t" ;;
      e2fsck)          fsbin="$SRC/e2fsprogs-1.47.3/e2fsck/$t" ;;
      resize2fs)       fsbin="$SRC/e2fsprogs-1.47.3/resize/$t" ;;
    esac
    [ -f "$fsbin" ] || die "缺少 $t（先跑 ./build.sh fstools）"
    cp "$fsbin" "$stage/bin/"
    "$STRIP" --strip-all "$stage/bin/$t"
  done
  mkdir -p "$stage/share/abox"
  cp "$SRC/e2fsprogs-1.47.3/misc/mke2fs.conf.in" "$stage/share/abox/mke2fs.conf"
  # 运行时能力标记：abox 启动时据此判断能不能用 --share（virtio-9p）。
  printf 'virtfs=1\n' >"$stage/share/abox/capabilities"
  echo "$QEMU_VERSION" >"$stage/VERSION"
  mkdir -p "$DIST"
  local out="$DIST/qemu-android-arm64.tar.gz"
  tar czf "$out" -C "$stage" .
  log "产物 $out（$(du -h "$out" | cut -f1)）"
  for b in "$stage"/bin/*; do
    printf '  %s %s\n' "$(basename "$b")" "$(od -An -tx1 -j18 -N2 "$b" | tr -d ' ')"
  done
}

case "${1:-all}" in
  fetch) fetch ;;
  extract) extract ;;
  deps) extract; deps ;;
  fstools) extract; setup_toolchain; build_fstools ;;
  qemu) qemu ;;
  package) package ;;
  all) fetch; extract; deps; setup_toolchain; build_fstools; qemu; package ;;
  *) sed -n '2,16p' "$0"; exit 1 ;;
esac
