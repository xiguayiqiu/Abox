package wire

import (
	"bytes"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestFrameRoundTrip(t *testing.T) {
	a, b := net.Pipe()
	done := make(chan error, 1)
	go func() {
		c := NewConn(a)
		defer c.Close()
		if err := c.WriteJSON(FrameReq, Request{Op: OpExec, Argv: []string{"uname", "-a"}, Tty: false,
			Cols: 100, Rows: 30, Env: []string{"FOO=bar"}}); err != nil {
			done <- err
			return
		}
		if err := c.WriteFrame(FrameStdout, []byte("hello")); err != nil {
			done <- err
			return
		}
		done <- c.WriteEvent(Event{Kind: KindExit, Code: 3, Session: "1"})
	}()
	defer b.Close()
	conn := NewConn(b)
	req, err := conn.ReadRequest()
	if err != nil {
		t.Fatal(err)
	}
	if req.Op != OpExec || len(req.Argv) != 2 || req.Cols != 100 || len(req.Env) != 1 {
		t.Fatalf("请求帧内容不对: %+v", req)
	}
	typ, payload, err := conn.ReadFrame()
	if err != nil || typ != FrameStdout || string(payload) != "hello" {
		t.Fatalf("数据帧不对: %v %v %q", typ, err, payload)
	}
	ev, err := conn.ReadEvent()
	if err != nil || ev.Kind != KindExit || ev.Code != 3 || ev.Session != "1" {
		t.Fatalf("事件帧不对: %+v %v", ev, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestReadRejectsOversizedFrame(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() {
		// 5 字节头声明超长载荷
		head := []byte{byte(FrameStdout), 0xff, 0xff, 0xff, 0xff}
		_, _ = b.Write(head)
		time.Sleep(50 * time.Millisecond)
		_ = b.Close()
	}()
	if _, _, err := NewConn(a).ReadFrame(); err == nil {
		t.Fatal("超长帧应被拒绝")
	}
}

func TestEmptyWriteIsRoundTripped(t *testing.T) {
	var buf bytes.Buffer
	c := NewConn(nopCloser{&buf})
	if err := c.WriteFrame(FrameStdin, nil); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 5 {
		t.Fatalf("空帧应有 5 字节头，得到 %d", buf.Len())
	}
	r := NewConn(nopCloser{&buf})
	typ, payload, err := r.ReadFrame()
	if err != nil || typ != FrameStdin || len(payload) != 0 {
		t.Fatalf("空帧读取不对: %v %v %v", typ, payload, err)
	}
}

type nopCloser struct{ *bytes.Buffer }

func (nopCloser) Close() error { return nil }

func TestEventJSONShape(t *testing.T) {
	b, err := json.Marshal(Event{Kind: KindStarted, Session: "1", Pid: 42})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"kind":"started"`)) || !bytes.Contains(b, []byte(`"pid":42`)) {
		t.Fatalf("事件 JSON 结构不对: %s", b)
	}
	if bytes.Contains(b, []byte(`"data"`)) {
		t.Fatalf("空字段应被省略: %s", b)
	}
}
