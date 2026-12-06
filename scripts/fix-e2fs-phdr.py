#!/usr/bin/env python3
"""抬高 ELF 里 PT_TLS 段的 p_align，让 bionic 加载器接受静态二进制。

Android 12 起的 bionic 在加载静态可执行文件时要求 PT_TLS 的 p_align >= 64
（arm64；32 位 ARM 是 8），否则直接 abort：
    "executable's TLS segment is underaligned: alignment is 8, needs to be at
     least 64 for ARM64 Bionic"
NDK r26 的 clang 默认用 emulated TLS，段里那 8 个字节来自 bionic 自己的
libc.a，链接期塞对齐用的 __thread 变量也抬不上去（实测无效），所以直接改
program header。

只动 p_align 是安全的：TLS 块内部的成员相对偏移不变，把整块基地址从
8 对齐提到 64 对齐后，每个成员原本满足的对齐依然满足；内核不看 PT_TLS 的
对齐，只有 bionic 用它来决定 TLS 块基地址的对齐。
"""

import argparse
import struct
import sys

PT_TLS = 7


def patch(path: str, want: int) -> str:
    with open(path, "rb+") as f:
        ident = f.read(16)
        if ident[:4] != b"\x7fELF":
            raise SystemExit(f"{path}: 不是 ELF 文件")
        is64 = ident[4] == 2
        endian = ">" if ident[5] == 2 else "<"
        if is64:
            phoff, = struct.unpack(endian + "Q", read_at(f, 32, 8))
            phentsize, phnum = struct.unpack(endian + "HH", read_at(f, 54, 4))
            fmt, align_idx = endian + "IIQQQQQQ", 7
        else:
            phoff, = struct.unpack(endian + "I", read_at(f, 28, 4))
            phentsize, phnum = struct.unpack(endian + "HH", read_at(f, 42, 4))
            fmt, align_idx = endian + "8I", 7

        if phentsize < struct.calcsize(fmt):
            raise SystemExit(f"{path}: program header 大小异常 {phentsize}")

        changed = 0
        for i in range(phnum):
            base = phoff + i * phentsize
            fields = list(struct.unpack(fmt, read_at(f, base, struct.calcsize(fmt))))
            if fields[0] != PT_TLS:
                continue
            if fields[align_idx] >= want:
                return f"已满足（{fields[align_idx]}）"
            fields[align_idx] = want
            f.seek(base)
            f.write(struct.pack(fmt, *fields))
            changed += 1
        if not changed:
            return "没有 PT_TLS 段，无需处理"
    return f"已把 {changed} 个 PT_TLS 的 p_align 抬到 {want}"


def read_at(f, off: int, size: int) -> bytes:
    f.seek(off)
    data = f.read(size)
    if len(data) != size:
        raise SystemExit("读取 ELF 头越界")
    return data


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("path")
    ap.add_argument("--tls-align", type=int, default=64)
    args = ap.parse_args()
    print(f"{args.path}: {patch(args.path, args.tls_align)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
