package main

import "testing"

func TestMergeEnvExtraWins(t *testing.T) {
	base := []string{"PATH=/bin", "LANG=C", "A=1"}
	extra := []string{"PATH=/opt/bin", "A=2"}
	got := mergeEnv(base, extra)
	if len(got) != 3 {
		t.Fatalf("同名键应合并成一个: %v", got)
	}
	vals := map[string]string{}
	for _, kv := range got {
		k, v, ok := cutKV(kv)
		if !ok {
			continue
		}
		vals[k] = v
	}
	if vals["PATH"] != "/opt/bin" || vals["A"] != "2" || vals["LANG"] != "C" {
		t.Fatalf("服务自定义变量应覆盖继承值: %v", got)
	}
}

func TestEnvDefaultKeepsInherited(t *testing.T) {
	env := envDefault([]string{"PATH=/custom"}, "PATH", "/bin")
	if len(env) != 1 || env[0] != "PATH=/custom" {
		t.Fatalf("已有键不该被默认值覆盖: %v", env)
	}
	env = envDefault(env, "ARUN", "1")
	if len(env) != 2 {
		t.Fatalf("缺的键应补上: %v", env)
	}
}

func cutKV(kv string) (string, string, bool) {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i], kv[i+1:], true
		}
	}
	return "", "", false
}
