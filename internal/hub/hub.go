// Package hub 对接模型仓库：检索、取详情、组织同族版本，并把选中的文件下载到本地目录。
package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	apiBase  = "https://modelscope.cn"
	userAgen = "UnionStudioEngine/0.1 (+local)"
)

// Model 是魔搭搜索结果里的一条。
type Model struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Description string   `json:"description"`
	Downloads   int64    `json:"downloads"`
	Likes       int64    `json:"likes"`
	License     string   `json:"license"`
	Tasks       []string `json:"tasks"`
	Tags        []string `json:"tags"`
	FileSize    int64    `json:"file_size"`
	Params      int64    `json:"params"`
	Gated       bool     `json:"gated"`
	Private     bool     `json:"private"`
	// Family 是「同一模型」的聚合键（组织/去格式后缀的名字），界面上按它把
	// GGUF / FP8 / 原始权重这些同源仓库收成一条。
	Family string `json:"family,omitempty"`
}

// IsGGUF 判断一个仓库是不是（或含有）GGUF。
// 名字里带 GGUF 只是一部分情况，很多仓库靠 tags 里的 library:gguf 声明。
func IsGGUF(id string, tags []string) bool {
	if strings.Contains(strings.ToLower(id), "gguf") {
		return true
	}
	for _, t := range tags {
		if strings.Contains(strings.ToLower(t), "gguf") {
			return true
		}
	}
	return false
}

// File 是仓库里的一个文件。
type File struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	IsLFS  bool   `json:"is_lfs"`
	Sha256 string `json:"sha256"`
}

// ErrOffline 表示连不上魔搭（没网、断网、代理不通）。
// USE 本身是离线工具，这一层失败只能影响「模型仓库」，不能牵连本地功能。
var ErrOffline = errors.New("离线：连不上魔搭社区")

// Client 访问魔搭的公开接口；Token 可选，只用于受限仓库。
type Client struct {
	HTTP  *http.Client
	Token string

	// 连续失败后进一小段冷却期：没网时用户点两下检索，不该每次都等满超时。
	mu           sync.Mutex
	offlineUntil time.Time
	offlineMsg   string
}

// New 创建一个仓库客户端；token 为空时只走公开接口。
func New(token string) *Client {
	// 离线场景下要「快速失败」：拨号 5 秒、首包 12 秒，兜底 25 秒。
	// 原来的 30 秒总超时在断网时会让人以为界面卡死了。
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		IdleConnTimeout:       60 * time.Second,
	}
	return &Client{
		HTTP:  &http.Client{Timeout: 25 * time.Second, Transport: tr},
		Token: strings.TrimSpace(token),
	}
}

// Offline 报告当前是否处于「刚失败过」的冷却期，状态页据此显示离线。
func (c *Client) Offline() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.offlineUntil)
}

// OfflineMsg 返回最近一次网络失败的原因，供界面提示。
func (c *Client) OfflineMsg() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.offlineMsg
}

func (c *Client) markOffline(err error) {
	c.mu.Lock()
	c.offlineUntil = time.Now().Add(20 * time.Second)
	c.offlineMsg = shortErr(err)
	c.mu.Unlock()
}

func (c *Client) markOnline() {
	c.mu.Lock()
	c.offlineUntil = time.Time{}
	c.offlineMsg = ""
	c.mu.Unlock()
}

// isNetErr 判断错误是不是「根本连不上」，而不是「连上了但返回 4xx/5xx」。
func isNetErr(err error) bool {
	if err == nil {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var de *net.DNSError
	if errors.As(err, &de) {
		return true
	}
	var oe *net.OpError
	if errors.As(err, &oe) {
		return true
	}
	s := err.Error()
	for _, k := range []string{"no such host", "connection refused", "network is unreachable",
		"i/o timeout", "TLS handshake timeout", "context deadline exceeded",
		"connection reset", "proxyconnect"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// shortErr 去掉 *url.Error 外面那层「Get https://…」，只留真正的网络原因。
func shortErr(err error) string {
	if err == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err.Error()
	}
	return err.Error()
}

func (c *Client) get(ctx context.Context, u string) (*http.Response, error) {
	if c.Offline() {
		return nil, ErrOffline
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgen)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if isNetErr(err) {
			c.markOffline(err)
			return nil, fmt.Errorf("%w（%s）", ErrOffline, shortErr(err))
		}
		return nil, err
	}
	c.markOnline()
	return resp, nil
}

// Search 按关键词检索模型，返回这一页的结果和总数。
// 魔搭这版公开接口的分页参数是 snake_case（page_size/page_number），
// 写成 PageSize/PageNumber 会被直接忽略、永远只回 10 条。
func (c *Client) Search(ctx context.Context, q string, size, page int) ([]Model, int64, error) {
	// 魔搭检索接口单页最多 50 条，超过直接 400。
	if size <= 0 || size > 50 {
		size = 30
	}
	if page <= 0 {
		page = 1
	}
	u := fmt.Sprintf("%s/openapi/v1/models?search=%s&page_size=%d&page_number=%d",
		apiBase, url.QueryEscape(strings.TrimSpace(q)), size, page)
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("魔搭检索失败（HTTP %d）", resp.StatusCode)
	}
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Models     []Model `json:"models"`
			TotalCount int64   `json:"total_count"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, 0, fmt.Errorf("解析检索结果失败: %w", err)
	}
	if !body.Success {
		return nil, 0, fmt.Errorf("魔搭检索返回失败")
	}
	for i := range body.Data.Models {
		if id := body.Data.Models[i].ID; strings.Contains(id, "/") {
			body.Data.Models[i].Family = RepoFamily(id)
		}
	}
	return body.Data.Models, body.Data.TotalCount, nil
}

// Files 列出仓库里的全部文件。
func (c *Client) Files(ctx context.Context, repo string) ([]File, error) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if !strings.Contains(repo, "/") {
		return nil, fmt.Errorf("仓库名应为 组织/模型 形式")
	}
	u := fmt.Sprintf("%s/api/v1/models/%s/repo/files?Revision=master&Recursive=true", apiBase, repo)
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取文件列表失败（HTTP %d）", resp.StatusCode)
	}
	var body struct {
		Code int `json:"Code"`
		Data struct {
			Files []struct {
				Name   string `json:"Name"`
				Path   string `json:"Path"`
				Size   int64  `json:"Size"`
				Type   string `json:"Type"`
				Sha256 string `json:"Sha256"`
				IsLFS  bool   `json:"IsLFS"`
			} `json:"Files"`
		} `json:"Data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("解析文件列表失败: %w", err)
	}
	out := make([]File, 0, len(body.Data.Files))
	for _, f := range body.Data.Files {
		if f.Type != "" && f.Type != "blob" {
			continue
		}
		p := f.Path
		if p == "" {
			p = f.Name
		}
		out = append(out, File{Path: p, Name: f.Name, Size: f.Size, IsLFS: f.IsLFS, Sha256: f.Sha256})
	}
	return out, nil
}

// Download 把一个文件流式下载到 dest，支持断点续传（.part 文件）。
// progress 会被高频调用，调用方自己做节流。
func (c *Client) Download(ctx context.Context, repo, file, dest string, progress func(done, total int64)) error {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	// 已知没网就别再建文件了：直接失败，任务状态会显示离线。
	if c.Offline() {
		return ErrOffline
	}
	part := dest + ".part"
	var offset int64
	if st, err := os.Stat(part); err == nil {
		offset = st.Size()
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	u := fmt.Sprintf("%s/api/v1/models/%s/repo?Revision=master&FilePath=%s",
		apiBase, repo, url.QueryEscape(file))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgen)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if isNetErr(err) {
			c.markOffline(err)
			return fmt.Errorf("%w（%s）", ErrOffline, shortErr(err))
		}
		return err
	}
	c.markOnline()
	defer resp.Body.Close()

	var total int64
	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0
		total = resp.ContentLength
	case http.StatusPartialContent:
		total = offset + resp.ContentLength
	case http.StatusRequestedRangeNotSatisfiable:
		// 已经下完了
		return finish(part, dest)
	default:
		return fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		// 服务器忽略了 Range，从头开始传：必须截断，否则新内容会追加到旧 .part 后面。
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	buf := make([]byte, 256<<10)
	done := offset
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			// 传到一半断了（拔网线、代理掉线）也要记成离线，下次任务快速失败。
			if isNetErr(rerr) {
				c.markOffline(rerr)
			}
			return rerr
		}
	}
	if total > 0 && done < total {
		return fmt.Errorf("下载不完整: %d/%d", done, total)
	}
	// Windows 上句柄没关就 rename 会报“文件被另一个进程占用”，这里必须显式关掉。
	if err := f.Close(); err != nil {
		return err
	}
	return finish(part, dest)
}

func finish(part, dest string) error {
	_ = os.Remove(dest)
	return os.Rename(part, dest)
}

// Job 是一次下载任务的可观测状态。
type Job struct {
	ID        string `json:"id"`
	Repo      string `json:"repo"`
	File      string `json:"file"`
	Dest      string `json:"dest"`
	Done      int64  `json:"done"`
	Total     int64  `json:"total"`
	State     string `json:"state"` // running|done|failed|canceled
	Err       string `json:"err,omitempty"`
	StartedAt int64  `json:"started_at"`

	cancel context.CancelFunc
	mu     *sync.Mutex
}

func (j *Job) set(done, total int64) {
	j.mu.Lock()
	j.Done, j.Total = done, total
	j.mu.Unlock()
}

func (j *Job) snapshot() Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	cp := *j
	return cp
}

// Downloads 管理下载队列，限制同时进行的任务数。
type Downloads struct {
	mu   sync.Mutex
	jobs map[string]*Job
	seq  int
	sem  chan struct{}
	cli  *Client
}

// NewDownloads 创建下载队列；parallel 小于等于 0 时同时跑 2 个任务。
func NewDownloads(cli *Client, parallel int) *Downloads {
	if parallel <= 0 {
		parallel = 2
	}
	return &Downloads{jobs: map[string]*Job{}, sem: make(chan struct{}, parallel), cli: cli}
}

// SetClient 换掉底层客户端（令牌变更时用），已经排队和正在跑的任务不受影响。
func (d *Downloads) SetClient(cli *Client) {
	d.mu.Lock()
	d.cli = cli
	d.mu.Unlock()
}

func (d *Downloads) client() *Client {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cli
}

// Start 提交一个下载任务，返回任务快照。
func (d *Downloads) Start(repo, file, dest string) (Job, error) {
	if strings.TrimSpace(repo) == "" || strings.TrimSpace(file) == "" {
		return Job{}, fmt.Errorf("仓库和文件名不能为空")
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	d.seq++
	id := fmt.Sprintf("dl%d-%d", time.Now().Unix()%100000, d.seq)
	job := &Job{
		ID: id, Repo: repo, File: file, Dest: dest,
		State: "running", StartedAt: time.Now().Unix(),
		cancel: cancel,
		mu:     &sync.Mutex{},
	}
	d.jobs[id] = job
	d.mu.Unlock()

	go func() {
		select {
		case d.sem <- struct{}{}:
			defer func() { <-d.sem }()
		case <-ctx.Done():
			// 还在排队就被取消：必须落状态，否则这条任务永远停在 running。
			job.mu.Lock()
			job.State = "canceled"
			job.mu.Unlock()
			return
		}
		err := d.client().Download(ctx, repo, file, dest, job.set)
		job.mu.Lock()
		switch {
		case ctx.Err() != nil:
			job.State = "canceled"
		case err != nil:
			job.State = "failed"
			job.Err = err.Error()
		default:
			job.State = "done"
			if job.Total == 0 {
				if st, e := os.Stat(dest); e == nil {
					job.Total = st.Size()
					job.Done = st.Size()
				}
			}
		}
		job.mu.Unlock()
	}()
	return job.snapshot(), nil
}

// List 返回全部任务的快照。
func (d *Downloads) List() []Job {
	d.mu.Lock()
	ids := make([]*Job, 0, len(d.jobs))
	for _, j := range d.jobs {
		ids = append(ids, j)
	}
	d.mu.Unlock()
	out := make([]Job, 0, len(ids))
	for _, j := range ids {
		out = append(out, j.snapshot())
	}
	return out
}

// Cancel 取消一个还在跑的任务。
func (d *Downloads) Cancel(id string) error {
	d.mu.Lock()
	j, ok := d.jobs[id]
	d.mu.Unlock()
	if !ok {
		return fmt.Errorf("任务不存在")
	}
	j.cancel()
	return nil
}

// Clean 清掉已经结束的任务记录，正在跑的不动。
func (d *Downloads) Clean() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, j := range d.jobs {
		j.mu.Lock()
		st := j.State
		j.mu.Unlock()
		if st != "running" {
			delete(d.jobs, id)
		}
	}
}

// Get 返回一条任务的快照，第二个返回值表示记录是否存在。
func (d *Downloads) Get(id string) (Job, bool) {
	d.mu.Lock()
	j, ok := d.jobs[id]
	d.mu.Unlock()
	if !ok {
		return Job{}, false
	}
	return j.snapshot(), true
}

// Remove 取走一条任务记录并返回快照，第二个返回值表示记录是否存在。
// 只动队列，磁盘上的文件由调用方决定删不删。
func (d *Downloads) Remove(id string) (Job, bool) {
	d.mu.Lock()
	j, ok := d.jobs[id]
	if ok {
		delete(d.jobs, id)
	}
	d.mu.Unlock()
	if !ok {
		return Job{}, false
	}
	return j.snapshot(), true
}
