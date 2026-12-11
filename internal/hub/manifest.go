package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ManifestName 是插件包里必须带的清单文件名。
const ManifestName = "plugin.json"

// Manifest 是插件包里的清单：元信息、入口程序，以及插件自己声明的配置项。
//
// 平台不认识任何具体的模型社区：它只读这份清单，知道这个插件叫什么、怎么启动、
// 需要用户填哪些参数。参数面板由清单驱动，所以装一个插件不需要在平台里
// 手工填一堆字段——那些字段本来就属于插件作者的知识。
type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	// Entry 是包内可执行文件的相对路径（Windows 上通常带 .exe）。
	Entry string   `json:"entry"`
	Args  []string `json:"args"`
	// TimeoutSec 是单次调用（一次请求一个进程）的超时上限。
	TimeoutSec int `json:"timeout_sec"`
	// Capabilities 是插件声称支持的能力：search / files / resolve / detail / siblings / logo。
	Capabilities []string `json:"capabilities"`
	// Fields 是插件自己定义的配置项，安装后在设置里按它渲染成表单。
	Fields []Field `json:"config"`
}

// Field 是一个配置项。Type 决定控件形态，平台不猜语义。
type Field struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        string        `json:"type"`
	Placeholder string        `json:"placeholder"`
	Hint        string        `json:"hint"`
	Default     string        `json:"default"`
	Required    bool          `json:"required"`
	Options     []FieldOption `json:"options"`
}

// FieldOption 是 select 类型的一个选项。
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// 允许的控件类型。未知类型一律按 text 处理，免得一个写错的值让整个面板打不开。
var fieldTypes = map[string]bool{
	"text": true, "password": true, "number": true, "bool": true, "select": true,
}

// ReadManifest 读取并校验插件目录里的清单。
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return m, fmt.Errorf("没有找到 %s", ManifestName)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s 不是合法 JSON：%v", ManifestName, err)
	}
	m.normalize()
	if err := m.Validate(); err != nil {
		return m, err
	}
	return m, nil
}

// normalize 收敛空值与写坏的字段，让后面只处理一种形状。
func (m *Manifest) normalize() {
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Version = strings.TrimSpace(m.Version)
	m.Description = strings.TrimSpace(m.Description)
	m.Entry = strings.TrimSpace(m.Entry)
	if m.TimeoutSec <= 0 {
		m.TimeoutSec = 30
	}
	if m.TimeoutSec > 600 {
		m.TimeoutSec = 600
	}
	if m.TimeoutSec < 1 {
		m.TimeoutSec = 1
	}
	args := make([]string, 0, len(m.Args))
	for _, a := range m.Args {
		if a = strings.TrimSpace(a); a != "" {
			args = append(args, a)
		}
	}
	m.Args = args

	seen := map[string]bool{}
	fields := make([]Field, 0, len(m.Fields))
	for _, f := range m.Fields {
		f.Key = strings.ToLower(strings.TrimSpace(f.Key))
		if f.Key == "" || seen[f.Key] || !validFieldKey(f.Key) {
			continue
		}
		if !fieldTypes[strings.ToLower(f.Type)] {
			f.Type = "text"
		}
		f.Type = strings.ToLower(f.Type)
		if f.Label = strings.TrimSpace(f.Label); f.Label == "" {
			f.Label = f.Key
		}
		if f.Type == "select" && len(f.Options) == 0 {
			// 没有选项的下拉框只会让用户困惑，退回文本输入。
			f.Type = "text"
		}
		seen[f.Key] = true
		fields = append(fields, f)
	}
	m.Fields = fields
}

// Validate 检查清单是否可用。失败就是「这个包不能装」，不做部分接受。
func (m Manifest) Validate() error {
	if !ValidPluginID(m.ID) {
		return errors.New("id 只能用字母、数字、下划线和短横线")
	}
	if m.Entry == "" {
		return errors.New("缺少 entry（包内可执行文件的相对路径）")
	}
	if filepath.IsAbs(m.Entry) || strings.Contains(m.Entry, "..") {
		return errors.New("entry 必须是包内相对路径，不能跳出插件目录")
	}
	if m.Name == "" {
		return errors.New("缺少 name")
	}
	return nil
}

// ValidPluginID 限定插件标识的字符集：它会出现在 URL、配置和目录名里。
func ValidPluginID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// validFieldKey 限定配置项键名：要能变成 HUB_CFG_XXX 这样的环境变量。
func validFieldKey(s string) bool {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return s != ""
}
