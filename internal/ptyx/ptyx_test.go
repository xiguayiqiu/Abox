package ptyx

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestOpenReadWriteRoundTrip(t *testing.T) {
	p, err := Open(120, 40)
	if err != nil {
		t.Skipf("当前环境无法创建伪终端: %v", err)
	}
	defer p.Close()
	if p.Path == "" {
		t.Fatal("没拿到 pts 路径")
	}
	// 从端写、主端读（模拟子进程输出）。
	go func() {
		_, _ = p.Slave.WriteString("from-child\n")
	}()
	deadline := time.Now().Add(2 * time.Second)
	got := make([]byte, 0, 32)
	buf := make([]byte, 16)
	for time.Now().Before(deadline) && len(got) < 12 {
		_ = unix.SetNonblock(int(p.Master.Fd()), false)
		n, err := p.Master.Read(buf)
		if n > 0 {
			got = append(got, buf[:n]...)
		}
		if err != nil {
			break
		}
	}
	// ONLCR 会把 \n 翻成 \r\n，这正是 shell 提示符不乱排的原因。
	if string(got) != "from-child\r\n" {
		t.Fatalf("主端读到 %q，期望 from-child 带 CRLF", got)
	}
	// 主端写、从端读（模拟用户输入回显路径）。
	if _, err := p.Master.WriteString("ls\r"); err != nil {
		t.Fatal(err)
	}
	rb := make([]byte, 8)
	_ = p.Slave.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := p.Slave.Read(rb)
	// 规范模式 + ICRNL：主端写的 \r 到从端变成 \n，作业控制行为与真实终端一致。
	if err != nil || string(rb[:n]) != "ls\n" {
		t.Fatalf("从端读到 %q (%v)", rb[:n], err)
	}
}

func TestResizeReflectsWinsize(t *testing.T) {
	p, err := Open(80, 24)
	if err != nil {
		t.Skipf("当前环境无法创建伪终端: %v", err)
	}
	defer p.Close()
	if err := p.Resize(132, 43); err != nil {
		t.Fatal(err)
	}
	ws, err := unix.IoctlGetWinsize(int(p.Master.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		t.Fatal(err)
	}
	if int(ws.Col) != 132 || int(ws.Row) != 43 {
		t.Fatalf("窗口大小没生效: %+v", ws)
	}
	// 0 值应当被忽略，不会把终端压成 0x0。
	if err := p.Resize(0, 0); err != nil {
		t.Fatal(err)
	}
	if p.Cols != 132 || p.Rows != 43 {
		t.Fatalf("Resize(0,0) 不该改变尺寸: %dx%d", p.Cols, p.Rows)
	}
}

func TestCloseSlaveMakesMasterEOF(t *testing.T) {
	p, err := Open(80, 24)
	if err != nil {
		t.Skipf("当前环境无法创建伪终端: %v", err)
	}
	defer p.Close()
	// 再开一份从端，模拟子进程持有；两份都关闭后主端应报 EIO。
	clone, err := openTTY(p.Path)
	if err != nil {
		t.Skipf("打不开 pts 从端: %v", err)
	}
	if err := p.CloseSlave(); err != nil {
		t.Fatal(err)
	}
	if p.Slave != nil {
		t.Error("CloseSlave 后应置空")
	}
	if err := clone.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 8)
		_, err := p.Master.Read(buf)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("所有从端关闭后主端应结束")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("主端读没有随从端关闭而结束，holder 会误判会话仍在运行")
	}
}
