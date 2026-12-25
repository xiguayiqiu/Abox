package shellinit

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// BootEnvMark 是抓登录环境时打印的同步标记，之前的输出（MOTD、提示语）一概丢弃。
	BootEnvMark = "ABOX_ENV_MARK\n"
	// BootEnvCommand 让 POSIX shell 以 NUL 分隔导出整个环境。
	BootEnvCommand = "printf 'ABOX_ENV_MARK\\n'; env -0"
	// BootEnvTimeout 是抓登录环境时的超时上限。
	BootEnvTimeout = 15 * time.Second
)

// ReadPamEnv 解析 /etc/environment。PAM 的格式是简单的 KEY=VALUE，
// 允许引号但不做变量展开；这里按同样口径处理，非法行直接跳过。
func ReadPamEnv(rootfs string) []string {
	data, err := os.ReadFile(filepath.Join(rootfs, "etc/environment"))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !ok || !ValidEnvName(k) {
			continue
		}
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out = append(out, k+"="+v)
	}
	return out
}

// ParseShellEnv 从标记之后按 NUL 切分 `env -0` 的输出。
// 标记前的 MOTD/提示语一概不要；身份与终端变量也不收，由每个会话重新给。
func ParseShellEnv(out []byte) []string {
	i := bytes.Index(out, []byte(BootEnvMark))
	if i < 0 {
		return nil
	}
	env := make([]string, 0, 64)
	for _, rec := range bytes.Split(out[i+len(BootEnvMark):], []byte{0}) {
		kv := string(rec)
		k, _, ok := strings.Cut(kv, "=")
		if !ok || !ValidEnvName(k) || VolatileEnv(k) {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// ValidEnvName 判断一个环境变量名是否合法。
func ValidEnvName(k string) bool {
	if k == "" {
		return false
	}
	for _, r := range k {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// VolatileEnv 是不该从登录快照里继承的键：身份/终端由每个会话自己定，
// PWD/SHLVL/_ 取决于当时的 shell 进程。
func VolatileEnv(k string) bool {
	switch k {
	case "PWD", "OLDPWD", "SHLVL", "_", "TERM", "HOME", "USER", "LOGNAME", "SHELL":
		return true
	}
	return false
}
