package main

import (
	"os/exec"
	"strings"
)

// SettingsService 应用设置读写与二进制探测。
type SettingsService struct {
	r *runner
}

func (s *SettingsService) Get() Result {
	return okResult(s.r.settings.load())
}

func (s *SettingsService) Set(st Settings) Result {
	switch st.Theme {
	case "system", "light", "dark":
	default:
		st.Theme = "system"
	}
	switch st.Language {
	case "system", "zh", "en":
	default:
		st.Language = "system"
	}
	switch st.UiLang {
	case "zh", "en":
	default:
		st.UiLang = ""
	}
	if st.AboxPath != "" {
		if err := s.probe(st.AboxPath, st); err != nil {
			return errResult(s.r.T("settings.abox_unavailable", err))
		}
	}
	if err := s.r.settings.save(st); err != nil {
		return errResult(s.r.T("common.save_failed", err))
	}
	s.r.ResetSuCache()
	return okResult(st)
}

// DetectBinary 探测设备上可用的 abox 路径。
func (s *SettingsService) DetectBinary() Result {
	path := s.r.detect()
	if path == "" {
		return errResult(s.r.T("settings.bin_not_detected"))
	}
	return okResult(path)
}

// CheckSu 验证 su 是否可用（会触发 Root 授权弹窗），返回实际生效的路径。
func (s *SettingsService) CheckSu() Result {
	st := s.r.settings.load()
	if !st.UseSu {
		return okResult(s.r.T("settings.su_disabled"))
	}
	su, log := s.r.su(st)
	if su == "" {
		return errResult(s.r.T("settings.su_all_unavailable", log))
	}
	// 成功只报生效路径；前面失败的候选用简短名单带过，不倾倒原始 Go 报错串。
	msg := s.r.T("settings.su_ok", su)
	if skipped := failedNames(log); skipped != "" {
		msg += s.r.T("settings.su_skipped", skipped)
	}
	return okResult(msg)
}

// failedNames 从探测日志里提取失败候选的名字（逗号分隔），去掉冗长报错。
func failedNames(log string) string {
	if log == "" {
		return ""
	}
	var names []string
	for _, seg := range strings.Split(log, "; ") {
		if i := strings.Index(seg, " → "); i > 0 {
			names = append(names, strings.TrimSpace(seg[:i]))
		}
	}
	return strings.Join(names, ", ")
}

// probe 用给定设置上下文执行 `<path> version`，验证二进制可用。
func (s *SettingsService) probe(path string, st Settings) error {
	name, cmdArgs := s.r.shellCommand(st, aboxLine(path, []string{"version"}))
	cmd := exec.Command(name, cmdArgs...)
	cmd.Env = s.r.env(st)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return &probeError{msg: firstLine(string(out)), code: ee.ExitCode()}
		}
		return err
	}
	return nil
}

type probeError struct {
	msg  string
	code int
}

func (e *probeError) Error() string { return e.msg }
