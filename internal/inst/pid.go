package inst

import "golang.org/x/sys/unix"

// syscall_kill 用 signal 0 探测进程是否存在。
func syscall_kill(pid int) error { return unix.Kill(pid, 0) }

// Signal 向实例进程发送信号。
func Signal(pid int, sig unix.Signal) error { return unix.Kill(pid, sig) }

// unix_flock 非阻塞排他锁。
func unix_flock(fd int) error { return unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) }
