package vm

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/term"
)

// detachKey 是脱离控制台的控制键（Ctrl-]）。
//
// 串口控制台里 Ctrl-C 必须原样送给客户机（不然没法中断虚拟机里的命令），
// 所以本地退出另设一个键：终端里按 Ctrl-] 回到 abox，客户机不受影响。
const detachKey = 0x1d

// AttachConsole 把当前终端接到虚拟机的串口控制台上（8250/PL011，客户机里的 ttyS0/ttyAMA0）。
//
// 只有一个客户端能占用这条通道：QEMU 的 chardev socket 是单连接的，
// 第二个 abox vm console 会一直等到前一个断开。终端网格尺寸由
// abox vm resize 实时推送（virtio-console 的 VIRTIO_CONSOLE_F_SIZE），
// 客户机收到后发 SIGWINCH。
func AttachConsole(name string) error {
	m, err := Load(name)
	if err != nil {
		return err
	}
	if !m.Running() {
		return fmt.Errorf("虚拟机 %s 没有在运行（abox vm ps 看状态）", name)
	}
	path, err := ConsoleSock(name)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return fmt.Errorf("连接串口 %s 失败: %w", path, err)
	}
	defer conn.Close()

	fd := int(os.Stdin.Fd())
	restore := func() {}
	if term.IsTerminal(fd) {
		old, err := term.MakeRaw(fd)
		if err != nil {
			return fmt.Errorf("终端切到原始模式失败: %w", err)
		}
		restore = func() { _ = term.Restore(fd, old) }
	}
	defer restore()

	if term.IsTerminal(int(os.Stderr.Fd())) {
		fmt.Fprintf(os.Stderr, "已接入 %s 的串口控制台（Ctrl-] 脱离）\r\n", name)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		copyStdin(conn, os.Stdin)
		// 输入侧结束时把写半边关掉，让输出侧读到 EOF 后一起退出。
		if cw, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	_, _ = io.Copy(os.Stdout, conn)
	// 输出侧结束通常意味着 QEMU 退出了；输入侧可能还阻塞在读终端上，
	// 这里不等它，直接把终端还回去。
	return nil
}

// copyStdin 把终端输入转给串口，途中拦下 detachKey。
func copyStdin(dst io.Writer, src io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			for i, b := range chunk {
				if b == detachKey {
					if i > 0 {
						_, _ = dst.Write(chunk[:i])
					}
					return
				}
			}
			if _, werr := dst.Write(chunk); werr != nil {
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return
			}
			return
		}
	}
}
