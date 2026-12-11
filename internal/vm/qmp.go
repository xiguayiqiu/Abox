package vm

import (
	"encoding/json"
	"fmt"
	"net"
	"time"
)

// QMP 是 QEMU 机器协议（QMP）的最小客户端：只够握手、发命令、读返回值。
//
// 不用 human monitor（-monitor）是因为它的输出是给人看的文本，
// 状态查询要能被 App 当 JSON 用，就只能走 QMP。
type QMP struct {
	conn net.Conn
	dec  *json.Decoder
}

// DialQMP 连接并完成握手（读 greeting、发 qmp_capabilities）。
func DialQMP(path string, timeout time.Duration) (*QMP, error) {
	conn, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	q := &QMP{conn: conn, dec: json.NewDecoder(conn)}
	var greeting map[string]json.RawMessage
	if err := q.dec.Decode(&greeting); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("读 QMP 握手失败: %w", err)
	}
	if _, ok := greeting["QMP"]; !ok {
		_ = conn.Close()
		return nil, fmt.Errorf("%s 不是 QMP 通道", path)
	}
	if _, err := q.Execute("qmp_capabilities", nil); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return q, nil
}

// Execute 发一条 QMP 命令并等它的 return。
//
// 期间收到的事件帧（{"event": …}）直接跳过：QMP 通道上事件是异步推的，
// 不跳过就会把「命令返回值」读成「一条碰巧先到的事件」。
func (q *QMP) Execute(name string, args map[string]any) (json.RawMessage, error) {
	req := map[string]any{"execute": name}
	if len(args) > 0 {
		req["arguments"] = args
	}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := q.conn.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	for {
		var msg map[string]json.RawMessage
		if err := q.dec.Decode(&msg); err != nil {
			return nil, err
		}
		if _, ok := msg["event"]; ok {
			continue
		}
		if raw, ok := msg["error"]; ok {
			return nil, fmt.Errorf("QMP %s 失败: %s", name, string(raw))
		}
		if raw, ok := msg["return"]; ok {
			return raw, nil
		}
	}
}

// Close 关闭连接。
func (q *QMP) Close() error {
	if q == nil || q.conn == nil {
		return nil
	}
	return q.conn.Close()
}

// Status 是 query-status 的结果里我们关心的部分。
type Status struct {
	Running bool   `json:"running"`
	Status  string `json:"status"`
}

// QueryStatus 通过 QMP 取虚拟机当前的运行状态。
func (q *QMP) QueryStatus() (Status, error) {
	var st Status
	raw, err := q.Execute("query-status", nil)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, err
	}
	return st, nil
}
