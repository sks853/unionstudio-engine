// Package product 把 UnionStudioEngine 装到 UnionStudio 内核上。
//
// 引擎只提供接口与后台循环，壳、导航、设置、日志、插件页全部由内核渲染。
// 产品页（全局面板 / 运行时 / 本地模型 / 模型仓库）由 internal/ui 提供片段，
// 设置页只在核心里追加「下载位置」与「配置导入导出」两块。
package product

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"unionstudio/platform"
	"unionstudio/platform/httpserver"

	"unionstudio-engine/internal/config"
	"unionstudio-engine/internal/engine"
	"unionstudio-engine/internal/server"
	"unionstudio-engine/internal/ui"
)

// 首页落在全局面板：进来第一眼就是「现在有什么在跑、占了多少」。
const landing = "/p/dash"

// Options 是启动参数。两个配置文件各管一段：
// config.json 归内核（监听、日志、插件、产品身份），engine.json 归引擎（模型目录、运行时、社区插件）。
type Options struct {
	ConfigPath string
	EnginePath string
	Listen     string
	Version    string
	Commit     string
	BuiltAt    string
}

// Run 装配引擎并交给内核跑，直到收到退出信号。
func Run(opts Options) error {
	if err := adopt(opts.ConfigPath, opts.EnginePath, opts.Listen); err != nil {
		return err
	}
	// 仓库页归容器插件：老版本装过容器、包里没有 page.html 的，从随包的容器包补一份。
	// 只补缺的那一个文件，不覆盖用户可能自己换过的清单。
	healContainerPage(filepath.Dir(opts.EnginePath))
	cfg, err := config.Load(opts.EnginePath)
	if err != nil {
		return fmt.Errorf("读取引擎配置失败: %w", err)
	}
	runtimes := engine.DetectCached(filepath.Dir(opts.EnginePath), cfg.LlamaServer, cfg.RuntimeDirs, false)

	mgr := engine.NewManager(engine.Runtime{}, cfg.MaxInstances, time.Duration(cfg.LoadTimeoutSec)*time.Second)
	srv := server.New(opts.EnginePath, cfg, mgr, opts.Version, opts.Commit, opts.BuiltAt)
	srv.AdoptRuntimes(runtimes)
	// 界面上的地址归内核：跑在壳里时引擎自己的 listen 没有人监听，照它显示会误导。
	srv.SetPublicListen(adminListen(opts.ConfigPath))

	return platform.Run(platform.Options{
		Name:       "UnionStudioEngine",
		Version:    opts.Version,
		Commit:     opts.Commit,
		BuildTime:  opts.BuiltAt,
		ConfigPath: opts.ConfigPath,
		Modules:    []httpserver.Module{engineModule{srv: srv, mgr: mgr}, ui.AssetModule{}},
		Pages:      ui.Pages(),
		Dict:       ui.Dict(),
	})
}

// engineModule 把引擎接到内核：路由来自 server，收尾时关掉实例与选择器。
type engineModule struct {
	srv *server.Server
	mgr *engine.Manager
}

func (m engineModule) Name() string { return "engine" }

func (m engineModule) Routes() []httpserver.Route { return m.srv.KernelRoutes() }

// Close 在内核退出时调用：先撤挂着的选择器请求，再并行结束实例，
// 顺序反过来会被打开着的长请求拖住，用户感觉像卡死。
func (m engineModule) Close() error {
	server.CancelDialogs()
	m.mgr.Shutdown()
	return nil
}

// adopt 处理首次运行的两件事：
//  1. 老版本的 config.json 其实装的是引擎配置，搬到 engine.json，把 config.json 腾给内核；
//  2. 内核配置不存在时写一份，至少把产品身份与首页指对。
func adopt(kernelPath, enginePath, listen string) error {
	if _, err := os.Stat(enginePath); errors.Is(err, os.ErrNotExist) {
		if raw, rerr := os.ReadFile(kernelPath); rerr == nil && looksLikeEngineConfig(raw) {
			if werr := os.WriteFile(enginePath, raw, 0o644); werr != nil {
				return fmt.Errorf("迁移引擎配置失败: %w", werr)
			}
			if rerr := os.Remove(kernelPath); rerr != nil {
				return fmt.Errorf("清理旧配置文件失败: %w", rerr)
			}
		}
	}
	if _, err := os.Stat(kernelPath); err == nil {
		return nil
	}
	cfg := map[string]any{
		"admin_listen": "127.0.0.1:8099",
		"product": map[string]any{
			"name":    "UnionStudioEngine",
			"landing": landing,
			"tab":     "UnionStudioEngine",
		},
	}
	if listen != "" {
		cfg["admin_listen"] = listen
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(kernelPath, append(raw, '\n'), 0o644)
}

// healContainerPage 给已经装好的容器补上页面文件。
//
// 页面从「平台写死」改成「容器自带」以后，老安装里的 plugins/hub/ 只有一份清单，
// 页面会空着。这里从随包的 hub-core.zip 里只取 page.html 补进去，清单不动：
// 用户可能自己改过名字或版本，不该被覆盖。
func healContainerPage(cfgDir string) {
	dir := filepath.Join(cfgDir, "plugins", "hub")
	if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
		return // 没装容器，不补：页面只在有容器时才有意义。
	}
	if _, err := os.Stat(filepath.Join(dir, "page.html")); err == nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	zr, err := zip.OpenReader(filepath.Join(filepath.Dir(exe), "packaging", "hub-core.zip"))
	if err != nil {
		return
	}
	defer zr.Close()
	for _, f := range zr.File {
		if filepath.ToSlash(f.Name) != "page.html" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return
		}
		_ = os.WriteFile(filepath.Join(dir, "page.html"), raw, 0o644)
		return
	}
}

// adminListen 读内核配置里的 admin_listen；读不到就返回空，引擎退回自己的 listen。
func adminListen(kernelPath string) string {
	raw, err := os.ReadFile(kernelPath)
	if err != nil {
		return ""
	}
	var probe struct {
		AdminListen string `json:"admin_listen"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return ""
	}
	return probe.AdminListen
}

// looksLikeEngineConfig 判断一份 JSON 是引擎的配置：有 listen 或 model_dirs 就算。
// 内核配置里没有这两个键，不会误认。
func looksLikeEngineConfig(raw []byte) bool {
	var probe struct {
		Listen    *string  `json:"listen"`
		ModelDirs []string `json:"model_dirs"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	return probe.Listen != nil || probe.ModelDirs != nil
}