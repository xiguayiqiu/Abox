// Package i18n 让 abox 二进制的用户可见文案跟随 Android 系统语言切换。
//
// abox 是独立于 App 的静态二进制，由 root shell、App 或客户机 init 直接执行，
// 拿不到 App 的 resources，因此语言靠系统属性自行探测：
// Android 在「设置 → 系统 → 语言」切换后会更新 persist.sys.locale，
// 下一次执行 abox 命令即按新语言输出，不需要重启或重装。
//
// 目前提供中文（zh）与英文（en）两版，与 App 的 values-zh / values 对应；
// 其它语言统一回退英文，探测不到时保留中文（与历史输出一致）。
package i18n

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

const (
	LangZH = "zh"
	LangEN = "en"

	// LangEnv 显式覆盖语言（zh / en / auto），便于脚本与测试。
	LangEnv = "ABOX_LANG"
	// LocaleEnv 兼容别名。
	LocaleEnv = "ABOX_LOCALE"
)

var current atomic.Int32 // 0=zh, 1=en

func init() {
	current.Store(code(LangZH))
}

// Init 按当前环境探测并设置语言；应在 CLI 入口构造命令树之前调用一次。
func Init() { Set(Detect()) }

// Set 设置当前语言（zh / en；其它值按英文处理）。
func Set(lang string) {
	if normalize(lang) == LangEN {
		current.Store(1)
	} else {
		current.Store(0)
	}
}

// Lang 返回当前语言标签（zh 或 en）。
func Lang() string {
	if current.Load() == 1 {
		return LangEN
	}
	return LangZH
}

// T 返回当前语言对应的文案。第一个参数是中文，第二个是英文。
func T(zh, en string) string {
	if current.Load() == 1 {
		return en
	}
	return zh
}

// 间接调用 fmt 的格式化函数：格式串由 T 在运行时决定，编译器无法证明它是常量，
// 但格式化动词与 %w 错误链仍由标准库原样处理。
var (
	sprintf = fmt.Sprintf
	errorf  = fmt.Errorf
)

// Sprintf 按当前语言格式化文案。
func Sprintf(zh, en string, args ...any) string {
	return sprintf(T(zh, en), args...)
}

// Errorf 按当前语言格式化错误，支持 %w。
func Errorf(zh, en string, args ...any) error {
	return errorf(T(zh, en), args...)
}

// Printf 按当前语言格式化并输出到标准输出。
func Printf(zh, en string, args ...any) (int, error) {
	return fmt.Print(Sprintf(zh, en, args...))
}

// Fprintf 按当前语言格式化并输出到 w。
func Fprintf(w io.Writer, zh, en string, args ...any) (int, error) {
	return fmt.Fprint(w, Sprintf(zh, en, args...))
}

// Detect 探测 abox 应使用的语言。
//
// 优先级：
//  1. ABOX_LANG / ABOX_LOCALE（显式覆盖；auto 表示继续自动探测）
//  2. Android 系统属性 persist.sys.locale（用户在系统设置里切换语言后立即变化）
//  3. Android 系统属性 ro.product.locale（出厂默认语言）
//  4. LANG / LC_ALL / LC_MESSAGES（PC 或命令行环境）
//  5. 中文（与历史默认一致）
func Detect() string {
	for _, key := range []string{LangEnv, LocaleEnv} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" && !strings.EqualFold(v, "auto") {
			return normalize(v)
		}
	}
	for _, prop := range []string{"persist.sys.locale", "ro.product.locale"} {
		if v := androidProp(prop); v != "" {
			return normalize(v)
		}
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return normalize(v)
		}
	}
	return LangZH
}

// androidProp 读取 Android 系统属性。getprop 在 Android 上必然存在；
// UML 客户机等没有该命令的环境会快速失败并退回后续探测。
func androidProp(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/system/bin/getprop", name)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func normalize(loc string) string {
	loc = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(loc), "_", "-"))
	if loc == "" || loc == "c" || loc == "posix" || loc == "auto" || strings.HasPrefix(loc, "zh") {
		return LangZH
	}
	return LangEN
}

func code(lang string) int32 {
	if normalize(lang) == LangEN {
		return 1
	}
	return 0
}
