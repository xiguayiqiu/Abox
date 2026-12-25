//go:build linux

package uml

import (
	"abox/internal/i18n"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"sync"
	"time"

	"abox/internal/inst"

	"golang.org/x/sys/unix"
)

// UML 客户机网络参数。采用与 slirp 一致的私有网段，宿主侧跑一个纯用户态
// 以太网/NAT 桥：所有对 Android 网络的访问都从宿主（App/root）自己的 socket 出去，
// 因此不受 Android eBPF 对非应用 socket 的丢包限制，也不依赖 TAP/iptables。
const (
	GuestMACStr   = "52:54:00:12:34:56"
	GatewayMACStr = "52:54:00:12:34:55"
	GuestIPStr    = "10.0.2.15"
	GatewayIPStr  = "10.0.2.2"
	GuestMTU      = 1400
	guestTCPChunk = 1300 // 留出以太网+IP+TCP 头，单帧不超过 MTU

	ethTypeIPv4 = 0x0800
	ethTypeARP  = 0x0806
	ipProtoICMP = 1
	ipProtoTCP  = 6
	ipProtoUDP  = 17

	tcpFin = 0x01
	tcpSyn = 0x02
	tcpRst = 0x04
	tcpPsh = 0x08
	tcpAck = 0x10

	natIdleTimeout = 2 * time.Minute
)

var (
	guestMAC   = mustMAC(GuestMACStr)
	gatewayMAC = mustMAC(GatewayMACStr)
	guestIP    = mustIP(GuestIPStr)
	gatewayIP  = mustIP(GatewayIPStr)
)

func mustMAC(s string) [6]byte {
	b, err := net.ParseMAC(s)
	if err != nil || len(b) != 6 {
		panic("bad MAC " + s)
	}
	var out [6]byte
	copy(out[:], b)
	return out
}

func mustIP(s string) [4]byte {
	ip := net.ParseIP(s).To4()
	if ip == nil {
		panic("bad IP " + s)
	}
	var out [4]byte
	copy(out[:], ip)
	return out
}

// createGuestNetFD 创建宿主与客户机之间的一条数据报 socketpair，
// 每端一次读/写恰好是一个完整以太网帧，交给 UML 的 vec0:transport=fd 使用。
// 返回宿主端文件与要传给 exec.Cmd.ExtraFiles 的客户机端文件（fd 3）。
func createGuestNetFD() (host, guest *os.File, err error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
	if err != nil {
		return nil, nil, i18n.Errorf("创建 UML 网络通道失败: %w", "failed to create UML network channel: %w", err)
	}
	unix.CloseOnExec(fds[0])
	host = os.NewFile(uintptr(fds[0]), "abox-uml-net-host")
	guest = os.NewFile(uintptr(fds[1]), "abox-uml-net-guest")
	return host, guest, nil
}

type tcpKey struct {
	sip, dip     [4]byte
	sport, dport uint16
}

type udpKey = tcpKey

type tcpSession struct {
	b           *natBridge
	host        net.Conn
	guestPort   uint16 // 客户机侧端口
	peerIP      [4]byte
	peerPort    uint16 // 客户机看到的对端端口（出向=远端端口，入向=映射端口）
	ourISN      uint32
	ourSeq      uint32 // 下一条发给客户机的 TCP seq
	guestISN    uint32
	guestSeq    uint32 // 下一条 ACK 给客户机的号码（客户机 seq + 已收字节）
	established bool
	closed      bool
	ready       chan struct{}
	readyOnce   sync.Once
	last        time.Time
	mu          sync.Mutex
}

func (s *tcpSession) signalReady() { s.readyOnce.Do(func() { close(s.ready) }) }

type udpSession struct {
	b      *natBridge
	conn   net.Conn     // 出向是已连接的 UDP socket；入向为 nil
	udpLn  *net.UDPConn // 入向时宿主监听 socket
	addr   *net.UDPAddr // 入向时远端客户端地址
	mapped uint16       // 入向时客户机看到的源端口
	last   time.Time
}

type natBridge struct {
	dev      *os.File
	forwards []inst.PortForward
	stop     chan struct{}
	once     sync.Once
	wg       sync.WaitGroup

	writeMu sync.Mutex
	mu      sync.Mutex
	tcp     map[tcpKey]*tcpSession
	udp     map[udpKey]*udpSession
	inbound []io.Closer
	nextMap uint16
}

func newNatBridge(dev *os.File, forwards []inst.PortForward) *natBridge {
	return &natBridge{
		dev:      dev,
		forwards: append([]inst.PortForward(nil), forwards...),
		stop:     make(chan struct{}),
		tcp:      make(map[tcpKey]*tcpSession),
		udp:      make(map[udpKey]*udpSession),
		nextMap:  20000,
	}
}

func (b *natBridge) close() {
	b.once.Do(func() {
		close(b.stop)
		_ = b.dev.Close()
	})
	b.mu.Lock()
	for _, s := range b.tcp {
		s.mu.Lock()
		if s.host != nil {
			_ = s.host.Close()
		}
		s.mu.Unlock()
	}
	for _, s := range b.udp {
		if s.conn != nil {
			_ = s.conn.Close()
		}
	}
	for _, l := range b.inbound {
		_ = l.Close()
	}
	b.mu.Unlock()
	b.wg.Wait()
}

func (b *natBridge) start() error {
	// 同步监听：端口被占用时立即返回明确错误，绝不静默少一个映射。
	// 每条映射监听宿主的 Host 端口，把连接转发进客户机的 Guest 端口。
	for _, f := range b.forwards {
		addr := fmt.Sprintf("0.0.0.0:%d", f.Host)
		tcpLn, err := net.Listen("tcp4", addr)
		if err != nil {
			b.close()
			return i18n.Errorf("宿主端口 %d 已被占用，无法映射进 UML 容器端口 %d：%w", "host port %d is already in use, cannot map to UML container port %d: %w", f.Host, f.Guest, err)
		}
		b.mu.Lock()
		b.inbound = append(b.inbound, tcpLn)
		b.mu.Unlock()
		b.wg.Add(1)
		go func(host, guest int, ln net.Listener) {
			defer b.wg.Done()
			b.acceptTCP(host, guest, ln)
		}(f.Host, f.Guest, tcpLn)

		udpLn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: f.Host})
		if err != nil {
			b.close()
			return i18n.Errorf("宿主 UDP 端口 %d 已被占用，无法映射进 UML 容器端口 %d：%w", "host UDP port %d is already in use, cannot map to UML container port %d: %w", f.Host, f.Guest, err)
		}
		b.mu.Lock()
		b.inbound = append(b.inbound, udpLn)
		b.mu.Unlock()
		b.wg.Add(1)
		go func(host, guest int, ln *net.UDPConn) {
			defer b.wg.Done()
			b.readInboundUDP(host, guest, ln)
		}(f.Host, f.Guest, udpLn)
	}
	b.wg.Add(1)
	go func() { defer b.wg.Done(); b.readLoop() }()
	b.wg.Add(1)
	go func() { defer b.wg.Done(); b.cleanupLoop() }()
	return nil
}

func (b *natBridge) send(frame []byte) {
	b.writeMu.Lock()
	_, _ = b.dev.Write(frame)
	b.writeMu.Unlock()
}

func (b *natBridge) readLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := b.dev.Read(buf)
		if err != nil {
			return
		}
		if n > 0 {
			b.handleFrame(buf[:n])
		}
	}
}

func (b *natBridge) cleanupLoop() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-t.C:
			now := time.Now()
			b.mu.Lock()
			for k, s := range b.tcp {
				s.mu.Lock()
				idle := now.Sub(s.last) > natIdleTimeout
				s.mu.Unlock()
				if idle {
					_ = s.host.Close()
					delete(b.tcp, k)
				}
			}
			for k, s := range b.udp {
				if now.Sub(s.last) > natIdleTimeout {
					if s.conn != nil {
						_ = s.conn.Close()
					}
					delete(b.udp, k)
				}
			}
			b.mu.Unlock()
		}
	}
}

func (b *natBridge) handleFrame(frame []byte) {
	if len(frame) < 14 {
		return
	}
	ethertype := binary.BigEndian.Uint16(frame[12:14])
	payload := frame[14:]
	switch ethertype {
	case ethTypeARP:
		b.handleARP(payload)
	case ethTypeIPv4:
		b.handleIPv4(payload)
	}
}

func (b *natBridge) handleARP(p []byte) {
	if len(p) < 28 {
		return
	}
	if binary.BigEndian.Uint16(p[0:2]) != 1 || binary.BigEndian.Uint16(p[2:4]) != ethTypeIPv4 ||
		p[4] != 6 || p[5] != 4 || binary.BigEndian.Uint16(p[6:8]) != 1 {
		return
	}
	var spa, tpa [4]byte
	copy(spa[:], p[14:18])
	copy(tpa[:], p[24:28])
	if tpa != gatewayIP {
		return // 只代答网关地址，不代理其它主机
	}
	frame := make([]byte, 14+28)
	copy(frame[0:6], p[8:14]) // 以太网目的 = 请求方 MAC
	copy(frame[6:12], gatewayMAC[:])
	binary.BigEndian.PutUint16(frame[12:14], ethTypeARP)
	arp := frame[14:]
	binary.BigEndian.PutUint16(arp[0:2], 1)
	binary.BigEndian.PutUint16(arp[2:4], ethTypeIPv4)
	arp[4], arp[5] = 6, 4
	binary.BigEndian.PutUint16(arp[6:8], 2) // reply
	copy(arp[8:14], gatewayMAC[:])
	copy(arp[14:18], gatewayIP[:])
	copy(arp[18:24], p[8:14])
	copy(arp[24:28], spa[:])
	b.send(frame)
}

func (b *natBridge) handleIPv4(p []byte) {
	if len(p) < 20 {
		return
	}
	ihl := int(p[0]&0x0f) * 4
	if ihl < 20 || len(p) < ihl {
		return
	}
	total := int(binary.BigEndian.Uint16(p[2:4]))
	if total < ihl || total > len(p) {
		total = len(p)
	}
	// 分片包不处理（客户机 MTU 已设成 1400，正常 TCP/UDP 不会产生分片）。
	if binary.BigEndian.Uint16(p[6:8])&0x1fff != 0 {
		return
	}
	var src, dst [4]byte
	copy(src[:], p[12:16])
	copy(dst[:], p[16:20])
	body := p[ihl:total]
	switch p[9] {
	case ipProtoTCP:
		b.handleTCP(src, dst, body)
	case ipProtoUDP:
		b.handleUDP(src, dst, body)
	case ipProtoICMP:
		b.handleICMP(src, dst, body)
	}
}

func (b *natBridge) handleICMP(src, dst [4]byte, p []byte) {
	if len(p) < 8 || p[0] != 8 || p[1] != 0 {
		return // 只回显 echo request
	}
	body := make([]byte, len(p))
	copy(body, p)
	body[0] = 0 // echo reply
	binary.BigEndian.PutUint16(body[2:4], 0)
	binary.BigEndian.PutUint16(body[2:4], checksum(body))
	b.send(buildIPv4Frame(gatewayMAC, guestMAC, dst, src, ipProtoICMP, body))
}

func (b *natBridge) handleTCP(src, dst [4]byte, p []byte) {
	if len(p) < 20 {
		return
	}
	sport := binary.BigEndian.Uint16(p[0:2])
	dport := binary.BigEndian.Uint16(p[2:4])
	seq := binary.BigEndian.Uint32(p[4:8])
	ack := binary.BigEndian.Uint32(p[8:12])
	flags := binary.BigEndian.Uint16(p[12:14]) & 0x1ff
	doff := int(p[12]>>4) * 4
	if doff < 20 || len(p) < doff {
		return
	}
	data := p[doff:]
	k := tcpKey{sip: src, sport: sport, dip: dst, dport: dport}

	b.mu.Lock()
	s := b.tcp[k]
	if s == nil && flags&tcpSyn != 0 && flags&tcpAck == 0 && dst != gatewayIP {
		// 出向新连接：用宿主自己的 socket 连到真实目标。
		dial := net.Dialer{Timeout: 12 * time.Second}
		conn, err := dial.Dial("tcp4", net.IP(dst[:]).String()+":"+fmt.Sprint(dport))
		if err != nil {
			b.mu.Unlock()
			b.send(buildTCPFrame(guestIP, src, dport, sport, 0, seq+1, tcpRst|tcpAck, nil))
			return
		}
		s = &tcpSession{
			b: b, host: conn, guestPort: sport, peerIP: dst, peerPort: dport,
			ourISN: rand.Uint32(), guestISN: seq, last: time.Now(),
			ready: make(chan struct{}),
		}
		s.ourSeq = s.ourISN + 1
		s.guestSeq = seq + 1
		b.tcp[k] = s
		b.mu.Unlock()
		// 先发 SYN-ACK（seq=ourISN），再放行 hostToGuest 从 ourISN+1 开始推数据。
		b.send(buildTCPFrame(dst, src, dport, sport, s.ourISN, s.guestSeq, tcpSyn|tcpAck, nil))
		s.signalReady()
		b.wg.Add(1)
		go func() { defer b.wg.Done(); s.hostToGuest(k) }()
		return
	}
	b.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.last = time.Now()
	switch {
	case flags&tcpRst != 0:
		s.closed = true
		_ = s.host.Close()
		delete(b.tcp, k)
		s.mu.Unlock()
		return
	case flags&tcpSyn != 0 && flags&tcpAck == 0:
		// 入向映射连接在 listenForward 里已发出 SYN，不应再走到这里。
		s.mu.Unlock()
		return
	case flags&tcpSyn != 0 && flags&tcpAck != 0 && !s.established:
		// 回应入向 SYN：完成三次握手，发 ACK。
		// guestSeq 是发给客户机的 ACK 号，应为客户机 SYN 的 seq+1，而不是客户机回的 ack。
		s.guestISN = seq
		s.guestSeq = seq + 1
		s.established = true
		s.signalReady()
		s.mu.Unlock()
		b.send(buildTCPFrame(gatewayIP, guestIP, s.peerPort, s.guestPort,
			s.ourSeq, s.guestSeq, tcpAck, nil))
		return
	case flags&tcpAck != 0 && !s.established:
		s.established = true
		s.signalReady()
	}
	if len(data) > 0 {
		_, err := s.host.Write(data)
		if err != nil {
			s.closed = true
			_ = s.host.Close()
			delete(b.tcp, k)
			s.mu.Unlock()
			return
		}
		s.guestSeq = seq + uint32(len(data))
		// 数据已交给真实 socket，回一个 ACK；若对端有响应，hostToGuest 会继续推数据。
		b.send(buildTCPFrame(s.peerIP, guestIP, s.peerPort, s.guestPort,
			s.ourSeq, s.guestSeq, tcpAck, nil))
	}
	if flags&tcpFin != 0 {
		s.guestSeq++
		s.closed = true
		_ = s.host.Close()
		delete(b.tcp, k)
		b.send(buildTCPFrame(s.peerIP, guestIP, s.peerPort, s.guestPort,
			s.ourSeq, s.guestSeq, tcpFin|tcpAck, nil))
		s.ourSeq++
	}
	_ = ack
	s.mu.Unlock()
}

func (s *tcpSession) hostToGuest(k tcpKey) {
	select {
	case <-s.ready:
	case <-s.b.stop:
		return
	}
	buf := make([]byte, guestTCPChunk)
	for {
		n, err := s.host.Read(buf)
		if n > 0 {
			s.mu.Lock()
			if !s.closed {
				seq := s.ourSeq
				ack := s.guestSeq
				s.ourSeq += uint32(n)
				s.last = time.Now()
				s.mu.Unlock()
				b := s.b
				b.send(buildTCPFrame(s.peerIP, guestIP, s.peerPort, s.guestPort,
					seq, ack, tcpPsh|tcpAck, buf[:n]))
			} else {
				s.mu.Unlock()
			}
		}
		if err != nil {
			s.mu.Lock()
			if !s.closed {
				seq := s.ourSeq
				ack := s.guestSeq
				s.ourSeq++
				s.closed = true
				s.mu.Unlock()
				s.b.send(buildTCPFrame(s.peerIP, guestIP, s.peerPort, s.guestPort,
					seq, ack, tcpFin|tcpAck, nil))
			} else {
				s.mu.Unlock()
			}
			_ = s.host.Close()
			return
		}
	}
}

func (b *natBridge) handleUDP(src, dst [4]byte, p []byte) {
	if len(p) < 8 {
		return
	}
	sport := binary.BigEndian.Uint16(p[0:2])
	dport := binary.BigEndian.Uint16(p[2:4])
	length := int(binary.BigEndian.Uint16(p[4:6]))
	if length < 8 || length > len(p) {
		length = len(p)
	}
	data := p[8:length]
	k := udpKey{sip: src, sport: sport, dip: dst, dport: dport}

	b.mu.Lock()
	s := b.udp[k]
	if s == nil && dst != gatewayIP {
		conn, err := net.Dial("udp4", net.IP(dst[:]).String()+":"+fmt.Sprint(dport))
		if err != nil {
			b.mu.Unlock()
			return
		}
		s = &udpSession{b: b, conn: conn, last: time.Now()}
		b.udp[k] = s
		b.wg.Add(1)
		go func() { defer b.wg.Done(); s.outboundLoop(k) }()
	}
	if s != nil {
		s.last = time.Now()
	}
	b.mu.Unlock()
	if s == nil {
		return
	}
	if s.conn != nil {
		_, _ = s.conn.Write(data)
		return
	}
	// 入向映射：客户机发往网关的映射端口，回给真实客户端。
	if s.udpLn != nil && s.addr != nil {
		_, _ = s.udpLn.WriteToUDP(data, s.addr)
	}
}

func (s *udpSession) outboundLoop(k udpKey) {
	buf := make([]byte, 4096)
	for {
		n, err := s.conn.Read(buf)
		if n > 0 {
			s.last = time.Now()
			s.b.send(buildUDPFrame(k.dip, guestIP, k.dport, k.sport, buf[:n]))
		}
		if err != nil {
			_ = s.conn.Close()
			return
		}
	}
}

func (b *natBridge) allocMappedPort() uint16 {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := 0; i < 40000; i++ {
		p := b.nextMap
		b.nextMap++
		if b.nextMap > 60000 {
			b.nextMap = 20000
		}
		used := false
		for k := range b.tcp {
			if k.dip == gatewayIP && k.dport == p {
				used = true
				break
			}
		}
		if !used {
			for k := range b.udp {
				if k.dip == gatewayIP && k.dport == p {
					used = true
					break
				}
			}
		}
		if !used {
			return p
		}
	}
	return 0
}

// acceptTCP 接收宿主 Host 端口上的外部连接，转发进客户机 Guest 端口。
func (b *natBridge) acceptTCP(host, guest int, ln net.Listener) {
	_ = host // 监听地址已绑定 Host 端口，这里只需把流量送到 Guest 端口
	for {
		client, err := ln.Accept()
		if err != nil {
			return
		}
		mapped := b.allocMappedPort()
		if mapped == 0 {
			_ = client.Close()
			continue
		}
		k := tcpKey{sip: guestIP, sport: uint16(guest), dip: gatewayIP, dport: mapped}
		s := &tcpSession{
			b: b, host: client, guestPort: uint16(guest), peerIP: gatewayIP, peerPort: mapped,
			ourISN: rand.Uint32(), last: time.Now(), ready: make(chan struct{}),
		}
		s.ourSeq = s.ourISN + 1
		b.mu.Lock()
		b.tcp[k] = s
		b.mu.Unlock()
		// 主动发 SYN 给客户机，让客户机把连接当作来自网关 mapped 端口。
		b.send(buildTCPFrame(gatewayIP, guestIP, mapped, uint16(guest), s.ourISN, 0, tcpSyn, nil))
		b.wg.Add(1)
		go func() { defer b.wg.Done(); s.hostToGuest(k) }()
	}
}

func (b *natBridge) readInboundUDP(host, guest int, ln *net.UDPConn) {
	_ = host
	buf := make([]byte, 4096)
	for {
		n, client, err := ln.ReadFromUDP(buf)
		if err != nil {
			return
		}
		mapped := b.allocMappedPort()
		if mapped == 0 {
			continue
		}
		k := udpKey{sip: guestIP, sport: uint16(guest), dip: gatewayIP, dport: mapped}
		s := &udpSession{b: b, udpLn: ln, addr: client, mapped: mapped, last: time.Now()}
		b.mu.Lock()
		b.udp[k] = s
		b.mu.Unlock()
		b.send(buildUDPFrame(gatewayIP, guestIP, mapped, uint16(guest), buf[:n]))
	}
}

// ---- 以太网/IP/TCP/UDP 帧构造 ----

func checksum(data []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(data[i : i+2]))
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func transportChecksum(src, dst [4]byte, proto byte, seg []byte) uint16 {
	buf := make([]byte, 12+len(seg)+(len(seg)%2))
	copy(buf[0:4], src[:])
	copy(buf[4:8], dst[:])
	buf[8] = 0
	buf[9] = proto
	binary.BigEndian.PutUint16(buf[10:12], uint16(len(seg)))
	copy(buf[12:], seg)
	return checksum(buf)
}

func buildIPv4Frame(srcMAC, dstMAC [6]byte, src, dst [4]byte, proto byte, body []byte) []byte {
	frame := make([]byte, 14+20+len(body))
	copy(frame[0:6], dstMAC[:])
	copy(frame[6:12], srcMAC[:])
	binary.BigEndian.PutUint16(frame[12:14], ethTypeIPv4)
	ip := frame[14:]
	ip[0] = 0x45
	ip[1] = 0
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+len(body)))
	binary.BigEndian.PutUint16(ip[4:6], 0)
	binary.BigEndian.PutUint16(ip[6:8], 0x4000) // DF
	ip[8] = 64
	ip[9] = proto
	copy(ip[12:16], src[:])
	copy(ip[16:20], dst[:])
	binary.BigEndian.PutUint16(ip[10:12], checksum(ip[:20]))
	copy(ip[20:], body)
	return frame
}

func buildTCPFrame(src, dst [4]byte, sport, dport uint16, seq, ack uint32, flags uint16, data []byte) []byte {
	seg := make([]byte, 20+len(data))
	binary.BigEndian.PutUint16(seg[0:2], sport)
	binary.BigEndian.PutUint16(seg[2:4], dport)
	binary.BigEndian.PutUint32(seg[4:8], seq)
	binary.BigEndian.PutUint32(seg[8:12], ack)
	binary.BigEndian.PutUint16(seg[12:14], (5<<12)|flags)
	binary.BigEndian.PutUint16(seg[14:16], 65535)
	copy(seg[20:], data)
	binary.BigEndian.PutUint16(seg[16:18], transportChecksum(src, dst, ipProtoTCP, seg))
	return buildIPv4Frame(gatewayMAC, guestMAC, src, dst, ipProtoTCP, seg)
}

func buildUDPFrame(src, dst [4]byte, sport, dport uint16, data []byte) []byte {
	seg := make([]byte, 8+len(data))
	binary.BigEndian.PutUint16(seg[0:2], sport)
	binary.BigEndian.PutUint16(seg[2:4], dport)
	binary.BigEndian.PutUint16(seg[4:6], uint16(len(seg)))
	copy(seg[8:], data)
	binary.BigEndian.PutUint16(seg[6:8], transportChecksum(src, dst, ipProtoUDP, seg))
	return buildIPv4Frame(gatewayMAC, guestMAC, src, dst, ipProtoUDP, seg)
}
