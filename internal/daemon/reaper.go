// Package daemon 实现 abox 的两个常驻角色：
//
//	__daemon  守护进程：准备 rootfs 挂载、编排网络、持有实例生命周期
//	__holder  容器会话进程：在新命名空间里充当容器 PID 1，派生 exec/shell 会话
//	__entry   一次性入口：setsid + 抢控制终端 + chroot 后 exec 真实命令
package daemon

import (
	"abox/internal/i18n"
	"errors"
	"os"
	"os/signal"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Status 是一次进程退出的结果。
type Status struct {
	Code   int
	Signal int
}

// reaper 回收 holder 的直接子进程，以及被 init 收养前可能出现的僵尸进程。
//
// holder 不是容器 PID 1（不启用 PID namespace），所以这里只管自己的子树；
// wait4(-1) 会把已登记的会话进程状态全部收下，避免僵尸。
type reaper struct {
	mu        sync.Mutex
	waiters   map[int]chan Status
	collected map[int]Status
	dropped   []int
}

func newReaper() *reaper {
	return &reaper{
		waiters:   make(map[int]chan Status),
		collected: make(map[int]Status),
	}
}

// watch 订阅某个 pid 的退出状态。先登记再启动不会漏：状态会暂存在 collected。
func (r *reaper) watch(pid int) chan Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := make(chan Status, 1)
	if st, ok := r.collected[pid]; ok {
		delete(r.collected, pid)
		ch <- st
		return ch
	}
	r.waiters[pid] = ch
	return ch
}

// run 在 SIGCHLD 到来时批量回收，直到进程退出。
func (r *reaper) run() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, unix.SIGCHLD)
	for range sig {
		for {
			var ws unix.WaitStatus
			pid, err := unix.Wait4(-1, &ws, unix.WNOHANG, nil)
			if err != nil {
				if errors.Is(err, unix.EINTR) {
					continue
				}
				break // ECHILD：没有子进程了
			}
			if pid <= 0 {
				break
			}
			r.deliver(pid, toStatus(ws))
		}
	}
}

func (r *reaper) deliver(pid int, st Status) {
	r.mu.Lock()
	if ch, ok := r.waiters[pid]; ok {
		delete(r.waiters, pid)
		r.mu.Unlock()
		ch <- st
		return
	}
	// 还没登记（进程跑得比登记快），先存着。
	r.collected[pid] = st
	r.dropped = append(r.dropped, pid)
	if len(r.dropped) > 512 {
		for _, old := range r.dropped[:256] {
			delete(r.collected, old)
		}
		r.dropped = r.dropped[256:]
	}
	r.mu.Unlock()
}

func toStatus(ws unix.WaitStatus) Status {
	if ws.Exited() {
		return Status{Code: ws.ExitStatus()}
	}
	if ws.Signaled() {
		return Status{Signal: int(ws.Signal()), Code: 128 + int(ws.Signal())}
	}
	return Status{Code: -1}
}

// exitCode 把 Status 变成给 CLI 用的退出码。
func exitCode(st Status) int {
	if st.Signal > 0 {
		return 128 + st.Signal
	}
	return st.Code
}

func exitMessage(st Status) string {
	if st.Signal > 0 {
		return i18n.T("被信号 ", "killed by signal ") + signalName(st.Signal) + i18n.T(" 终止", " ")
	}
	if st.Code == 0 {
		return i18n.T("正常结束", "exited normally")
	}
	return i18n.T("退出码 ", "exit code ") + itoa(st.Code)
}

func signalName(sig int) string {
	names := map[int]string{1: "SIGHUP", 2: "SIGINT", 3: "SIGQUIT", 6: "SIGABRT", 8: "SIGFPE",
		9: "SIGKILL", 11: "SIGSEGV", 13: "SIGPIPE", 14: "SIGALRM", 15: "SIGTERM"}
	if n, ok := names[sig]; ok {
		return n
	}
	return itoa(sig)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// sleepMs 给收尾用的短等待。
func sleepMs(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }
