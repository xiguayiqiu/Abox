package environ

import (
	"reflect"
	"testing"
)

func TestFromKeepsPriorityAndWhitelist(t *testing.T) {
	env := []string{
		"PATH=/bin",
		"LANG=zh_CN.UTF-8",
		"LC_ALL=en_US.UTF-8",
		"TERM=xterm",
		"LANGUAGE=en",
		"TMPDIR=/data/local/tmp",
	}
	got := From(env)
	// 顺序就是优先级：调用方拿它去覆盖基础环境，排前面的赢
	want := []string{"LC_ALL=en_US.UTF-8", "LANGUAGE=en", "LANG=zh_CN.UTF-8"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("From() = %v，期望 %v", got, want)
	}
	for _, kv := range got {
		for _, bad := range []string{"PATH", "TERM", "TMPDIR"} {
			if len(kv) > len(bad) && kv[:len(bad)] == bad {
				t.Errorf("整份环境透传了：%s", kv)
			}
		}
	}
}

func TestFromSkipsEmptyAndDedups(t *testing.T) {
	if got := From([]string{"LANG=", "LC_ALL="}); got != nil {
		t.Errorf("空值不该被当成设置过：%v", got)
	}
	// 同一个变量出现两次取第一个：os.Environ() 里重复项的语义就是「先出现的生效」
	got := From([]string{"LANG=en_US.UTF-8", "LANG=zh_CN.UTF-8"})
	if len(got) != 1 || got[0] != "LANG=en_US.UTF-8" {
		t.Errorf("重复项没去重：%v", got)
	}
	if got := From([]string{"ARUN_LANG=en"}); len(got) != 1 {
		t.Errorf("ARUN_LANG 该在白名单里：%v", got)
	}
}

// Pick 必须能读到真实进程环境：容器里的语言全靠它，测试里用 t.Setenv 钉住这条链路。
func TestPickReadsProcessEnv(t *testing.T) {
	t.Setenv("LC_ALL", "en_US.UTF-8")
	t.Setenv("LANG", "")
	got := Pick()
	if len(got) != 1 || got[0] != "LC_ALL=en_US.UTF-8" {
		t.Errorf("Pick() = %v", got)
	}
}
