#!/bin/sh
# 重新编译 internal/unbuf 里嵌入的三个架构 shim。
# 用 Android NDK 的 clang/lld 交叉编译，-nostdlib 让 .so 只留下
# stdout / setvbuf / fflush / dlsym 四个外部符号，由 musl 或 glibc 在加载时解析。
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
NDK=${NDK:-/home/yiqiu/Android/Sdk/ndk/26.3.11579264/toolchains/llvm/prebuilt/linux-x86_64/bin}
OUT="$ROOT/internal/unbuf"
SRC="$ROOT/tools/unbuf/abox_unbuf.c"
FLAGS="-nostdlib -shared -fPIC -fno-stack-protector -Wl,-soname,libabox-unbuf.so"

"$NDK/aarch64-linux-android21-clang" --target=aarch64-linux-musl $FLAGS -o "$OUT/libabox-unbuf-arm64.so" "$SRC"
"$NDK/x86_64-linux-android21-clang"  --target=x86_64-linux-musl  $FLAGS -o "$OUT/libabox-unbuf-amd64.so" "$SRC"
"$NDK/armv7a-linux-androideabi21-clang" --target=armv7-linux-musleabi $FLAGS -o "$OUT/libabox-unbuf-arm.so" "$SRC"
echo "built: $OUT/libabox-unbuf-{arm64,amd64,arm}.so"
