#!/usr/bin/env bash
# abox vm 的本机端到端验证。
#
# 设备上跑的是交叉编译出来的真 QEMU，本机没有，所以这里用一个「假 QEMU」：
# 一个 python 脚本，按 abox 传过去的 -qmp / -chardev 参数起两个 unix socket，
# 讲最小 QMP（握手 + query-status + quit）与串口（连上就吐一行 banner）。
# 这样 start → ps → status → console → stop 的整条链路、以及参数校验都能真跑一遍。
#
#   make vm-e2e          # 等价于 sudo scripts/vm-e2e.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ABOX="${ABOX:-$ROOT/bin/abox}"
WORK="$(mktemp -d /tmp/abox-vm-e2e.XXXXXX)"
export ABOX_HOME="$WORK/state"
export ABOX_QEMU_HOME="$WORK/qemu"
export ABOX_E2E_WORK="$WORK"

pass=0
fail=0
ok()   { pass=$((pass+1)); printf '  \033[32m✓\033[0m %s\n' "$1"; }
bad()  { fail=$((fail+1)); printf '  \033[31m✗\033[0m %s\n' "$1"; }
check() { if [ "$1" = 0 ]; then ok "$2"; else bad "$2"; fi; }

cleanup() {
  [ -n "${ABOX:-}" ] && "$ABOX" vm stop -n e2e --force >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

[ -x "$ABOX" ] || { echo "找不到 $ABOX，先 make host"; exit 1; }
[ "$(id -u)" = 0 ] || { echo "需要 root（abox vm start/stop 会校验）：sudo $0"; exit 1; }

# ---- 假 QEMU ---------------------------------------------------------------
mkdir -p "$ABOX_QEMU_HOME/bin" "$ABOX_QEMU_HOME/share/qemu" "$ABOX_QEMU_HOME/share/abox"
printf 'virtfs=1\n' >"$ABOX_QEMU_HOME/share/abox/capabilities"
for arch in x86_64 aarch64; do
  cat >"$ABOX_QEMU_HOME/bin/qemu-system-$arch" <<'PY'
#!/usr/bin/env python3
# 最小假 QEMU：只为 abox vm 的端到端验证服务。
import json, os, signal, socket, sys, threading, time

args = sys.argv[1:]

# 记录命令行，供 e2e 断言设备模拟参数。
logdir = os.environ.get("ABOX_E2E_WORK")
if logdir:
    with open(os.path.join(logdir, "qemu.args"), "a") as f:
        f.write(" ".join(args) + "\n")

def opt(name):
    return args[args.index(name) + 1] if name in args else ""

qmp_spec = opt("-qmp")            # unix:/path,server=on,wait=off
chardev = opt("-chardev")         # socket,id=con0,path=/path,server=on,wait=off
qmp_path = qmp_spec.split(":", 1)[1].split(",", 1)[0] if qmp_spec.startswith("unix:") else ""
con_path = ""
for part in chardev.split(","):
    if part.startswith("path="):
        con_path = part[len("path="):]

for p in (qmp_path, con_path):
    if p and os.path.exists(p):
        os.unlink(p)

# abox vm env 会跑一次 `--version` 取版本；没有 socket 参数时也没有可服务的对象。
# 不拦住的话脚本会带着空路径进主循环，调用方就一直等不到输出。
if "--version" in args:
    print("QEMU emulator version 11.1.4 (fake)")
    sys.exit(0)
if not qmp_path or not con_path:
    sys.exit(2)

running = True

def serve_qmp():
    global running
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.bind(qmp_path); s.listen(4)
    while running:
        try:
            c, _ = s.accept()
        except OSError:
            return
        with c:
            c.sendall(json.dumps({"QMP": {"version": {"qemu": {"micro": 0, "minor": 1, "major": 11}},
                                           "capabilities": []}}).encode() + b"\n")
            f = c.makefile("rwb")
            for line in f:
                line = line.strip()
                if not line:
                    continue
                try:
                    req = json.loads(line)
                except ValueError:
                    continue
                name = req.get("execute")
                if name == "query-status":
                    resp = {"return": {"status": "running", "running": True, "singlestep": False}}
                elif name == "quit":
                    resp = {"return": {}}
                    f.write(json.dumps(resp).encode() + b"\n"); f.flush()
                    running = False
                    os._exit(0)
                else:
                    resp = {"return": {}}
                f.write(json.dumps(resp).encode() + b"\n"); f.flush()

def serve_console():
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.bind(con_path); s.listen(1)
    while running:
        try:
            c, _ = s.accept()
        except OSError:
            return
        with c:
            c.sendall(b"fake-console-ready\r\n")
            time.sleep(0.3)

signal.signal(signal.SIGTERM, lambda *_: os._exit(0))
threading.Thread(target=serve_qmp, daemon=True).start()
threading.Thread(target=serve_console, daemon=True).start()
while running:
    time.sleep(0.2)
PY
  chmod +x "$ABOX_QEMU_HOME/bin/qemu-system-$arch"
done
printf 'QEMU emulator version 11.1.4 (fake)\n' >"$ABOX_QEMU_HOME/VERSION"

# 假磁盘工具：qemu-img 用 .size 边车文件记虚拟容量，其余工具只记录调用。
cat >"$ABOX_QEMU_HOME/bin/qemu-img" <<'SH'
#!/bin/sh
cmd=$1; shift
case "$cmd" in
  create)
    fmt=raw
    while [ $# -gt 0 ]; do
      case "$1" in
        -q) shift ;;
        -f) fmt=$2; shift 2 ;;
        *) break ;;
      esac
    done
    path=$1; size=$2
    if [ "$fmt" = qcow2 ]; then printf 'QFI\373fake' >"$path"; else : >"$path"; fi
    echo "$size" >"$path.size" ;;
  info)
    for a in "$@"; do path=$a; done
    fmt=qcow2; case "$path" in *.raw) fmt=raw ;; esac
    size=$(cat "$path.size" 2>/dev/null || echo 0)
    printf '{"format":"%s","virtual-size":%s,"actual-size":%s}\n' "$fmt" "$size" "$size" ;;
  resize)
    path=$1; size=$2; echo "$size" >"$path.size" ;;
  convert)
    last2=""; last=""
    for a in "$@"; do last2=$last; last=$a; done
    cp "$last2" "$last" 2>/dev/null || : >"$last"
    [ -f "$last2.size" ] && cp "$last2.size" "$last.size" ;;
esac
exit 0
SH
cat >"$ABOX_QEMU_HOME/bin/mke2fs" <<'SH'
#!/bin/sh
echo "$@" >>"${ABOX_E2E_WORK}/mke2fs.args"
exit 0
SH
cat >"$ABOX_QEMU_HOME/bin/e2fsck" <<'SH'
#!/bin/sh
exit 0
SH
cat >"$ABOX_QEMU_HOME/bin/resize2fs" <<'SH'
#!/bin/sh
exit 0
SH
cat >"$ABOX_QEMU_HOME/bin/dumpe2fs" <<'SH'
#!/bin/sh
printf 'Filesystem volume name:   testfs\n'
printf 'Block count:              16384\n'
printf 'Block size:               4096\n'
printf 'Free blocks:              15000\n'
exit 0
SH
chmod +x "$ABOX_QEMU_HOME"/bin/*

# 一个 qcow2 魔数的假镜像
IMG="$WORK/disk.qcow2"
printf 'QFI\373fake-image' >"$IMG"

echo "abox vm 端到端验证（状态目录 $ABOX_HOME）"

# ---- env -------------------------------------------------------------------
env_json="$("$ABOX" vm env -j)"
echo "$env_json" | grep -q '"found": true'; check $? "vm env 报告找到运行时"
echo "$env_json" | grep -q 'x86_64'; check $? "vm env 列出 x86_64 目标"

# ---- 种子盘 -----------------------------------------------------------------
SEED="$WORK/seed.iso"
"$ABOX" vm seed -o "$SEED" --hostname e2e --root-password 'pw' >/dev/null 2>&1
[ -s "$SEED" ]; check $? "vm seed 生成种子盘"
[ "$(blkid -o value -s LABEL "$SEED" 2>/dev/null)" = "cidata" ]; check $? "种子盘卷标是 cidata"
MP="$WORK/seed-mnt"; mkdir -p "$MP"
if mount -o loop,ro "$SEED" "$MP" 2>/dev/null; then
  [ -f "$MP/user-data" ] && [ -f "$MP/meta-data" ]
  check $? "种子盘里文件名是精确的 user-data / meta-data"
  grep -q "root:pw" "$MP/user-data"; check $? "种子盘 user-data 带 root 密码"
  umount "$MP"
else
  bad "挂载种子盘失败（跳过内容检查）"
fi

# ---- 参数校验（不该起进程） --------------------------------------------------
if "$ABOX" vm start -n e2e -i "$IMG" -p 2222:22 -p 2222:80 >/dev/null 2>&1; then
  bad "同一个宿主端口映射两次应被拒"
else
  ok "同一个宿主端口映射两次被拒"
fi
if "$ABOX" vm start -n e2e -i "$IMG" --arch mips >/dev/null 2>&1; then
  bad "未知架构应被拒"
else
  ok "未知架构被拒"
fi
if "$ABOX" vm start -n e2e -i "$WORK/missing.qcow2" >/dev/null 2>&1; then
  bad "镜像不存在应被拒"
else
  ok "镜像不存在被拒"
fi

# ---- start -----------------------------------------------------------------
out="$("$ABOX" vm start -n e2e -i "$IMG" -p 2222:22 -p 8080:80:udp --root-password pw --vnc 2>&1)"; rc=$?
[ $rc = 0 ]; check $? "vm start 成功"
echo "$out" | grep -q '已就绪'; check $? "vm start 打印就绪"
echo "$out" | grep -q '2222->22/tcp'; check $? "启动横幅列出端口映射"

# ---- ps / status -----------------------------------------------------------
ps_json="$("$ABOX" vm ps -j)"
echo "$ps_json" | grep -q '"state": "running"'; check $? "vm ps 报告 running"
echo "$ps_json" | grep -q '"host": 2222'; check $? "vm ps 带端口映射"

st_json="$("$ABOX" vm status -n e2e -j)"
echo "$st_json" | grep -q '"guest_status": "running"'; check $? "vm status 通过 QMP 取到客户机状态"
[ -f "$ABOX_HOME/vms/e2e/seed.iso" ]; check $? "启动时自动生成了种子盘"
echo "$st_json" | grep -q '"vnc": true'; check $? "启动时开了 VNC"
echo "$st_json" | grep -q '"vnc_port": 5900'; check $? "VNC 端口是 5900"

# ---- console ---------------------------------------------------------------
con_out="$(printf '' | "$ABOX" vm console -n e2e 2>/dev/null || true)"
echo "$con_out" | grep -q 'fake-console-ready'; check $? "vm console 接到串口并读到 banner"

# ---- 重复启动 --------------------------------------------------------------
if "$ABOX" vm start -n e2e -i "$IMG" >/dev/null 2>&1; then
  bad "别名已在运行时再次 start 应被拒"
else
  ok "别名已在运行时再次 start 被拒"
fi

# ---- stop：默认保留登记，--forget 才删除 -----------------------------------
"$ABOX" vm stop -n e2e >/dev/null 2>&1; check $? "vm stop 成功"
[ -f "$ABOX_HOME/vms/e2e/meta.json" ]; check $? "stop 后登记保留"
ps_json="$("$ABOX" vm ps -a -j)"
echo "$ps_json" | grep -q '"state": "stopped"'; check $? "保留的登记显示 stopped（不是残留）"
if "$ABOX" vm start -n e2e -i "$IMG" -p 2222:22 >/tmp/start2.log 2>&1; then
  ok "停止后可一键再启动（沿用配置）"
else
  bad "停止后可一键再启动（沿用配置）"; sed -n '1,6p' /tmp/start2.log >&2
fi
"$ABOX" vm stop -n e2e --forget >/dev/null 2>&1; check $? "stop --forget 删除登记"
[ ! -d "$ABOX_HOME/vms/e2e" ]; check $? "forget 后登记目录已清除"
ps_json="$("$ABOX" vm ps -j)"
[ "$ps_json" = "[]" ]; check $? "vm ps 回到空列表"

# ---- 只建方案不启动 --------------------------------------------------------
"$ABOX" vm create -n cfg -i "$IMG" -p 2222:22 >/dev/null 2>&1; check $? "vm create 建立方案"
ps_json="$("$ABOX" vm ps -a -j)"
echo "$ps_json" | grep -q '"name": "cfg"'; check $? "新建方案出现在列表里"
echo "$ps_json" | grep -q '"state": "stopped"'; check $? "新建方案是 stopped（没有启动）"
echo "$ps_json" | grep -q '"vnc": false'; check $? "VNC 默认关闭"
if "$ABOX" vm start -n cfg -i "$IMG" >/tmp/start3.log 2>&1; then
  ok "方案可以直接启动"
else
  bad "方案可以直接启动"; sed -n '1,8p' /tmp/start3.log >&2
  echo "--- qemu.log ---" >&2; cat "$ABOX_HOME/vms/cfg/qemu.log" 2>/dev/null >&2
  echo "--- ls ---" >&2; ls -la "$ABOX_HOME/vms/cfg" >&2
fi
"$ABOX" vm stop -n cfg --forget >/dev/null 2>&1

# ---- ISO 安装方案：只填容量自动建盘 + 安装盘 -------------------------------
ISO="$WORK/alpine-standard-3.21.3-aarch64.iso"; printf 'fake-iso' >"$ISO"
AUTODISK="$ABOX_HOME/images/inst.qcow2"
"$ABOX" vm create -n inst --size 256M --iso "$ISO" >/dev/null 2>&1
check $? "vm create 只填容量建立方案"
[ -f "$AUTODISK" ]; check $? "自动创建 <别名>.qcow2 并使用它"
ps_json="$("$ABOX" vm ps -a -j)"
echo "$ps_json" | grep -q "$AUTODISK"; check $? "方案登记指向自动创建的磁盘"
echo "$ps_json" | grep -q "\"iso\": \"$ISO\""; check $? "方案里记录了安装 ISO"
echo "$ps_json" | grep -q '"arch": "aarch64"'; check $? "架构按 ISO 文件名判定（aarch64）"
echo "$ps_json" | grep -q '"vnc": true'; check $? "挂 ISO 自动开启 VNC"
if "$ABOX" vm start -n inst -i "$AUTODISK" >/dev/null 2>&1; then
  ok "ISO 方案可以启动"
else
  bad "ISO 方案可以启动"
fi
"$ABOX" vm stop -n inst --force >/dev/null 2>&1
"$ABOX" vm edit -n inst --clear-iso >/dev/null 2>&1; check $? "clear-iso 收回安装盘"
st="$("$ABOX" vm status -n inst -j)"
if echo "$st" | grep -q '"iso"'; then
  bad "clear-iso 后改从磁盘引导"
else
  ok "clear-iso 后改从磁盘引导"
fi
"$ABOX" vm stop -n inst --forget >/dev/null 2>&1

# ---- 磁盘工具 --------------------------------------------------------------
# 这一段用 if/else 判定，关掉 errexit 免得单条失败直接终止脚本
set +e
DISK="$WORK/new.qcow2"
"$ABOX" vm disk create -o "$DISK" --size 64M >/dev/null 2>&1; check $? "disk create 生成 qcow2"
info="$("$ABOX" vm disk info "$DISK" -j)"
echo "$info" | grep -q '"virtual_size": 67108864'; check $? "disk info 报告 64M"
"$ABOX" vm disk resize "$DISK" --size 128M --grow-fs=false >/dev/null 2>&1; check $? "disk resize 成功"
info="$("$ABOX" vm disk info "$DISK" -j)"
echo "$info" | grep -q '"virtual_size": 134217728'; check $? "扩容后容量是 128M"

RAW="$WORK/root.raw"
ROOTFS="$WORK/rootfs"
mkdir -p "$ROOTFS/bin"; echo x >"$ROOTFS/bin/sh"
"$ABOX" vm disk create -o "$RAW" --format raw --size 64M --fs ext4 --rootfs "$ROOTFS" >/dev/null 2>&1
check $? "disk create raw + ext4 + rootfs 注入"
grep -q -- "-d /" "$WORK/mke2fs.args"; check $? "mke2fs 收到 -d rootfs 目录"
info="$("$ABOX" vm disk info "$RAW" -j)"
echo "$info" | grep -q '"fs": "ext4"'; check $? "disk info 识别 ext4"

# ---- 彻底删除：与容器同一套取舍 -------------------------------------------
mkdir -p "$ABOX_HOME/images"
cp "$IMG" "$ABOX_HOME/images/d1.img"
"$ABOX" vm create -n d1 -i "$ABOX_HOME/images/d1.img" >/dev/null 2>&1
"$ABOX" vm stop -n d1 --forget --delete-image >/dev/null 2>&1; check $? "彻底删除（连镜像）成功"
[ ! -f "$ABOX_HOME/images/d1.img" ]; check $? "镜像已删除"

"$ABOX" vm create -n d2 -i "$IMG" >/dev/null 2>&1
if "$ABOX" vm stop -n d2 --forget --delete-image >/dev/null 2>&1; then
  bad "白名单外的镜像应拒绝删除"
else
  ok "白名单外的镜像拒绝删除"
fi
[ -f "$IMG" ]; check $? "白名单外的镜像保留"
"$ABOX" vm stop -n d2 --forget >/dev/null 2>&1

cp "$IMG" "$ABOX_HOME/images/shared.img"
"$ABOX" vm create -n d3 -i "$ABOX_HOME/images/shared.img" >/dev/null 2>&1
"$ABOX" vm create -n d4 -i "$ABOX_HOME/images/shared.img" >/dev/null 2>&1
if "$ABOX" vm stop -n d3 --forget --delete-image >/dev/null 2>&1; then
  bad "被其它虚拟机使用的镜像应拒绝删除"
else
  ok "被其它虚拟机使用的镜像拒绝删除"
fi
[ -f "$ABOX_HOME/images/shared.img" ]; check $? "共享镜像保留"
"$ABOX" vm stop -n d3 --forget >/dev/null 2>&1
"$ABOX" vm stop -n d4 --forget --delete-image >/dev/null 2>&1; check $? "最后一台可以连镜像删除"
[ ! -f "$ABOX_HOME/images/shared.img" ]; check $? "共享镜像最后被删除"

# ---- 创建进度：ABOX_STAGE 阶段行 ------------------------------------------
stage_out="$("$ABOX" vm disk create -o "$WORK/stage.raw" --format raw --size 64M --fs ext4 --rootfs "$ROOTFS" --progress 2>/dev/null)"
echo "$stage_out" | grep -q "ABOX_STAGE=create"; check $? "进度：create 阶段"
echo "$stage_out" | grep -q "ABOX_STAGE=inject"; check $? "进度：inject 阶段"
echo "$stage_out" | grep -q "ABOX_STAGE=format"; check $? "进度：format 阶段"
echo "$stage_out" | grep -q "ABOX_STAGE=done"; check $? "进度：done 阶段"

# ---- 设备模拟：芯片组 / 网卡 / 声卡 / 9p 共享 / USB 平板 -------------------
SHAREDIR="$WORK/share"; mkdir -p "$SHAREDIR"
DEVDISK="$WORK/dev.qcow2"
"$ABOX" vm create -n dev -i "$DEVDISK" --size 64M --machine q35 --nic e1000 \
  --sound hda --share "$SHAREDIR" --tablet >/dev/null 2>&1
check $? "vm create 记录设备选项"
"$ABOX" vm start -n dev -i "$DEVDISK" --machine q35 --nic e1000 \
  --sound hda --share "$SHAREDIR" --tablet >/dev/null 2>&1
check $? "设备组合可以启动"
ps_json="$("$ABOX" vm ps -a -j)"
echo "$ps_json" | grep -q '"machine": "q35"'; check $? "ps 带芯片组"
echo "$ps_json" | grep -q '"nic": "e1000"'; check $? "ps 带网卡型号"
echo "$ps_json" | grep -q '"sound": "hda"'; check $? "ps 带声卡型号"
echo "$ps_json" | grep -q "\"share\": \"$SHAREDIR\""; check $? "ps 带共享目录"
echo "$ps_json" | grep -q '"tablet": true'; check $? "ps 带 USB 平板"
qargs="$(tail -1 "$WORK/qemu.args")"
for must in "-machine q35" "-device e1000,netdev=net0,romfile=" \
  "-device intel-hda" "-device hda-duplex,audiodev=audio0" \
  "-virtfs local,path=$SHAREDIR,mount_tag=hostshare" "-device usb-tablet"; do
  echo "$qargs" | grep -q -- "$must"; check $? "QEMU 参数包含 $must"
done
"$ABOX" vm stop -n dev --forget --delete-image >/dev/null 2>&1

# ---- 随时编辑 --------------------------------------------------------------
"$ABOX" vm start -n e2e -i "$IMG" -p 2222:22 >/dev/null 2>&1
"$ABOX" vm edit -n e2e --mem 2048 --cpu 4 -p 2222:22 -p 8080:80 --lan >/dev/null 2>&1
check $? "vm edit 保存成功"
st="$("$ABOX" vm status -n e2e -j)"
echo "$st" | grep -q '"mem_mb": 2048'; check $? "edit 后内存是 2048"
echo "$st" | grep -q '"host": 8080'; check $? "edit 后新增端口映射 8080"
echo "$st" | grep -q '"lan": true'; check $? "edit 后局域网访问已打开"
"$ABOX" vm stop -n e2e --force >/dev/null 2>&1

echo
echo "通过 $pass 项，失败 $fail 项"
[ "$fail" = 0 ]
