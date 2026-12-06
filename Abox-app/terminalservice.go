package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// TerminalData 终端输出事件负载。
type TerminalData struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

// TerminalExit 终端退出事件负载。
type TerminalExit struct {
	ID   string `json:"id"`
	Code int    `json:"code"`
}

// TerminalStatus 终端会话状态。
type TerminalStatus struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Mode   string `json:"mode"` // pty / pipe
	Active bool   `json:"active"`
}

type termSession struct {
	id     string
	name   string
	mode   string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	closed bool
	mu     sync.Mutex
}

// TerminalService 容器终端：`abox -n <alias> shell [N]` 的流式封装。
type TerminalService struct {
	r       *runner
	app     *application.App
	mu      sync.Mutex
	sess    map[string]*termSession
	counter int
}

func (t *TerminalService) emitData(id, data string) {
	if t.app != nil {
		t.app.Event.Emit("terminal:data", TerminalData{ID: id, Data: data})
	}
}

func (t *TerminalService) emitExit(id string, code int) {
	if t.app != nil {
		t.app.Event.Emit("terminal:exit", TerminalExit{ID: id, Code: code})
	}
}

// Open 打开容器会话。session <= 0 表示会话 0（enter 等价）。
func (t *TerminalService) Open(name string, session int) Result {
	if name == "" {
		return errResult("缺少别名")
	}
	st := t.r.settings.load()
	bin := st.AboxPath
	if bin == "" {
		bin = t.r.detect()
	}
	if bin == "" {
		return errResult("未找到 abox 二进制")
	}

	aboxArgs := shellQuote(bin) + " -n " + shellQuote(name) + " shell"
	if session > 0 {
		aboxArgs += " " + fmt.Sprint(session)
	}
	shellCmd := aboxArgs
	mode := "pipe"
	if st.TerminalPTY {
		shellCmd = "script -qfc " + shellQuote(aboxArgs) + " /dev/null"
		mode = "pty"
	}

	suName, suArgs := t.r.shellCommand(st, shellCmd)
	cmd := exec.Command(suName, suArgs...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if st.ABOXHome != "" {
		cmd.Env = append(cmd.Env, "ABOX_HOME="+st.ABOXHome)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return errResult("stdin 管道失败: " + err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errResult("stdout 管道失败: " + err.Error())
	}
	cmd.Stderr = cmd.Stdout // 与 wails3 移动示例一致的合并策略

	t.mu.Lock()
	if t.sess == nil {
		t.sess = map[string]*termSession{}
	}
	t.counter++
	id := fmt.Sprintf("term-%d-%d", time.Now().UnixNano(), t.counter)
	s := &termSession{id: id, name: name, mode: mode, cmd: cmd, stdin: stdin}
	t.sess[id] = s
	t.mu.Unlock()

	if err := cmd.Start(); err != nil {
		t.mu.Lock()
		delete(t.sess, id)
		t.mu.Unlock()
		if mode == "pty" && strings.Contains(err.Error(), "executable file not found") {
			return errResult("找不到 script 命令，可在设置中关闭 PTY 模式")
		}
		return errResult("启动失败: " + err.Error())
	}

	go t.pump(s, stdout)
	go func() {
		werr := cmd.Wait()
		code := 0
		if werr != nil {
			var ee *exec.ExitError
			if ok := asExitError(werr, &ee); ok {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		t.mu.Lock()
		deleted := t.sess[id] == nil
		delete(t.sess, id)
		t.mu.Unlock()
		if !deleted {
			t.emitExit(id, code)
		}
	}()

	return okResult(map[string]any{"id": id, "name": name, "mode": mode})
}

func (t *TerminalService) pump(s *termSession, r io.Reader) {
	buf := make([]byte, 4096)
	carry := []byte{}
	for {
		n, err := r.Read(buf)
		if n > 0 {
			data := append(carry, buf[:n]...)
			split := utf8SplitPoint(data)
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			if split > 0 {
				t.emitData(s.id, sanitizeUTF8(data[:split]))
			}
			carry = append([]byte(nil), data[split:]...)
		}
		if err != nil {
			if len(carry) > 0 {
				t.emitData(s.id, sanitizeUTF8(carry))
			}
			return
		}
	}
}

// utf8SplitPoint 返回可安全解码的前缀长度：
// 末尾不完整的 UTF-8 序列留到下一块再发，避免跨块乱码。
func utf8SplitPoint(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	for i := len(data) - 1; i >= 0 && i >= len(data)-4; i-- {
		b := data[i]
		if b&0xC0 == 0x80 {
			continue // 续字节
		}
		var want int
		switch {
		case b&0x80 == 0:
			want = 1
		case b&0xE0 == 0xC0:
			want = 2
		case b&0xF0 == 0xE0:
			want = 3
		case b&0xF8 == 0xF0:
			want = 4
		default:
			return len(data) // 非法首字节，交给 sanitize 处理
		}
		if len(data)-i < want {
			return i
		}
		return len(data)
	}
	return len(data)
}

// Write 向前台终端写入用户输入。
func (t *TerminalService) Write(id string, data string) Result {
	t.mu.Lock()
	s := t.sess[id]
	t.mu.Unlock()
	if s == nil {
		return errResult("会话不存在或已结束")
	}
	_, err := s.stdin.Write([]byte(data))
	if err != nil {
		return errResult("写入失败: " + err.Error())
	}
	return okResult(nil)
}

// Close 关闭终端会话。
func (t *TerminalService) Close(id string) Result {
	t.mu.Lock()
	s := t.sess[id]
	if s != nil {
		s.closed = true
		delete(t.sess, id)
	}
	t.mu.Unlock()
	if s == nil {
		return okResult(nil)
	}
	_ = s.stdin.Close()
	if s.cmd != nil && s.cmd.Process != nil {
		go func() {
			time.Sleep(500 * time.Millisecond)
			s.mu.Lock()
			alive := true
			s.mu.Unlock()
			if alive && s.cmd.ProcessState == nil {
				_ = s.cmd.Process.Kill()
			}
		}()
	}
	return okResult(nil)
}

// Sessions 当前活动终端列表。
func (t *TerminalService) Sessions() Result {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := []TerminalStatus{}
	for id, s := range t.sess {
		list = append(list, TerminalStatus{ID: id, Name: s.name, Mode: s.mode, Active: true})
	}
	return okResult(list)
}

// sanitizeUTF8 将字节流转为合法 UTF-8 字符串（非法字节替换），
// 保证跨 JSON 事件传输不丢结构。
func sanitizeUTF8(b []byte) string {
	out := make([]rune, 0, len(b))
	for _, r := range string(b) {
		if r == 0xFFFD {
			r = '?'
		}
		out = append(out, r)
	}
	return string(out)
}
