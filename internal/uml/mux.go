//go:build linux

package uml

import (
	"abox/internal/i18n"
	"encoding/binary"
	"io"
	"sync"

	"abox/internal/wire"
)

// con0 是 UML 客户机与宿主之间唯一的字节流通道，不能承载多条独立的 wire 会话。
// 这里在其上加一层极简的通道复用：每个客户端（enter / exec / resize / sessions）
// 拿到一个独立 channelID，帧前面带 4 字节通道号，宿主与客户机各自用单读 goroutine
// 分发、单写锁串行写出，互不阻塞、互不交错。
//
// 帧格式：[4B channelID][1B frame type][4B payload len][payload]
// type == 0 的帧是关闭通知（len / payload 忽略），用于释放对端通道；
// type == 1 的帧是数据，payload 是该通道的**原始字节流片段**。
//
// mux 层只负责按通道分发字节流，不解析上层 wire 帧边界：
// 每条虚拟通道两端各自用 wire.NewConn 读写完整的 wire 帧。这样宿主侧的
// io.Copy(ch.mc, client) 一次读到半个或多个 wire 帧都不会破坏分帧，
// 也不再需要把字节流强行按「单帧」校验。
const (
	muxHeaderLen = 9
	muxTypeClose = 0
	muxTypeData  = 1
	// vim 这类全屏程序启动/重绘时会在一瞬间吐出成百上千个终端输出帧，
	// 队列要足够深，且满时绝不能关闭通道（见 deliver）。
	muxQueueSize = 4096
)

// muxFrame 是 con0 上传输的一个复用帧。
type muxFrame struct {
	Channel uint32
	Type    uint8
	Payload []byte
}

// writeMuxFrame 串行写出一帧；writeMu 由 con0 的持有者提供。
func writeMuxFrame(w io.Writer, writeMu *sync.Mutex, f muxFrame) error {
	buf := make([]byte, muxHeaderLen+len(f.Payload))
	binary.BigEndian.PutUint32(buf[0:4], f.Channel)
	buf[4] = f.Type
	binary.BigEndian.PutUint32(buf[5:9], uint32(len(f.Payload)))
	copy(buf[9:], f.Payload)
	writeMu.Lock()
	defer writeMu.Unlock()
	// con0 是字节流，Write 允许短写；必须写满整帧，否则帧头与载荷会截断并让对端失步。
	for len(buf) > 0 {
		n, err := w.Write(buf)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		buf = buf[n:]
	}
	return nil
}

// readMuxFrame 读取一帧。
func readMuxFrame(r io.Reader) (muxFrame, error) {
	var head [muxHeaderLen]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return muxFrame{}, err
	}
	n := binary.BigEndian.Uint32(head[5:9])
	if n > wire.MaxFrame {
		return muxFrame{}, i18n.Errorf("复用帧长度 %d 超过上限 %d", "mux frame length %d exceeds limit %d", n, wire.MaxFrame)
	}
	payload := make([]byte, n)
	if n > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return muxFrame{}, err
		}
	}
	return muxFrame{
		Channel: binary.BigEndian.Uint32(head[0:4]),
		Type:    head[4],
		Payload: payload,
	}, nil
}

// muxConn 是一个虚拟的双向字节流，底层落到 con0 的复用帧上。
//
// 关键：入站帧通过带缓冲队列投递，con0 单读 goroutine 永不因某个慢/卡住的
// 客户端而阻塞（此前使用无缓冲 io.Pipe，任一客户端读慢或关闭时序竞争都会
// 卡死全局读循环，进而让其他通道超时或触发连接被 reset）。
//
// Read 从本通道队列读取原始字节；Write 把任意长度的输入字节流封装成带通道号的
// 数据帧写出，不解释上层的 wire 帧边界。
type muxConn struct {
	id      uint32
	w       io.Writer
	writeMu *sync.Mutex
	q       chan []byte
	cur     []byte
	once    sync.Once
	done    chan struct{}
}

func newMuxConn(id uint32, w io.Writer, writeMu *sync.Mutex) *muxConn {
	return &muxConn{
		id: id, w: w, writeMu: writeMu,
		q:    make(chan []byte, muxQueueSize),
		done: make(chan struct{}),
	}
}

// deliver 由 con0 单读 goroutine 调用，把一帧投递到本通道队列。
//
// 队列满时丢弃最旧的一帧，给新帧腾位置，绝不因为拥塞关闭通道：
// vim / less 这类全屏程序启动时会瞬间吐出大量终端帧，App 侧解码稍慢就会堆满队列。
// 此前满时返回 false 让调用方 closeChannel，直接把正在跑 vim 的会话通道拆掉，
// 表现为「一用 vim 就失去 shell 会话」，而容器里的 shell 其实还活着。
// 丢掉旧帧至多是屏幕少刷新一瞬，vim 后续会重绘，远好于断开整个连接。
func (c *muxConn) deliver(frame []byte) bool {
	for {
		select {
		case <-c.done:
			return false
		case c.q <- frame:
			// 发送与关闭同时就绪时以关闭为准
			select {
			case <-c.done:
				return false
			default:
			}
			return true
		default:
			select {
			case <-c.q: // 丢一帧最旧的
			case <-c.done:
				return false
			default:
			}
		}
	}
}

func (c *muxConn) Read(p []byte) (int, error) {
	for len(c.cur) == 0 {
		select {
		case f := <-c.q:
			c.cur = f
		case <-c.done:
			return 0, io.EOF
		}
	}
	n := copy(p, c.cur)
	c.cur = c.cur[n:]
	return n, nil
}

func (c *muxConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	f := muxFrame{Channel: c.id, Type: muxTypeData, Payload: p}
	if err := writeMuxFrame(c.w, c.writeMu, f); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close 释放本端通道并通知对端关闭。
func (c *muxConn) Close() error {
	var err error
	c.once.Do(func() {
		close(c.done)
		err = writeMuxFrame(c.w, c.writeMu, muxFrame{Channel: c.id, Type: muxTypeClose})
	})
	return err
}

// closeLocal 只释放本端队列，不向对端发关闭帧（对端已主动关闭时调用）。
func (c *muxConn) closeLocal() {
	c.once.Do(func() {
		close(c.done)
	})
}
