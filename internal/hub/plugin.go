package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// 外部插件协议：一次调用起一个进程，stdin 写一行 JSON 请求，stdout 读一行 JSON 响应，
// 进程退出即结束。协议文档见 docs/hub-plugins.md。
//
// 选子进程而不是进程内加载，是为了让插件和 USE 之间没有编译期耦合：
// 插件可以用任何语言写、单独发版、崩溃也带不崩平台，离线环境同样能跑。
const pluginProtocol = 1

// PluginSpec 是一个外部来源的全部配置，来自 config.HubPlugins。
type PluginSpec struct {
	ID      string
	Name    string
	Command string
	Args    []string
	Env     map[string]string
	// Config 是插件自己在 plugin.json 里声明的配置项的值。
	Config     map[string]string
	Token      string
	TimeoutSec int
}

// pluginReq 是写给插件的请求。
type pluginReq struct {
	V     int    `json:"v"`
	Op    string `json:"op"`
	Query string `json:"query,omitempty"`
	Page  int    `json:"page,omitempty"`
	Size  int    `json:"size,omitempty"`
	Repo  string `json:"repo,omitempty"`
	File  string `json:"file,omitempty"`
	Owner string `json:"owner,omitempty"`
}

// pluginResp 是插件返回的响应。只有实际用到的字段会有值。
type pluginResp struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Offline bool   `json:"offline,omitempty"`

	// describe
	Name         string   `json:"name,omitempty"`
	Version      string   `json:"version,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`

	// search
	Models []Model `json:"models,omitempty"`
	Total  int64   `json:"total,omitempty"`

	// files
	Files []File `json:"files,omitempty"`

	// resolve
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Size    int64             `json:"size,omitempty"`

	// detail / siblings / logo（可选能力）
	Detail   json.RawMessage `json:"detail,omitempty"`
	Siblings []Sibling       `json:"siblings,omitempty"`
	Logo     string          `json:"logo,omitempty"`
}

// PluginSource 把一个外部子进程当作模型库来源。
type PluginSource struct {
	spec PluginSpec

	mu           sync.Mutex
	caps         map[string]bool
	version      string
	offlineUntil time.Time
	offlineMsg   string
	loadErr      string
}

// NewPluginSource 创建插件来源，不启动进程；Probe 负责首次探测。
func NewPluginSource(spec PluginSpec) *PluginSource {
	return &PluginSource{spec: spec, caps: map[string]bool{}}
}

// ID 是配置里写的标识。
func (p *PluginSource) ID() string { return p.spec.ID }

// Name 是配置里写的展示名；插件 describe 给了名字时优先用插件的。
func (p *PluginSource) Name() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.spec.Name != "" {
		return p.spec.Name
	}
	return p.spec.ID
}

// Probe 调一次 describe，确认插件能跑、拿到它支持的能力。
// 失败不阻止其他来源工作，错误留在 Info 里让用户改配置。
func (p *PluginSource) Probe(ctx context.Context) error {
	resp, err := p.call(ctx, pluginReq{Op: "describe"})
	if err != nil {
		p.mu.Lock()
		p.loadErr = err.Error()
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	p.loadErr = ""
	p.version = resp.Version
	p.caps = map[string]bool{}
	for _, c := range resp.Capabilities {
		p.caps[normalizeCap(c)] = true
	}
	p.mu.Unlock()
	return nil
}

func normalizeCap(c string) string {
	return strings.ToLower(strings.TrimSpace(c))
}

func (p *PluginSource) capable(op string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	// 没声明能力清单的老插件：按「至少支持检索」放行，由插件自己报 not supported。
	if len(p.caps) == 0 {
		return true
	}
	return p.caps[op]
}

// Info 返回给界面的描述。
func (p *PluginSource) Info() SourceInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	caps := make([]string, 0, len(p.caps))
	// 没加载起来的插件不谈能力：列一堆它现在做不了的事只会误导。
	if p.loadErr == "" {
		for _, op := range []string{"search", "files", "resolve", "detail", "siblings", "logo"} {
			if len(p.caps) == 0 || p.caps[op] {
				caps = append(caps, op)
			}
		}
	}
	name := p.spec.Name
	if name == "" {
		name = p.spec.ID
	}
	return SourceInfo{
		ID:         p.spec.ID,
		Name:       name,
		Kind:       "plugin",
		Enabled:    p.loadErr == "",
		Capable:    caps,
		Offline:    time.Now().Before(p.offlineUntil),
		OfflineMsg: p.offlineMsg,
		Error:      p.loadErr,
	}
}

// Search 调插件的 search。
func (p *PluginSource) Search(ctx context.Context, q string, size, page int) ([]Model, int64, error) {
	resp, err := p.call(ctx, pluginReq{Op: "search", Query: q, Size: size, Page: page})
	if err != nil {
		return nil, 0, err
	}
	for i := range resp.Models {
		if resp.Models[i].Family == "" && strings.Contains(resp.Models[i].ID, "/") {
			resp.Models[i].Family = RepoFamily(resp.Models[i].ID)
		}
	}
	return resp.Models, resp.Total, nil
}

// Files 调插件的 files。
func (p *PluginSource) Files(ctx context.Context, repo string) ([]File, error) {
	resp, err := p.call(ctx, pluginReq{Op: "files", Repo: repo})
	if err != nil {
		return nil, err
	}
	return resp.Files, nil
}

// Resolve 调插件的 resolve，拿下载直链。
func (p *PluginSource) Resolve(ctx context.Context, repo, file string) (Link, error) {
	resp, err := p.call(ctx, pluginReq{Op: "resolve", Repo: repo, File: file})
	if err != nil {
		return Link{}, err
	}
	if resp.URL == "" {
		return Link{}, errBadPlugin(p.spec.ID, "resolve 没有返回 url")
	}
	return Link{URL: resp.URL, Headers: resp.Headers, Size: resp.Size}, nil
}

// Offline 表示插件最近报过网络不可用。
func (p *PluginSource) Offline() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.offlineUntil)
}

// OfflineMsg 返回最近一次离线原因。
func (p *PluginSource) OfflineMsg() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.offlineMsg
}

// NoteNet 记一次网络失败，插件来源同样走 20 秒冷却。
func (p *PluginSource) NoteNet(err error) {
	if err == nil {
		return
	}
	p.mu.Lock()
	p.offlineUntil = time.Now().Add(20 * time.Second)
	p.offlineMsg = shortErr(err)
	p.mu.Unlock()
}

// NoteOK 清掉冷却。
func (p *PluginSource) NoteOK() {
	p.mu.Lock()
	p.offlineUntil = time.Time{}
	p.offlineMsg = ""
	p.mu.Unlock()
}

// Detail 是可选能力，插件没实现就返回「不支持」，界面退回基础字段。
func (p *PluginSource) Detail(ctx context.Context, repo string) (*Detail, error) {
	if !p.capable("detail") {
		return nil, errCapability(p.spec.ID, "detail")
	}
	resp, err := p.call(ctx, pluginReq{Op: "detail", Repo: repo})
	if err != nil {
		return nil, err
	}
	if len(resp.Detail) == 0 {
		return nil, errBadPlugin(p.spec.ID, "detail 没有返回内容")
	}
	var d Detail
	if err := json.Unmarshal(resp.Detail, &d); err != nil {
		return nil, errBadPlugin(p.spec.ID, "detail 不是合法的详情结构："+err.Error())
	}
	if d.Repo == "" {
		d.Repo = repo
	}
	return &d, nil
}

// Siblings 是可选能力。
func (p *PluginSource) Siblings(ctx context.Context, repo string) (string, []Sibling, error) {
	if !p.capable("siblings") {
		return "", nil, errCapability(p.spec.ID, "siblings")
	}
	resp, err := p.call(ctx, pluginReq{Op: "siblings", Repo: repo})
	if err != nil {
		return "", nil, err
	}
	base := RepoFamily(repo)
	return base, resp.Siblings, nil
}

// OrgAvatar 是可选能力。
func (p *PluginSource) OrgAvatar(ctx context.Context, owner string) (string, error) {
	if !p.capable("logo") {
		return "", errCapability(p.spec.ID, "logo")
	}
	resp, err := p.call(ctx, pluginReq{Op: "logo", Owner: owner})
	if err != nil {
		return "", err
	}
	return resp.Logo, nil
}

func errCapability(id, op string) error {
	return fmt.Errorf("插件 %s：%w", id, ErrUnsupported)
}

// call 起一次插件进程并解析响应。
func (p *PluginSource) call(ctx context.Context, req pluginReq) (*pluginResp, error) {
	cmdName := strings.TrimSpace(p.spec.Command)
	if cmdName == "" {
		return nil, fmt.Errorf("插件 %s 没有配置 command", p.spec.ID)
	}
	req.V = pluginProtocol
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	payload = append(payload, '\n')

	timeout := time.Duration(p.spec.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cctx, cmdName, p.spec.Args...)
	cmd.Stdin = bytes.NewReader(payload)
	out := &cappedBuffer{limit: 16 << 20}
	errb := &cappedBuffer{limit: 64 << 10}
	cmd.Stdout = out
	cmd.Stderr = errb
	cmd.Env = append(os.Environ(), p.envPairs()...)

	runErr := cmd.Run()
	if cctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("插件 %s 超时（%d 秒没有响应）", p.spec.ID, int(timeout/time.Second))
	}
	if runErr != nil {
		// 进程起不来（路径写错）和进程跑挂（插件自己报错退出）要分开说，
		// 前者是配置问题，后者要看 stderr。
		if errorsIsStart(runErr) {
			return nil, fmt.Errorf("插件 %s 无法启动：%v（请检查 command 与路径）", p.spec.ID, runErr)
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("插件 %s 异常退出：%s", p.spec.ID, clip(msg, 500))
	}

	line := strings.TrimSpace(out.String())
	if line == "" {
		return nil, fmt.Errorf("插件 %s 没有输出", p.spec.ID)
	}
	// 插件可能打了日志再输出结果，取最后一行合法 JSON。
	if i := strings.LastIndex(line, "\n"); i >= 0 && !json.Valid([]byte(line)) {
		line = strings.TrimSpace(line[i+1:])
	}
	var resp pluginResp
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return nil, fmt.Errorf("插件 %s 输出的不是合法 JSON：%s", p.spec.ID, clip(line, 200))
	}
	if !resp.OK {
		if resp.Offline {
			p.NoteNet(fmt.Errorf("%s", resp.Error))
			msg := resp.Error
			if msg == "" {
				msg = "来源报告离线"
			}
			return nil, fmt.Errorf("%w（%s）", ErrOffline, msg)
		}
		p.NoteOK()
		msg := resp.Error
		if msg == "" {
			msg = "未知原因"
		}
		return nil, errBadPlugin(p.spec.ID, msg)
	}
	p.NoteOK()
	return &resp, nil
}

// envPairs 把配置里的环境变量与插件配置帧平。
//
// 约定的三个出口：
//   - 每个配置项一份 HUB_CFG_<KEY>（KEY 大写），插件读环境变量即可，不必解 JSON；
//   - 完整一份 HUB_CONFIG（JSON），有嵌套或需要整体处理的插件用这个；
//   - token 项另给一份 HUB_TOKEN，它是各家社区最普遍的一个参数。
func (p *PluginSource) envPairs() []string {
	out := make([]string, 0, len(p.spec.Env)+len(p.spec.Config)+2)
	for k, v := range p.spec.Env {
		if strings.TrimSpace(k) == "" {
			continue
		}
		out = append(out, k+"="+v)
	}
	for k, v := range p.spec.Config {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		out = append(out, "HUB_CFG_"+strings.ToUpper(k)+"="+v)
	}
	if len(p.spec.Config) > 0 {
		if b, err := json.Marshal(p.spec.Config); err == nil {
			out = append(out, "HUB_CONFIG="+string(b))
		}
	}
	tok := p.spec.Token
	if tok == "" {
		tok = p.spec.Config["token"]
	}
	if tok != "" {
		out = append(out, "HUB_TOKEN="+tok)
	}
	return out
}

// errorsIsStart 判断是不是「命令根本起不来」。
func errorsIsStart(err error) bool {
	var ee *exec.Error
	if errors.As(err, &ee) {
		return true
	}
	var pe *os.PathError
	return errors.As(err, &pe)
}

// clip 截断过长的提示，避免把整段 stderr 塞进界面。
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// cappedBuffer 是带上限的缓冲区：插件失控狂输出也不会把内存吃光。
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	left := c.limit - c.buf.Len()
	if left <= 0 {
		return len(p), nil
	}
	if len(p) > left {
		c.buf.Write(p[:left])
		return len(p), nil
	}
	return c.buf.Write(p)
}

func (c *cappedBuffer) String() string { return c.buf.String() }
