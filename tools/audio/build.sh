#!/bin/sh
# 重新编译 internal/audio 里嵌入的三个架构 libasound.so.2 包装库。
# 与 tools/unbuf/build.sh 同策略：-nostdlib -shared -fPIC，外部符号
# （dlsym/socket/connect/write/close/getenv/malloc/free/memcpy）
# 由容器里的 musl 或 glibc 在加载时解析。
#
# 包装库用 -DABOX_ASOUND_WRAP 编译，soname 为 libasound.so.2，
# DT_NEEDED 指向同目录的 libasound-r.so（真实 alsa-lib 的副本，soname 已改为
# libasound-r.so 以免与包装库冲突），DT_RUNPATH 为 $ORIGIN。这样无论程序是直接
# 链接、dlopen 还是 dlsym 按句柄解析，都会命中包装库中我们接管的 snd_pcm_*
# （含实时节拍），其余 alsa-lib 符号沿依赖链透传。
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
NDK=${NDK:-/home/yiqiu/Android/Sdk/ndk/26.3.11579264/toolchains/llvm/prebuilt/linux-x86_64/bin}
OUT="$ROOT/internal/audio"
SRC="$ROOT/tools/audio/abox_audio.c"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# 供链接器解析 -l:libasound-r.so 的空占位库；运行时由容器提供真实库副本。
: > "$TMP/empty.c"

for arch in "aarch64-linux-android21-clang:aarch64-linux-musl:arm64" \
            "x86_64-linux-android21-clang:x86_64-linux-musl:amd64" \
            "armv7a-linux-androideabi21-clang:armv7-linux-musleabi:arm"; do
    CC=${arch%%:*}
    rest=${arch#*:}
    TARGET=${rest%%:*}
    NAME=${rest#*:}
    "$NDK/$CC" --target="$TARGET" -nostdlib -shared -fPIC -Wl,-soname,libasound-r.so \
        -o "$TMP/libasound-r.so" "$TMP/empty.c"
    "$NDK/$CC" --target="$TARGET" -nostdlib -shared -fPIC -fno-stack-protector \
        -DABOX_ASOUND_WRAP -Wl,-soname,libasound.so.2 -Wl,--no-as-needed \
        -Wl,--enable-new-dtags -Wl,-rpath,'$ORIGIN' -L"$TMP" -l:libasound-r.so \
        -o "$OUT/libabox-asound-$NAME.so" "$SRC"
done
echo "built: $OUT/libabox-asound-{arm64,amd64,arm}.so"
