package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ProfileService 保存可复用的容器启动方案（别名+来源+选项），实现"创建后一键启动"。
type ProfileService struct {
	r    *runner
	mu   sync.Mutex
	path string
	list []StartRequest
}

func (p *ProfileService) storePath() string {
	if p.path == "" {
		if sf := settingsFile(); sf != "" {
			p.path = filepath.Join(filepath.Dir(sf), "profiles.json")
		} else {
			p.path = filepath.Join(os.TempDir(), "aboxapp-profiles.json")
		}
	}
	return p.path
}

func (p *ProfileService) loadLocked() []StartRequest {
	if p.list == nil {
		p.list = []StartRequest{}
		if b, err := os.ReadFile(p.storePath()); err == nil {
			var l []StartRequest
			if json.Unmarshal(b, &l) == nil {
				p.list = l
			}
		}
	}
	return p.list
}

func (p *ProfileService) load() []StartRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loadLocked()
}

func (p *ProfileService) save() error {
	b, _ := json.MarshalIndent(p.list, "", "  ")
	if err := os.MkdirAll(filepath.Dir(p.storePath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p.storePath(), b, 0o644)
}

// List 返回所有已保存方案。
func (p *ProfileService) List() Result {
	return okResult(p.load())
}

// Save 新增或按别名更新一个方案。
func (p *ProfileService) Save(req StartRequest) Result {
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Source) == "" {
		return errResult(p.r.T("profile.name_source_required"))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loadLocked()
	found := false
	for i := range p.list {
		if p.list[i].Name == req.Name {
			p.list[i] = req
			found = true
			break
		}
	}
	if !found {
		p.list = append(p.list, req)
	}
	if err := p.save(); err != nil {
		return errResult(p.r.T("common.save_failed", err))
	}
	return okResult(p.list)
}

// Delete 按别名删除方案。
func (p *ProfileService) Delete(name string) Result {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loadLocked()
	out := p.list[:0]
	removed := false
	for _, it := range p.list {
		if it.Name == name {
			removed = true
			continue
		}
		out = append(out, it)
	}
	p.list = out
	if !removed {
		return errResult(p.r.T("profile.not_found"))
	}
	if err := p.save(); err != nil {
		return errResult(p.r.T("profile.delete_failed", err))
	}
	return okResult(p.list)
}

// Start 按方案别名一键启动。
func (p *ProfileService) Start(name string) Result {
	var req *StartRequest
	for _, it := range p.load() {
		if it.Name == name {
			r := it
			req = &r
			break
		}
	}
	if req == nil {
		return errResult(p.r.T("profile.missing_profile", name))
	}
	abox := &AboxService{r: p.r}
	return abox.Start(*req)
}

func (p *ProfileService) ServiceName() string { return "ProfileService" }
