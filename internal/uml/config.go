//go:build linux

package uml

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"abox/internal/inst"
)

// GuestConfigPath 是宿主在启动内核前写进 rootfs 的客户机配置。
// 客户机根目录是 hostfs 挂上来的 rootfs，读不到宿主状态目录里的 meta.json，
// 所以实例元数据中与客户机会话/自启相关的字段经这份文件带进去。
const GuestConfigPath = "/etc/abox/uml.conf"

// GuestConfig 是写进 GuestConfigPath 的内容。
type GuestConfig struct {
	// Hostname 是客户机 UTS 主机名；UML 客户机默认主机名是 "(none)"，
	// shell 提示符就没有主机名，启动时按实例别名设置。
	Hostname string `json:"hostname,omitempty"`
	// Shell 是实例元数据里的交互 shell（--shell）。
	Shell string `json:"shell,omitempty"`
	// User 是实例默认用户（-u）。
	User string `json:"user,omitempty"`
	// Init / NoInit / NativeInit 决定客户机里的自启行为。
	Init       []string `json:"init,omitempty"`
	NoInit     bool     `json:"no_init,omitempty"`
	NativeInit bool     `json:"native_init,omitempty"`
	// Net 是网络模式（shared / none）；shared 时客户机取得独立网卡并经宿主 NAT 上网。
	Net string `json:"net,omitempty"`
	// DNS 是宿主侧发现的上游 DNS，写入客户机 /etc/resolv.conf。
	DNS []string `json:"dns,omitempty"`
	// Ports 是宿主需要转发进客户机的端口（-fd）。
	Ports []int `json:"ports,omitempty"`
}

func configFromMeta(m *inst.Meta) GuestConfig {
	return GuestConfig{
		Hostname:   SanitizeHostname(m.Name),
		Shell:      m.Shell,
		User:       m.User,
		Init:       m.Init,
		NoInit:     m.NoInit,
		NativeInit: m.NativeInit,
		Net:        m.Net,
		DNS:        m.DNS,
		Ports:      m.Ports,
	}
}

// SanitizeHostname 把实例别名规整成合法的主机名（RFC 1123）：
// 只保留字母数字与连字符、去掉首尾连字符、限长 63、空串退回 "abox"。
func SanitizeHostname(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteByte('-')
		}
		if b.Len() >= 63 {
			break
		}
	}
	s := strings.Trim(b.String(), "-.")
	if s == "" {
		return "abox"
	}
	return s
}

func writeGuestConfig(rootfs string, cfg GuestConfig) error {
	target := filepath.Join(rootfs, GuestConfigPath)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(target, b, 0o644)
}

func loadGuestConfig() GuestConfig {
	b, err := os.ReadFile(GuestConfigPath)
	if err != nil {
		return GuestConfig{}
	}
	var cfg GuestConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return GuestConfig{}
	}
	return cfg
}
