// Package wire 定义 abox 各进程之间的最小帧协议。
//
// 一帧 = 1 字节类型 + 4 字节大端长度 + 载荷。控制类载荷是 JSON，
// 数据类载荷是原样的终端字节，避免对 pty 输出做二次编码。
package wire

import (
	"abox/internal/i18n"
	"encoding/binary"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// FrameType 是帧头里的类型字节。
type FrameType uint8

const (
	FrameReq    FrameType = 1 // 客户端 -> 服务端：JSON 请求
	FrameEvent  FrameType = 2 // 服务端 -> 客户端：JSON 事件
	FrameStdout FrameType = 3
	FrameStderr FrameType = 4
	FrameStdin  FrameType = 5 // 客户端 -> 服务端
	FrameWinch  FrameType = 6 // 客户端 -> 服务端：JSON 窗口大小
)

// MaxFrame 限制单帧长度，防止坏数据把内存吃光。
const MaxFrame = 1 << 20

// 请求里的 op 取值。
const (
	OpExec  = "exec"
	OpShell = "shell"
	OpList  = "list"
	OpKill  = "kill"
	// OpResize 改一个已存在会话的窗口尺寸（App 这类管道客户端只能靠它同步尺寸）。
	OpResize  = "resize"
	OpStatus  = "status"
	OpStop    = "stop"
	OpCleanup = "cleanup"
)

// Request 是客户端发出的第一个请求帧。
type Request struct {
	Op      string   `json:"op"`
	Session string   `json:"session,omitempty"`
	Argv    []string `json:"argv,omitempty"`
	Cwd     string   `json:"cwd,omitempty"`
	Tty     bool     `json:"tty,omitempty"`
	Term    string   `json:"term,omitempty"`
	Cols    int      `json:"cols,omitempty"`
	Rows    int      `json:"rows,omitempty"`
	Shell   string   `json:"shell,omitempty"`
	// User 是这次会话要用的容器账号（enter 的 -u）；空表示用实例默认用户。
	User string   `json:"user,omitempty"`
	Env  []string `json:"env,omitempty"`
	// EnvFallback 是客户端语言一类的兜底环境：容器自己的 /etc/environment、
	// profile/rc 优先，客户端只在容器没配置时生效；-e 显式值仍走 Env 并压过一切。
	EnvFallback []string `json:"env_fallback,omitempty"`
	// Force 只对 kill 有意义：SIGTERM 叫不动的会话用 SIGKILL。
	Force bool `json:"force,omitempty"`
}

// Winch 是客户端终端尺寸变化。
type Winch struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// SessionInfo 是 holder 汇报的会话摘要。
type SessionInfo struct {
	ID        string    `json:"id"`
	Pid       int       `json:"pid"`
	Tty       bool      `json:"tty"`
	Persist   bool      `json:"persist"`
	Command   string    `json:"command"`
	Clients   int       `json:"clients"`
	CreatedAt time.Time `json:"created_at"`
	Finished  bool      `json:"finished"`
	Code      int       `json:"code"`
	Buffered  int       `json:"buffered"`
}

// Event 是服务端回给客户端的状态帧。
type Event struct {
	Kind    string          `json:"kind"`
	Session string          `json:"session,omitempty"`
	Pid     int             `json:"pid,omitempty"`
	Code    int             `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
	Replay  int             `json:"replay,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// 事件类型。
const (
	KindStarted  = "started"
	KindAttached = "attached"
	KindExit     = "exit"
	KindError    = "error"
	KindOK       = "ok"
	KindData     = "data"
)

// Frame 是一次读到的帧。
type Frame struct {
	Type    FrameType
	Payload []byte
}

// Conn 是一个双向帧通道，写操作串行化。
type Conn struct {
	mu sync.Mutex
	rw io.ReadWriteCloser
}

// SetDeadline 给底层连接设截止时间，探测类调用靠它兜住挂死的读写。
//
// 底层不是 net.Conn（比如测试里的管道）时直接忽略，别让探测把整个命令带崩。
func (c *Conn) SetDeadline(t time.Time) error {
	if d, ok := c.rw.(interface{ SetDeadline(time.Time) error }); ok {
		return d.SetDeadline(t)
	}
	return nil
}

// NewConn 包装一个已经建立好的连接。
func NewConn(rw io.ReadWriteCloser) *Conn {
	return &Conn{rw: rw}
}

// Close 关闭底层连接。
func (c *Conn) Close() error { return c.rw.Close() }

// WriteFrame 写出一帧。
func (c *Conn) WriteFrame(t FrameType, payload []byte) error {
	if len(payload) > MaxFrame {
		return i18n.Errorf("帧长度 %d 超过上限 %d", "frame length %d exceeds limit %d", len(payload), MaxFrame)
	}
	buf := make([]byte, 5+len(payload))
	buf[0] = byte(t)
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(payload)))
	copy(buf[5:], payload)

	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.rw.Write(buf)
	return err
}

// WriteJSON 序列化后写出一帧。
func (c *Conn) WriteJSON(t FrameType, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.WriteFrame(t, b)
}

// WriteEvent 写出一个事件帧。
func (c *Conn) WriteEvent(ev Event) error { return c.WriteJSON(FrameEvent, ev) }

// ReadFrame 读入一帧。
func (c *Conn) ReadFrame() (FrameType, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(c.rw, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:5])
	if n > MaxFrame {
		return 0, nil, i18n.Errorf("帧长度 %d 超过上限 %d", "frame length %d exceeds limit %d", n, MaxFrame)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(c.rw, payload); err != nil {
		return 0, nil, err
	}
	return FrameType(head[0]), payload, nil
}

// ReadRequest 读取一个请求帧。
func (c *Conn) ReadRequest() (Request, error) {
	var req Request
	t, payload, err := c.ReadFrame()
	if err != nil {
		return req, err
	}
	if t != FrameReq {
		return req, i18n.Errorf("期望请求帧，实际类型 %d", "expected request frame, got type %d", t)
	}
	return req, json.Unmarshal(payload, &req)
}

// ReadEvent 读取一个事件帧。
func (c *Conn) ReadEvent() (Event, error) {
	var ev Event
	t, payload, err := c.ReadFrame()
	if err != nil {
		return ev, err
	}
	if t != FrameEvent {
		return ev, i18n.Errorf("期望事件帧，实际类型 %d", "expected event frame, got type %d", t)
	}
	return ev, json.Unmarshal(payload, &ev)
}
