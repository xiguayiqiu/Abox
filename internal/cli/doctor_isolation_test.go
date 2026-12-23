package cli

import (
	"strings"
	"testing"

	"abox/internal/daemon"
)

// 进程隔离自检项的三档说法：设备支持 / 设备支持但这条路径用不上 / 设备不支持。
//
// 「未启用」会被读成这台机器没有这个能力，所以设备支持时不能出现这个词。
func TestDoctorProcessIsolationRowWording(t *testing.T) {
	cases := []struct {
		name    string
		status  daemon.CgroupIsolationStatus
		level   string
		want    []string
		notWant []string
	}{
		{
			name: "干净起点",
			status: daemon.CgroupIsolationStatus{
				Available: true, Path: "/sys/fs/cgroup/apps",
				SeccompUserNotif: true, SeccompContinue: true, Ready: true,
			},
			level:   "ok",
			want:    []string{"cgroup（/sys/fs/cgroup/apps）", "seccomp user_notif"},
			notWant: []string{"未启用", "继承"},
		},
		{
			name: "设备支持但路径受限",
			status: daemon.CgroupIsolationStatus{
				Available: true, Path: "/sys/fs/cgroup/apps",
				SeccompUserNotif: true, SeccompContinue: true, Ready: true,
				InheritedSeccomp: true,
			},
			level:   "warn",
			want:    []string{"设备支持", "seccomp user_notif", "继承"},
			notWant: []string{"未启用"},
		},
		{
			name: "设备不支持",
			status: daemon.CgroupIsolationStatus{
				Available: true, Path: "/sys/fs/cgroup", SeccompUserNotif: true,
				ContinueProbe: "unsupported",
				Detail:        "内核不支持 CONTINUE",
			},
			level:   "warn",
			want:    []string{"退让", "内核不支持 CONTINUE"},
			notWant: []string{"设备支持", "未能确认"},
		},
		{
			// 探针被继承链打断：只能说「未能确认」，不能说设备没有这一层。
			name: "探针被打断",
			status: daemon.CgroupIsolationStatus{
				Available: true, Path: "/sys/fs/cgroup", SeccompUserNotif: true,
				ContinueProbe: "blocked",
				Detail:        "当前进程继承了外来 seccomp 过滤器链",
			},
			level:   "warn",
			want:    []string{"未能确认", "SIGSYS"},
			notWant: []string{"设备支持（"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &doctorReport{Version: "test"}
			r.addProcessIsolationRow(c.status)
			if len(r.Checks) != 1 {
				t.Fatalf("应只有一条进程隔离项: %+v", r.Checks)
			}
			it := r.Checks[0]
			if it.Level != c.level {
				t.Errorf("级别不对: %s（want %s）", it.Level, c.level)
			}
			for _, w := range c.want {
				if !strings.Contains(it.Info, w) {
					t.Errorf("文案缺 %q: %s", w, it.Info)
				}
			}
			for _, w := range c.notWant {
				if strings.Contains(it.Info, w) {
					t.Errorf("文案不该出现 %q: %s", w, it.Info)
				}
			}
		})
	}
}
