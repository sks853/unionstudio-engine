// Package hub 对接模型仓库：检索、取详情、组织同族版本，并把选中的文件下载到本地目录。
//
// 具体社区（魔塔、Hugging Face、私有仓库）由 Source 的实现方提供：内置实现编译在
// 二进制里，外部实现通过 plugin.go 以子进程方式加载，上层只按 Source 处理。
package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Model 是检索结果里的一条。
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

// ErrOffline 表示连不上模型社区（没网、断网、代理不通）。
// USE 本身是离线工具，这一层失败只能影响「模型仓库」，不能牵连本地功能。
var ErrOffline = errors.New("离线：连不上模型社区")

// Job 是一次下载任务的可观测状态。
type Job struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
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
//
// 下载不区分来源：先向来源要一个直链（Source.Resolve），再由这里统一落盘、
// 续传、报进度。插件因此不碰磁盘，也不需要自己实现断点续传。
type Downloads struct {
	mu   sync.Mutex
	jobs map[string]*Job
	seq  int
	sem  chan struct{}
	http *http.Client
}

// NewDownloads 创建下载队列；parallel 小于等于 0 时同时跑 2 个任务。
func NewDownloads(parallel int) *Downloads {
	if parallel <= 0 {
		parallel = 2
	}
	return &Downloads{
		jobs: map[string]*Job{},
		sem:  make(chan struct{}, parallel),
		http: &http.Client{},
	}
}

// Start 提交一个下载任务，返回任务快照。
func (d *Downloads) Start(src Source, repo, file, dest string) (Job, error) {
	if src == nil {
		return Job{}, fmt.Errorf("模型库来源不可用")
	}
	if strings.TrimSpace(repo) == "" || strings.TrimSpace(file) == "" {
		return Job{}, fmt.Errorf("仓库和文件名不能为空")
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	d.seq++
	id := fmt.Sprintf("dl%d-%d", time.Now().Unix()%100000, d.seq)
	job := &Job{
		ID: id, Source: src.ID(), Repo: repo, File: file, Dest: dest,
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
		err := d.run(ctx, src, repo, file, dest, job.set)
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

// run 取直链后下载，支持 .part 断点续传。
func (d *Downloads) run(ctx context.Context, src Source, repo, file, dest string, progress func(done, total int64)) error {
	resolveCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	link, err := src.Resolve(resolveCtx, repo, file)
	cancel()
	if err != nil {
		if isNetErr(err) || errors.Is(err, ErrOffline) {
			src.NoteNet(err)
		}
		return err
	}
	if link.URL == "" {
		return fmt.Errorf("来源没有返回下载地址")
	}

	part := dest + ".part"
	var offset int64
	if st, err := os.Stat(part); err == nil {
		offset = st.Size()
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.URL, nil)
	if err != nil {
		return err
	}
	for k, v := range link.Headers {
		req.Header.Set(k, v)
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := d.http.Do(req)
	if err != nil {
		if isNetErr(err) {
			src.NoteNet(err)
			return fmt.Errorf("%w（%s）", ErrOffline, shortErr(err))
		}
		return err
	}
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
		src.NoteOK()
		return finish(part, dest)
	default:
		return fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}
	if total <= 0 && link.Size > 0 {
		total = link.Size
	}
	src.NoteOK()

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
				src.NoteNet(rerr)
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
