package daemon

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"abox/internal/i18n"
	"abox/internal/inst"
)

// progressMark 是阶段进度行的内部标记：holder/daemon 把面向用户的进度行
// 写进 progress.log，CLI 在等待就绪/停止期间增量读出并去掉标记后打印到 stdout，
// 于是 App 的开机/关机日志弹窗与终端都能实时看到「正在初始化 / 正在挂载」这类步骤。
const progressMark = "ABOX_STEP "

// progress 追加一条阶段进度。daemon 与 holder 的 stdout/stderr 都重定向到各自的
// 排查日志，这里另写一份干净的进度日志，避免把技术噪音倒给界面。
func progress(name, zh, en string, args ...any) {
	p := inst.ProgressLog(name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(f, progressMark+i18n.Sprintf(zh, en, args...))
	_ = f.Close()
}

// resetProgress 在每次启动/停止开始时清空进度日志，避免把上一次的步骤重放给界面。
func resetProgress(name string) {
	_ = os.WriteFile(inst.ProgressLog(name), nil, 0o644)
}

// ResetProgress 清空某别名的阶段进度日志，供一次性回收路径在开始前调用。
func ResetProgress(name string) { resetProgress(name) }

// FlushProgress 把当前已写入的阶段进度一次性打印到 stdout，供一次性回收路径收尾。
func FlushProgress(name string) {
	(&progressReader{name: name}).drain(func(line string) { fmt.Println(line) })
}

// progressReader 增量读取尚未转发给用户的阶段进度行。
type progressReader struct {
	name string
	off  int64
	last string
}

// drain 把新增的完整行交给 emit；末尾不完整的半行留到下一次，避免拆字。
// 相邻的重复行只显示一次（daemon 与 holder 可能同时报同一阶段）。
func (p *progressReader) drain(emit func(string)) {
	b, err := os.ReadFile(inst.ProgressLog(p.name))
	if err != nil {
		return
	}
	end := bytes.LastIndexByte(b, '\n')
	if end < 0 || int64(end+1) <= p.off {
		return
	}
	fresh := b[p.off : end+1]
	p.off = int64(end + 1)
	for _, line := range strings.Split(string(fresh), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, progressMark) {
			continue
		}
		if text := strings.TrimPrefix(line, progressMark); text != "" && text != p.last {
			p.last = text
			emit(text)
		}
	}
}
