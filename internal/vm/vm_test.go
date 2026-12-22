package vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePorts(t *testing.T) {
	got, err := ParsePorts([]string{"2222:22", "8080:80:udp"})
	if err != nil {
		t.Fatalf("解析合法端口映射失败: %v", err)
	}
	want := []PortMap{{Host: 2222, Guest: 22, Proto: "tcp"}, {Host: 8080, Guest: 80, Proto: "udp"}}
	if len(got) != len(want) {
		t.Fatalf("得到 %d 条，期望 %d 条", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 = %+v，期望 %+v", i, got[i], want[i])
		}
	}
}

func TestParsePortsRejects(t *testing.T) {
	cases := []struct {
		name string
		in   []string
	}{
		{"缺客户机端口", []string{"2222"}},
		{"端口越界", []string{"0:22"}},
		{"非数字", []string{"http:80"}},
		{"协议不认识", []string{"2222:22:sctp"}},
		{"宿主端口重复", []string{"2222:22", "2222:80"}},
		{"段数过多", []string{"1:2:3:4"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ParsePorts(c.in); err == nil {
				t.Fatalf("期望报错，实际通过了：%v", c.in)
			}
		})
	}
}

func TestDetectArch(t *testing.T) {
	cases := map[string]string{
		"alpine-3.21.10-x86_64-bios-cloudinit-r0.qcow2": ArchX86_64,
		"debian-12-genericcloud-amd64.qcow2":            ArchX86_64,
		"alpine-3.21.10-aarch64-uefi-r0.qcow2":          ArchAArch64,
		"ubuntu-arm64.img":                              ArchAArch64,
		"disk.qcow2":                                    "",
	}
	for name, want := range cases {
		if got := DetectArch(name, "fallback"); got != want && got != "fallback" {
			t.Errorf("DetectArch(%q) = %q，期望 %q", name, got, want)
		}
	}
	if got := DetectArch("disk.qcow2", ArchX86_64); got != ArchX86_64 {
		t.Errorf("认不出架构时应回退，拿到 %q", got)
	}
}

func TestAccelFor(t *testing.T) {
	host := HostArch()
	if got := AccelFor(host, true); got != AccelKVM {
		t.Errorf("宿主架构 + KVM 应为 kvm，拿到 %q", got)
	}
	if got := AccelFor(host, false); got != AccelTCG {
		t.Errorf("没有 KVM 只能是 tcg，拿到 %q", got)
	}
	other := ArchX86_64
	if host == ArchX86_64 {
		other = ArchAArch64
	}
	if got := AccelFor(other, true); got != AccelTCG {
		t.Errorf("跨架构即使有 KVM 也只能 tcg，拿到 %q", got)
	}
}

func TestDetectFormat(t *testing.T) {
	dir := t.TempDir()
	qcow := filepath.Join(dir, "a.qcow2")
	if err := os.WriteFile(qcow, []byte("QFI\xfb rest"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(dir, "b.img")
	if err := os.WriteFile(raw, []byte("not a qcow2 image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := DetectFormat(qcow); err != nil || got != "qcow2" {
		t.Errorf("qcow2 魔数应判为 qcow2，拿到 %q (%v)", got, err)
	}
	if got, err := DetectFormat(raw); err != nil || got != "raw" {
		t.Errorf("其余一律按 raw，拿到 %q (%v)", got, err)
	}
	if _, err := DetectFormat(filepath.Join(dir, "missing")); err == nil {
		t.Error("文件不存在应报错")
	}
}

// 无 GUI 与独立网络是硬要求：参数里不能出现任何显示后端，
// 网络必须是用户态（user）+ hostfwd 映射。
func TestBuildArgsHeadlessAndUserNet(t *testing.T) {
	m := &Meta{
		Name: "alpine", Image: "/data/vm/alpine.qcow2", Format: "qcow2",
		Arch: ArchX86_64, Accel: AccelTCG, MemMB: 1024, CPUs: 2,
		Ports: []PortMap{{Host: 2222, Guest: 22, Proto: "tcp"}},
	}
	args := strings.Join(BuildArgs(m, "/run/c.sock", "/run/r.sock", "/run/q.sock"), " ")

	for _, must := range []string{
		"-display none", "-vga none", "-monitor none",
		"-serial chardev:con0",
		"-chardev socket,id=con0,path=/run/c.sock,server=on,wait=off",
		"-chardev socket,id=con1,path=/run/r.sock,server=on,wait=off",
		"-device virtio-serial-pci,id=vser0",
		"-device virtconsole,chardev=con1,name=org.qemu.console.0",
		"-qmp unix:/run/q.sock,server=on,wait=off",
		"-netdev user,id=net0,hostfwd=tcp:127.0.0.1:2222-:22",
		"-device virtio-net-pci,netdev=net0,romfile=",
		"-drive file=/data/vm/alpine.qcow2,if=none,id=disk0,format=qcow2,cache=writeback",
		"-device virtio-blk-pci,drive=disk0,bootindex=0",
		"-machine q35", "-accel tcg", "-cpu qemu64",
	} {
		if !strings.Contains(args, must) {
			t.Errorf("参数里缺 %q\n实际：%s", must, args)
		}
	}
	for _, banned := range []string{"-vnc", "-nographic", "gtk", "sdl"} {
		if strings.Contains(args, banned) {
			t.Errorf("无 GUI 的虚拟机不该出现 %q：%s", banned, args)
		}
	}
}

func TestBuildArgsLANAndAArch64(t *testing.T) {
	m := &Meta{
		Name: "arm", Image: "/data/vm/aarch64.qcow2", Format: "qcow2",
		Arch: ArchAArch64, Accel: AccelTCG, MemMB: 2048, CPUs: 4, LAN: true,
		Ports:  []PortMap{{Host: 8080, Guest: 80, Proto: "udp"}},
		Kernel: "/data/vm/Image", Initrd: "/data/vm/initrd", Append: "console=ttyAMA0",
		DataDir: "/data/local/abox/qemu/share/qemu",
	}
	args := strings.Join(BuildArgs(m, "/run/c.sock", "/run/r.sock", "/run/q.sock"), " ")

	for _, must := range []string{
		"-machine virt", "-accel tcg,thread=multi", "-cpu cortex-a57",
		"hostfwd=udp:0.0.0.0:8080-:80",
		"-kernel /data/vm/Image", "-initrd /data/vm/initrd",
		"-append console=ttyAMA0", "-L /data/local/abox/qemu/share/qemu",
	} {
		if !strings.Contains(args, must) {
			t.Errorf("参数里缺 %q\n实际：%s", must, args)
		}
	}
	// KVM 下 CPU 直接用宿主，aarch64 也不再需要多线程 TCG。
	m.Accel = AccelKVM
	args = strings.Join(BuildArgs(m, "/run/c.sock", "/run/r.sock", "/run/q.sock"), " ")
	if !strings.Contains(args, "-cpu host") || strings.Contains(args, "thread=multi") {
		t.Errorf("KVM 参数不对：%s", args)
	}
}

func TestBuildArgsVNCDisplayAndInput(t *testing.T) {
	for _, arch := range []string{ArchX86_64, ArchAArch64} {
		t.Run(arch, func(t *testing.T) {
			m := &Meta{
				Name: "desktop", Image: "/data/vm/desktop.qcow2", Format: "qcow2",
				Arch: arch, Accel: AccelTCG, MemMB: 2048, CPUs: 2, VNC: true,
			}
			args := strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
			for _, must := range []string{
				"-vnc 0.0.0.0:0", "-device qemu-xhci",
				"-device usb-kbd", "-device usb-tablet",
			} {
				if !strings.Contains(args, must) {
					t.Errorf("VNC 参数里缺 %q\n实际：%s", must, args)
				}
			}
			if arch == ArchAArch64 && !strings.Contains(args, "-device virtio-gpu-pci") {
				t.Errorf("aarch64 VNC 应使用 virtio-gpu（ramfb 内核无驱动，GRUB 之后画面会卡死）：%s", args)
			}
			if arch == ArchX86_64 && !strings.Contains(args, "-vga std") {
				t.Errorf("x86_64 VNC 应保留标准 VGA：%s", args)
			}
		})
	}
}

// 安装 ISO 当光驱挂上并排在最前；磁盘退到第二，装好后清掉 ISO 才从磁盘引导。
func TestBuildArgsISO(t *testing.T) {
	m := &Meta{
		Name: "debian", Image: "/data/vm/debian.qcow2", Format: "qcow2",
		Arch: ArchX86_64, Accel: AccelTCG, MemMB: 2048, CPUs: 2,
		ISO: "/data/iso/debian-12.iso",
	}
	args := strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
	for _, must := range []string{
		"-cdrom /data/iso/debian-12.iso",
		"-boot order=d",
		"-device virtio-blk-pci,drive=disk0,bootindex=1",
	} {
		if !strings.Contains(args, must) {
			t.Errorf("x86_64 安装参数里缺 %q\n实际：%s", must, args)
		}
	}

	// aarch64 virt 没有 IDE，光驱走 USB 存储（edk2 带 USB 驱动）。
	m.Arch = ArchAArch64
	args = strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
	for _, must := range []string{
		"-device qemu-xhci",
		"-drive file=/data/iso/debian-12.iso,if=none,id=cd0,media=cdrom,readonly=on",
		"-device usb-storage,drive=cd0,bootindex=0",
		"-boot order=d",
	} {
		if !strings.Contains(args, must) {
			t.Errorf("aarch64 安装参数里缺 %q\n实际：%s", must, args)
		}
	}
}

// 设备模拟：芯片组、网卡、声卡、9p 共享、USB 平板都落到对应 QEMU 参数。
func TestBuildArgsDevices(t *testing.T) {
	dir := t.TempDir()
	m := &Meta{
		Name: "dev", Image: "/data/vm/dev.qcow2", Format: "qcow2",
		Arch: ArchX86_64, Accel: AccelTCG, MemMB: 1024, CPUs: 2,
		Machine: "pc", NIC: "e1000", Sound: "hda", Share: dir, Tablet: true,
		Ports: []PortMap{{Host: 2222, Guest: 22, Proto: "tcp"}},
	}
	args := strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
	for _, must := range []string{
		"-machine pc",
		"-device e1000,netdev=net0,romfile=",
		"-audiodev none,id=audio0", "-device intel-hda", "-device hda-duplex,audiodev=audio0",
		"-virtfs local,path=" + dir + ",mount_tag=" + ShareMountTag + ",security_model=none,multidevs=remap",
		"-device qemu-xhci", "-device usb-tablet",
	} {
		if !strings.Contains(args, must) {
			t.Errorf("设备参数里缺 %q\n实际：%s", must, args)
		}
	}

	// 明确不要网卡时不能留默认 e1000e（运行时没带它的 option ROM）。
	m.NIC = "none"
	args = strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
	if !strings.Contains(args, "-nic none") || strings.Contains(args, "netdev=net0") {
		t.Errorf("网卡 none 参数不对：%s", args)
	}
}

func TestHasVirtfs(t *testing.T) {
	root := t.TempDir()
	rt := &Runtime{Root: root}
	if rt.HasVirtfs() {
		t.Fatal("没有能力标记时应为 false")
	}
	dir := filepath.Join(root, "share", "abox")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "capabilities"), []byte("virtfs=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !rt.HasVirtfs() {
		t.Fatal("有 virtfs=1 标记时应为 true")
	}
}

func TestNormalizeDevices(t *testing.T) {
	if got, err := NormalizeMachine(ArchX86_64, "auto"); err != nil || got != "q35" {
		t.Errorf("x86 auto = %q, %v", got, err)
	}
	if got, err := NormalizeMachine(ArchAArch64, ""); err != nil || got != "virt" {
		t.Errorf("arm 默认 = %q, %v", got, err)
	}
	if _, err := NormalizeMachine(ArchAArch64, "q35"); err == nil {
		t.Error("aarch64 用 q35 应当报错")
	}
	if got, err := NormalizeNIC(""); err != nil || got != "virtio" {
		t.Errorf("网卡默认 = %q, %v", got, err)
	}
	if _, err := NormalizeNIC("ne2k"); err == nil {
		t.Error("未知网卡应当报错")
	}
	if got, err := NormalizeSound("none"); err != nil || got != "none" {
		t.Errorf("声卡 none = %q, %v", got, err)
	}
	dir := t.TempDir()
	if got, err := NormalizeShare(dir); err != nil || got != dir {
		t.Errorf("共享目录 = %q, %v", got, err)
	}
	if _, err := NormalizeShare(filepath.Join(dir, "missing")); err == nil {
		t.Error("不存在的共享目录应当报错")
	}
}

func TestPortLine(t *testing.T) {
	got := PortLine([]PortMap{{Host: 2222, Guest: 22, Proto: "tcp"}, {Host: 53, Guest: 53, Proto: "udp"}})
	if got != "2222->22/tcp, 53->53/udp" {
		t.Errorf("PortLine = %q", got)
	}
}

func TestSeedISOLayout(t *testing.T) {
	img, err := BuildSeedISO(SeedOptions{Hostname: "alpine", RootPassword: "pw"})
	if err != nil {
		t.Fatalf("生成种子盘失败: %v", err)
	}
	pvd := img[16*2048:]
	if string(pvd[1:6]) != "CD001" {
		t.Errorf("第 16 扇区不是 ISO9660 主卷描述符：%q", pvd[1:6])
	}
	if got := strings.TrimSpace(string(pvd[40:72])); got != "cidata" {
		t.Errorf("卷标 = %q，cloud-init 只认 cidata", got)
	}
	root := img[20*2048 : 21*2048]
	for _, name := range []string{"user-data", "meta-data"} {
		if !strings.Contains(string(root), name) {
			t.Errorf("根目录里找不到 Rock Ridge 名字 %q", name)
		}
	}
	body := string(img)
	if !strings.Contains(body, "chpasswd") || !strings.Contains(body, "root:pw") {
		t.Error("user-data 里没有设置 root 密码")
	}
	if !strings.Contains(body, "instance-id: alpine") {
		t.Error("meta-data 里没有 instance-id")
	}
}

func TestBuildArgsBIOS(t *testing.T) {
	m := &Meta{
		Name: "arm", Image: "/i.qcow2", Format: "qcow2", Arch: ArchAArch64,
		Accel: AccelTCG, MemMB: 1024, CPUs: 2, BIOS: "/q/qemu/share/qemu/edk2-aarch64-code.fd",
	}
	args := strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
	if !strings.Contains(args, "-bios /q/qemu/share/qemu/edk2-aarch64-code.fd") {
		t.Errorf("aarch64 应挂 UEFI 固件：%s", args)
	}
	// 直接内核引导时不需要固件
	m.Kernel = "/i/Image"
	args = strings.Join(BuildArgs(m, "/c.sock", "/r.sock", "/q.sock"), " ")
	if strings.Contains(args, "-bios") {
		t.Errorf("直接内核引导不该再挂 -bios：%s", args)
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"512M":  512 << 20,
		"4G":    4 << 30,
		"1T":    1 << 40,
		"64MiB": 64 << 20,
		"1024":  1024 << 20,
		"1.5G":  int64(1.5 * float64(1<<30)),
	}
	for in, want := range cases {
		got, err := ParseSize(in)
		if err != nil {
			t.Errorf("ParseSize(%q) 报错: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseSize(%q) = %d，期望 %d", in, got, want)
		}
	}
	for _, bad := range []string{"", "4X", "abc", "0G", "-1G"} {
		if _, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) 应当报错", bad)
		}
	}
}

// 真实 ISO 的解析测试：ABOX_TEST_ISO 指向一张带 GRUB 的安装 ISO 时才跑。
func TestExtractISOBoot(t *testing.T) {
	iso := os.Getenv("ABOX_TEST_ISO")
	if iso == "" {
		t.Skip("设置 ABOX_TEST_ISO 指向安装 ISO 才会运行")
	}
	dir := t.TempDir()
	k, i, ap, err := ExtractISOBoot(iso, dir)
	if err != nil {
		t.Fatalf("提取 ISO 内核失败: %v", err)
	}
	for _, p := range []string{k, i} {
		st, serr := os.Stat(p)
		if serr != nil || st.Size() == 0 {
			t.Errorf("%s 没有正常写出: %v", p, serr)
		}
	}
	if !strings.Contains(ap, "console=tty0") || !strings.Contains(ap, "console=ttyAMA0") {
		t.Errorf("命令行缺控制台参数: %q", ap)
	}
}
