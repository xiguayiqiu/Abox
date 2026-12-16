package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// logWriter 是一个服务的日志落盘器：追加写，超过上限就轮转。
//
// 轮转必须有，但只做最朴素的 rename：容器里 `/var/log` 常常就在 rootfs 目录上，
// 一个啰嗦的服务几天就能把手机存储吃掉。完整方案（按大小+天数压缩）交给
// 发行版自己的 logrotate，arun 只保证「不会无声涨死」。
// 用 mutex 护住 f：停服务时「等进程退出 → 写 stopped → 关文件」和 watch 的
// 「关文件」可能在两个 goroutine 里交错，不加锁会撞上。
type logWriter struct {
	path  string
	maxKB int
	keep  int

	mu   sync.Mutex
	f    *os.File
	size int64
}

func newLogWriter(path string, maxKB, keep int) *logWriter {
	return &logWriter{path: path, maxKB: maxKB, keep: keep}
}

func (w *logWriter) open() error {
	if err := os.MkdirAll(filepath.Dir(w.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if st, serr := f.Stat(); serr == nil {
		w.size = st.Size()
	}
	w.f = f
	w.mu.Unlock()
	return nil
}

// write 供 exec 的 stdout/stderr 直接使用（io.Writer）
func (w *logWriter) writeOnce(p []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return
	}
	n, _ := w.f.Write(p)
	w.size += int64(n)
	if w.maxKB > 0 && w.size >= int64(w.maxKB)*1024 {
		w.rotate()
	}
}

// rotate 轮转日志（调用方须已持锁）
func (w *logWriter) rotate() {
	if w.f == nil {
		return
	}
	_ = w.f.Close()
	w.f = nil
	if w.keep <= 0 {
		// 不保留历史：直接截断，日志文件本身继续用
		if f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
			w.f, w.size = f, 0
		}
		return
	}
	// name.log.2 -> .3, .1 -> .2, name.log -> .1（保留 keep 份）
	_ = os.Remove(fmt.Sprintf("%s.%d", w.path, w.keep))
	for i := w.keep - 1; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", w.path, i), fmt.Sprintf("%s.%d", w.path, i+1))
	}
	_ = os.Rename(w.path, w.path+".1")
	if f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		w.f, w.size = f, 0
	}
}

func (w *logWriter) note(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return
	}
	_, _ = w.f.Write([]byte("[arun " + time.Now().Format("2006-01-02 15:04:05") + "] " + text + "\n"))
}

func (w *logWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f != nil {
		_ = w.f.Close()
		w.f = nil
	}
}

// tailLines 返回日志末尾最多 n 行（倒序读取，不把整个文件吃进内存）。
func tailLines(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	chunk := int64(8 << 10)
	var buf []byte
	pos := st.Size()
	for pos > 0 && strings.Count(string(buf), "\n") <= n {
		read := chunk
		if pos < read {
			read = pos
		}
		pos -= read
		tmp := make([]byte, read)
		if _, err := f.ReadAt(tmp, pos); err != nil && err != io.EOF {
			return nil, err
		}
		buf = append(tmp, buf...)
	}
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}
