package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"
)

// ctlReq / ctlResp 是 arun 客户端与监督进程之间的一行 JSON 协议。
//
// 之所以要有这条 socket：`arun start nginx` 必须让**已经在跑的那个监督进程**去动手，
// 而不是自己 fork 一份——否则就有两个监督者抢同一个服务，状态再也对不上。
type ctlReq struct {
	Op   string `json:"op"`
	Name string `json:"name,omitempty"`
}

type ctlResp struct {
	OK bool `json:"ok"`
	// Code/Args 是给人看的那句话的稳定形式；Error 只装意外错误（英文原文）。
	Code     string   `json:"code,omitempty"`
	Args     []string `json:"args,omitempty"`
	Error    string   `json:"error,omitempty"`
	Info     *Info    `json:"info,omitempty"`
	Services []Info   `json:"services,omitempty"`
	Warn     []string `json:"warn,omitempty"`
	Version  string   `json:"version,omitempty"`
}

// ctlBackend 是监督进程给 ctl socket 提供的操作集合。
// runit 与 systemd 两套监督器都实现它，handleCtl 因此不用知道自己在管哪种模式。
type ctlBackend interface {
	List() []Info
	Get(name string) (Info, bool)
	Start(name string) error
	Stop(name string) error
	Restart(name string) error
	SetEnabled(name string, on bool) error
	Reload() []string
	Shutdown()
}

// listenCtl 建控制 socket。mode 决定用哪条 socket：runit 沿用历史路径
// /run/arun/ctl.sock，systemd 用独立的 /run/arun/systemd.sock。
//
// 已存在时要分清「上一个监督进程还活着」和「上次被 kill -9 留下的死 socket」：
// 前者必须拒绝第二个监督者（两个监督者是最坏的情况），后者要能自动清掉，
// 否则容器重启后 arun 永远起不来。判据是能不能连上并问到 version。
func listenCtl(l Layout, m Mode) (net.Listener, error) {
	if err := os.MkdirAll(l.RunDir, 0o755); err != nil {
		return nil, err
	}
	sock := l.ctlSockFor(m)
	if _, err := os.Stat(sock); err == nil {
		if resp, cerr := callCtl(sock, ctlReq{Op: "version"}); cerr == nil && resp.OK {
			return nil, fmt.Errorf("%s", msg(kAlreadySupervising, resp.Version))
		}
		_ = os.Remove(sock)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	// 容器里服务常以别的用户跑，socket 收太紧会让人以为 arun 坏了；
	// 这层权限只防误操作，不当安全边界（容器内本来就是 root）。
	_ = os.Chmod(sock, 0o660)
	return ln, nil
}

func (s *Supervisor) listenCtl() (net.Listener, error) { return listenCtl(s.layout, ModeRunit) }

func serveCtl(ln net.Listener, backend ctlBackend) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return // listener 关掉即退出（Shutdown 路径）
		}
		go handleCtl(backend, c)
	}
}

func (s *Supervisor) serveCtl(ln net.Listener) { serveCtl(ln, s) }

func handleCtl(s ctlBackend, c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	if !sc.Scan() {
		return
	}
	var req ctlReq
	resp := ctlResp{OK: true}
	if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
		resp = ctlResp{OK: false, Code: codeBadRequest, Args: []string{err.Error()}}
	} else {
		switch req.Op {
		case "version":
			resp.Version = VERSION
		case "list":
			resp.Services = s.List()
		case "status":
			info, ok := s.Get(req.Name)
			if !ok {
				resp = failOf(newErr(codeNoService, req.Name))
			} else {
				resp.Info = &info
			}
		case "start":
			if err := s.Start(req.Name); err != nil {
				resp = failOf(err)
			} else {
				info, _ := s.Get(req.Name)
				resp.Info = &info
			}
		case "stop":
			if err := s.Stop(req.Name); err != nil {
				resp = failOf(err)
			} else {
				info, _ := s.Get(req.Name)
				resp.Info = &info
			}
		case "restart":
			if err := s.Restart(req.Name); err != nil {
				resp = failOf(err)
			} else {
				info, _ := s.Get(req.Name)
				resp.Info = &info
			}
		case "enable":
			if err := s.SetEnabled(req.Name, true); err != nil {
				resp = failOf(err)
			}
		case "disable":
			if err := s.SetEnabled(req.Name, false); err != nil {
				resp = failOf(err)
			}
		case "reload":
			resp.Warn = s.Reload()
		case "shutdown":
			go s.Shutdown()
		default:
			resp = ctlResp{OK: false, Error: "unknown op: " + req.Op}
		}
	}
	out, _ := json.Marshal(resp)
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write(append(out, '\n'))
}

// failOf 把错误拆成「码 + 参数」或「英文原文」两种形态。
func failOf(err error) ctlResp {
	if code, args, ok := codedOf(err); ok {
		return ctlResp{OK: false, Code: code, Args: args}
	}
	return ctlResp{OK: false, Error: err.Error()}
}

func callCtl(path string, req ctlReq) (ctlResp, error) {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return ctlResp{}, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.Write(append(mustJSON(req), '\n')); err != nil {
		return ctlResp{}, err
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	if !sc.Scan() {
		if serr := sc.Err(); serr != nil {
			return ctlResp{}, serr
		}
		return ctlResp{}, errors.New("the supervisor did not answer")
	}
	var resp ctlResp
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return ctlResp{}, err
	}
	return resp, nil
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// notRunning 把「连不上 socket」翻译成一句能照着办的事实，而不是一个 ENOENT。
func notRunning(sock string, err error) error {
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s", msg(kNotRunning, sock))
	}
	return fmt.Errorf("%s: %w", msg(kNoSuperviseForAdd), err)
}
