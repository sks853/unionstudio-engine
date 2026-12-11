package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"unionstudio-engine/internal/config"
	"unionstudio-engine/internal/hub"
	"unionstudio-engine/internal/pathutil"
)

// 模型社区插件：装一个 zip、按包里的清单渲染参数、每个插件在仓库页占一块面板。
//
// 平台在这里只做四件事：解压、记配置、起进程、把清单里的配置项交给用户填。
// 它不认识魔塔，也不认识 Hugging Face——那些知识属于插件包。

// pluginView 是设置页插件卡片要的一份数据。
type pluginView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	// Kind / Container 来自清单：容器只声明页面，来源声明自己挂在哪个容器下。
	Kind       string `json:"kind"`
	Container  string `json:"container"`
	Dir        string `json:"dir"`
	Entry      string `json:"entry"`
	TimeoutSec int    `json:"timeout_sec"`
	Disabled   bool   `json:"disabled"`
	// Packaged 为 false 表示这是老写法的命令式配置，没有清单也就没有参数面板。
	Packaged bool              `json:"packaged"`
	Loaded   bool              `json:"loaded"`
	Error    string            `json:"error"`
	Fields   []hub.Field       `json:"fields"`
	Config   map[string]string `json:"config"`
}

// pluginsRoot 是插件包解压后的根目录，与 config.json 同级。
func (s *Server) pluginsRoot() string {
	return filepath.Join(filepath.Dir(s.cfgPath), "plugins")
}

// pluginDir 返回某个条目对应的包目录绝对路径；命令式条目返回空。
func (s *Server) pluginDir(p config.HubPlugin) string {
	return packDir(p, filepath.Dir(s.cfgPath))
}

// handlePluginsList 列出全部插件：清单里的元信息 + 当前加载状态 + 参数定义。
func (s *Server) handlePluginsList(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	live := map[string]hub.SourceInfo{}
	for _, it := range s.hubs.List() {
		live[it.ID] = it
	}
	// 容器不在来源里（它没有进程），加载状态单独取一份。
	containers := map[string]hub.ContainerInfo{}
	for _, c := range s.hubs.Containers() {
		containers[c.ID] = c
	}

	out := make([]pluginView, 0, len(cfg.HubPlugins))
	for _, p := range cfg.HubPlugins {
		v := pluginView{
			ID:         p.ID,
			Name:       p.Name,
			Kind:       p.Kind,
			TimeoutSec: p.TimeoutSec,
			Disabled:   p.Disabled,
			Dir:        p.Dir,
			Entry:      p.Entry,
			Config:     map[string]string{},
		}
		if dir := s.pluginDir(p); dir != "" {
			if m, err := hub.ReadManifest(dir); err == nil {
				v.Packaged = true
				v.Version = m.Version
				v.Description = m.Description
				v.Fields = m.Fields
				v.Kind = m.Kind
				v.Container = m.Container
				if v.Name == "" {
					v.Name = m.Name
				}
			}
		}
		for k, val := range p.Config {
			if isSecretField(k) && val != "" {
				v.Config[k] = maskSecret(val)
				continue
			}
			v.Config[k] = val
		}
		if it, ok := live[p.ID]; ok {
			v.Loaded = it.Enabled
			v.Error = it.Error
		} else if c, ok := containers[p.ID]; ok {
			v.Loaded = c.Loaded
			v.Error = c.Error
		} else if p.Disabled {
			v.Error = ""
		}
		if v.Name == "" {
			v.Name = p.ID
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": out, "root": s.pluginsRoot()})
}

// handlePluginInstall 接收一个或多个 .zip 插件包。
//
// 一次上传多个包就一次装完：任何一个包有问题只影响它自己，其余的照装，
// 前端按 name 把失败原因显示在对应文件上。
func (s *Server) handlePluginInstall(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 600<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请以 multipart/form-data 上传插件包")
		return
	}
	root := s.pluginsRoot()
	upDir := filepath.Join(root, ".upload")
	if err := os.MkdirAll(upDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "无法创建上传目录："+err.Error())
		return
	}
	defer os.RemoveAll(upDir)

	type packed struct {
		name string
		m    hub.Manifest
		dir  string
	}
	var done []packed
	var failed []map[string]string

	n := 0
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取上传内容失败")
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		n++
		name := filepath.Base(part.FileName())
		zipPath := filepath.Join(upDir, "pack.zip")
		f, err := os.Create(zipPath)
		if err != nil {
			part.Close()
			failed = append(failed, map[string]string{"name": name, "error": "无法写入临时文件"})
			continue
		}
		_, cpErr := io.Copy(f, io.LimitReader(part, 512<<20))
		f.Close()
		part.Close()
		if cpErr != nil {
			failed = append(failed, map[string]string{"name": name, "error": "上传中断"})
			continue
		}
		m, dir, err := hub.InstallZip(zipPath, root)
		_ = os.Remove(zipPath)
		if err != nil {
			failed = append(failed, map[string]string{"name": name, "error": err.Error()})
			continue
		}
		done = append(done, packed{name: name, m: m, dir: dir})
	}
	if n == 0 {
		writeErr(w, http.StatusBadRequest, "没有收到插件包")
		return
	}

	if len(done) > 0 {
		s.mu.Lock()
		cfg := s.cfg
		s.mu.Unlock()
		for _, d := range done {
			rel, err := filepath.Rel(filepath.Dir(s.cfgPath), d.dir)
			if err != nil {
				rel = d.dir
			}
			rel = filepath.ToSlash(rel)
			replaced := false
			for i := range cfg.HubPlugins {
				if cfg.HubPlugins[i].ID != d.m.ID {
					continue
				}
				// 升级保留用户填过的配置与停用状态：换个版本不该把令牌弄丢。
				cfg.HubPlugins[i].Dir = rel
				cfg.HubPlugins[i].Kind = d.m.Kind
				cfg.HubPlugins[i].Entry = d.m.Entry
				cfg.HubPlugins[i].Command = ""
				cfg.HubPlugins[i].Name = d.m.Name
				cfg.HubPlugins[i].TimeoutSec = d.m.TimeoutSec
				if cfg.HubPlugins[i].Config == nil {
					cfg.HubPlugins[i].Config = map[string]string{}
				}
				replaced = true
				break
			}
			if !replaced {
				cfg.HubPlugins = append(cfg.HubPlugins, config.HubPlugin{
					ID:         d.m.ID,
					Name:       d.m.Name,
					Kind:       d.m.Kind,
					Dir:        rel,
					Entry:      d.m.Entry,
					TimeoutSec: d.m.TimeoutSec,
					Config:     map[string]string{},
				})
			}
		}
		// 默认来源只能是来源，不能是容器：容器没有检索能力，指到它等于没有默认来源。
		if cfg.HubDefault == "" {
			for _, d := range done {
				if d.m.Kind == hub.KindRepoSource {
					cfg.HubDefault = d.m.ID
					break
				}
			}
			if cfg.HubDefault == "" && len(cfg.HubPlugins) > 0 {
				cfg.HubDefault = cfg.HubPlugins[0].ID
			}
		}
		if _, err := s.applyConfig(cfg); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	installed := make([]map[string]string, 0, len(done))
	for _, d := range done {
		installed = append(installed, map[string]string{
			"id": d.m.ID, "name": d.m.Name, "version": d.m.Version,
		})
	}
	if failed == nil {
		failed = []map[string]string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": installed, "failed": failed})
}

// handlePluginRemove 移除插件：先摘配置，再删目录。
// 配置先落地是关键——删目录失败时插件已经不在列表里，不会出现「点了移除还在」。
func (s *Server) handlePluginRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	idx := -1
	for i := range cfg.HubPlugins {
		if cfg.HubPlugins[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeErr(w, http.StatusNotFound, "没有这个插件")
		return
	}
	p := cfg.HubPlugins[idx]
	cfg.HubPlugins = append(cfg.HubPlugins[:idx], cfg.HubPlugins[idx+1:]...)
	if _, err := s.applyConfig(cfg); err != nil {
		code := http.StatusInternalServerError
		writeErr(w, code, err.Error())
		return
	}
	notice := ""
	if dir := s.pluginDir(p); dir != "" {
		// 只删 plugins/ 下面的目录：配置里写了一个绝对路径也不该顺着它删别处。
		if pathutil.IsUnder(dir, s.pluginsRoot()) {
			if err := os.RemoveAll(dir); err != nil {
				notice = "插件已从列表移除，但目录没删掉（可能还有进程占用）：" + err.Error()
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "notice": notice})
}

// handlePluginConfig 保存插件自己的参数。留空或回传打码值表示「沿用原值」，
// 所以改其它参数不会把已经填好的令牌抹掉。
func (s *Server) handlePluginConfig(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Config map[string]string `json:"config"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	found := false
	for i := range cfg.HubPlugins {
		if cfg.HubPlugins[i].ID != id {
			continue
		}
		merged := map[string]string{}
		for k, v := range cfg.HubPlugins[i].Config {
			merged[k] = v
		}
		for k, v := range body.Config {
			k = strings.ToLower(strings.TrimSpace(k))
			if k == "" {
				continue
			}
			if v == "" || strings.Contains(v, "***") {
				continue
			}
			merged[k] = v
		}
		cfg.HubPlugins[i].Config = merged
		found = true
		break
	}
	if !found {
		writeErr(w, http.StatusNotFound, "没有这个插件")
		return
	}
	if _, err := s.applyConfig(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handlePluginToggle 停用或启用一个插件。停用只改一个字段，不动它的目录与参数。
func (s *Server) handlePluginToggle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Disabled bool `json:"disabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	found := false
	for i := range cfg.HubPlugins {
		if cfg.HubPlugins[i].ID == id {
			cfg.HubPlugins[i].Disabled = body.Disabled
			found = true
			break
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "没有这个插件")
		return
	}
	if _, err := s.applyConfig(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// isSecretField 判断某个配置项是不是凭据。按名字识别，不要求插件作者额外声明。
func isSecretField(k string) bool {
	k = strings.ToLower(k)
	for _, s := range []string{"token", "key", "secret", "password", "passwd", "credential"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// maskSecret 只露末四位：够用户确认「填的是哪把钥匙」，不足以泄露它。
func maskSecret(v string) string {
	if v == "" {
		return ""
	}
	if len(v) <= 4 {
		return "***"
	}
	return "***" + v[len(v)-4:]
}
