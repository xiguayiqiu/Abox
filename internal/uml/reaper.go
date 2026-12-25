//go:build linux

package uml

import (
	"os"
	"os/signal"
	"sync"

	"golang.org/x/sys/unix"
)

// guestReaper 在 UML 客户机里以 SIGCHLD 触发批量 wait4(-1, WNOHANG, nil) 回收子进程。
//
// 不用 Go 的 exec.Cmd.Wait()：它内部调用 wait4(pid, &rusage) 传非 nil 的 rusage，
// 定制的 ARM64 UML 内核对此返回 EINVAL（表现为会话退出事件带 "invalid argument"）。
// 与类 chroot 模式的 daemon.reaper 保持一致，rusage 传 nil。
type guestReaper struct {
	mu        sync.Mutex
	waiters   map[int]chan int
	collected map[int]int
}

func newGuestReaper() *guestReaper {
	return &guestReaper{
		waiters:   make(map[int]chan int),
		collected: make(map[int]int),
	}
}

func (r *guestReaper) watch(pid int) chan int {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := make(chan int, 1)
	if code, ok := r.collected[pid]; ok {
		delete(r.collected, pid)
		ch <- code
		return ch
	}
	r.waiters[pid] = ch
	return ch
}

func (r *guestReaper) deliver(pid, code int) {
	r.mu.Lock()
	ch := r.waiters[pid]
	delete(r.waiters, pid)
	r.mu.Unlock()
	if ch != nil {
		ch <- code
		return
	}
	r.collected[pid] = code
	if len(r.collected) > 512 {
		for p := range r.collected {
			delete(r.collected, p)
			break
		}
	}
}

func (r *guestReaper) run() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, unix.SIGCHLD)
	for range sig {
		for {
			var ws unix.WaitStatus
			pid, err := unix.Wait4(-1, &ws, unix.WNOHANG, nil)
			if err != nil || pid <= 0 {
				break
			}
			code := -1
			if ws.Exited() {
				code = ws.ExitStatus()
			} else if ws.Signaled() {
				code = 128 + int(ws.Signal())
			}
			r.deliver(pid, code)
		}
	}
}
