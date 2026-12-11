package hub

import (
	"fmt"
	"sort"
	"sync"
)

// Registry 保存在用的模型库来源。
//
// 默认来源是「当前没指定 source 时用哪个」：内置魔塔始终排第一，用户加的社区
// 按配置顺序排在后面。配置保存时整体替换，正在跑的下载任务持旧指针继续跑完。
type Registry struct {
	mu    sync.RWMutex
	order []string
	byID  map[string]Source
	def   string
}

// NewRegistry 创建空注册表，随后用 Replace 填充。
func NewRegistry() *Registry {
	return &Registry{byID: map[string]Source{}}
}

// Replace 用一组新来源整体替换；def 为空或不存在时退回第一个。
func (r *Registry) Replace(srcs []Source, def string) {
	order := make([]string, 0, len(srcs))
	byID := make(map[string]Source, len(srcs))
	for _, s := range srcs {
		if s == nil {
			continue
		}
		id := s.ID()
		if id == "" {
			continue
		}
		if _, dup := byID[id]; dup {
			continue
		}
		order = append(order, id)
		byID[id] = s
	}
	if _, ok := byID[def]; !ok {
		def = ""
		if len(order) > 0 {
			def = order[0]
		}
	}
	r.mu.Lock()
	r.order, r.byID, r.def = order, byID, def
	r.mu.Unlock()
}

// Get 按 id 取来源；id 为空时取默认来源。
func (r *Registry) Get(id string) (Source, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if id == "" {
		id = r.def
	}
	s, ok := r.byID[id]
	if !ok {
		return nil, fmt.Errorf("%w：%s", ErrSourceNotFound, id)
	}
	return s, nil
}

// Default 返回默认来源，没有可用来源时返回 nil。
func (r *Registry) Default() Source {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byID[r.def]
}

// DefaultID 返回默认来源的 id。
func (r *Registry) DefaultID() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.def
}

// List 按配置顺序返回全部来源的描述。
func (r *Registry) List() []SourceInfo {
	r.mu.RLock()
	order := append([]string(nil), r.order...)
	def := r.def
	byID := make(map[string]Source, len(r.byID))
	for k, v := range r.byID {
		byID[k] = v
	}
	r.mu.RUnlock()

	out := make([]SourceInfo, 0, len(order))
	for _, id := range order {
		s := byID[id]
		info := describe(s)
		info.ID = id
		out = append(out, info)
	}
	// 默认来源排第一，其余保持配置顺序，界面下拉不必再排序。
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := out[i].ID == def, out[j].ID == def
		if ai != aj {
			return ai
		}
		return false
	})
	return out
}

// describe 取来源的展示信息；插件自己知道得更多，内置来源用固定描述。
func describe(s Source) SourceInfo {
	if p, ok := s.(interface{ Info() SourceInfo }); ok {
		return p.Info()
	}
	caps := []string{"search", "files", "resolve"}
	if _, ok := s.(Detailer); ok {
		caps = append(caps, "detail", "siblings", "logo")
	}
	return SourceInfo{
		ID:         s.ID(),
		Name:       s.Name(),
		Kind:       "builtin",
		Enabled:    true,
		Capable:    caps,
		Offline:    s.Offline(),
		OfflineMsg: s.OfflineMsg(),
	}
}
