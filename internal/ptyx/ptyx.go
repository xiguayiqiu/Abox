// Package ptyx 用 ioctl 直接开一对伪终端，不依赖 cgo。
package ptyx

import (
	"abox/internal/i18n"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// openTTY 用 unix.Open 拿 O_NOCTTY，再包成阻塞的 *os.File。
func openTTY(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

// Pty 是主从终端对。Master 由持有者（holder）读写，Slave 交给容器内进程。
type Pty struct {
	Master *os.File
	Slave  *os.File
	Path   string
	Cols   int
	Rows   int
}

// Open 创建一对 pty；cols/rows 为 0 时用 80x24。
func Open(cols, rows int) (*Pty, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	master, err := openTTY("/dev/ptmx")
	if err != nil {
		return nil, i18n.Errorf("打开 /dev/ptmx 失败: %w", "failed to open /dev/ptmx: %w", err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		master.Close()
		return nil, i18n.Errorf("获取 PTY 编号失败: %w", "failed to get PTY number: %w", err)
	}
	// TIOCSPTLCK 传的是 int* 而不是 int 值，用 IoctlSetPointerInt 才对。
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		master.Close()
		return nil, i18n.Errorf("解锁 PTY 从端失败: %w", "failed to unlock PTY slave: %w", err)
	}
	path := "/dev/pts/" + strconv.Itoa(n)
	// O_NOCTTY 必须带上：holder 是会话首进程，否则开从端会把它变成控制终端。
	slave, err := openTTY(path)
	if err != nil {
		master.Close()
		return nil, i18n.Errorf("打开 %s 失败: %w", "failed to open %s: %w", path, err)
	}
	p := &Pty{Master: master, Slave: slave, Path: path, Cols: cols, Rows: rows}
	if err := p.Resize(cols, rows); err != nil {
		p.Close()
		return nil, i18n.Errorf("设置 PTY 窗口尺寸失败: %w", "failed to set PTY window size: %w", err)
	}
	return p, nil
}

// Resize 调整终端窗口大小，容器内会收到 SIGWINCH。
func (p *Pty) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	p.Cols, p.Rows = cols, rows
	return unix.IoctlSetWinsize(int(p.Master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
		Row: uint16(rows), Col: uint16(cols),
	})
}

// CloseSlave 在子进程启动后由持有者关闭从端，保证退出时 Master 读到 EOF。
func (p *Pty) CloseSlave() error {
	if p.Slave == nil {
		return nil
	}
	err := p.Slave.Close()
	p.Slave = nil
	return err
}

// Close 释放两端。
func (p *Pty) Close() error {
	var err1, err2 error
	if p.Slave != nil {
		err1 = p.Slave.Close()
		p.Slave = nil
	}
	if p.Master != nil {
		err2 = p.Master.Close()
		p.Master = nil
	}
	if err1 != nil {
		return err1
	}
	return err2
}
