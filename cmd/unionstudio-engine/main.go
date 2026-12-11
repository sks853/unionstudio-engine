// UnionStudioEngine（USE）是 UnionStudio 的本地模型运行时：扫描本地 GGUF、
// 管理 llama-server 实例、从魔搭检索并下载模型，全部通过一个本地页面完成。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"unionstudio-engine/internal/config"
	"unionstudio-engine/internal/engine"
	"unionstudio-engine/internal/hub"
	"unionstudio-engine/internal/server"
)

var (
	version = "dev"
	commit  = "none"
	builtAt = "unknown"
)

// defaultHubPluginExe 是随引擎发布的默认社区插件的文件名。
// 只写文件名，不写路径：平台会先到引擎所在目录找，整目录搬走也不会失效。
func defaultHubPluginExe() string {
	name := "unionstudio-hub-modelscope"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func main() {
	var (
		listen  = flag.String("listen", "", "监听地址，默认取 config 或 127.0.0.1:8099")
		cfgPath = flag.String("config", "", "配置文件路径，默认与可执行文件同目录的 config.json")
		showVer = flag.Bool("version", false, "打印版本并退出")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("unionstudio-engine %s\ncommit: %s\nbuilt:  %s\n", version, commit, builtAt)
		return
	}

	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("无法定位可执行文件: %v", err)
	}
	if *cfgPath == "" {
		*cfgPath = filepath.Join(filepath.Dir(exe), "config.json")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("读取配置失败: %v", err)
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	// 首次运行把随包发布的容器（模型仓库页）解到 <配置目录>/plugins/hub/。
	// 容器只是一个页面声明——没有进程、没有可执行文件，解出来就是一个 plugin.json。
	// 已经装过（目录里有清单）就不覆盖：用户可能自己换过版本。
	if !cfg.HubCoreSeeded {
		cfgDir := filepath.Dir(*cfgPath)
		if _, err := os.Stat(filepath.Join(cfgDir, "plugins", "hub", "plugin.json")); err != nil {
			pack := filepath.Join(filepath.Dir(exe), "packaging", "hub-core.zip")
			if st, serr := os.Stat(pack); serr == nil && !st.IsDir() {
				if _, _, ierr := hub.InstallZip(pack, filepath.Join(cfgDir, "plugins")); ierr != nil {
					log.Printf("安装默认容器失败（界面不会有模型仓库页）: %v", ierr)
				}
			} else {
				log.Printf("没有找到随包的容器包 %s，跳过默认容器", pack)
			}
		}
		if config.SeedContainer(&cfg, cfgDir) {
			if err := config.Save(*cfgPath, cfg); err != nil {
				log.Printf("写入默认容器失败: %v", err)
			}
		}
	}
	// 首次运行把随程序发布的默认社区插件（魔塔）写进配置。它就是个普通插件，
	// 用户可以停用或删除；删掉之后不会再被加回来，模型库退回「没有可用来源」。
	if config.SeedDefaultPlugin(&cfg, filepath.Dir(*cfgPath), defaultHubPluginExe()) {
		if err := config.Save(*cfgPath, cfg); err != nil {
			log.Printf("写入默认社区插件失败: %v", err)
		}
	}
	if _, err := os.Stat(*cfgPath); os.IsNotExist(err) {
		if err := config.Save(*cfgPath, cfg); err != nil {
			log.Printf("写入默认配置失败: %v", err)
		}
	} else if cfg.Dirty() {
		// Load 期间把老条目认领到了 plugins/<id>/，结构变化写回一次，
		// 之后 config.json 里就能直接看出插件是包形态（带 dir / entry）。
		if err := config.Save(*cfgPath, cfg); err != nil {
			log.Printf("回写插件目录失败: %v", err)
		}
	}

	// 配置里的 llama_server 必须落在用户自己加的运行时搜索目录里。历史遗留、
	// 换机器带过来的路径直接清掉，避免"一个目录都没添加，却冒出一个运行时"。
	// 注意这里只认用户添加的目录，不看系统 PATH，也不看 exe 同目录。
	if cfg.LlamaServer != "" && !engine.Authorized(cfg.LlamaServer, cfg.RuntimeDirs) {
		log.Printf("配置里的运行时路径不在任何授权目录内，已忽略: %s", cfg.LlamaServer)
		cfg.LlamaServer = ""
		if err := config.Save(*cfgPath, cfg); err != nil {
			log.Printf("回写配置失败: %v", err)
		}
	}

	// 运行时：优先用缓存，缓存失效才真的去探测。启动过程不加载任何模型，
	// 也不会为了识别运行时反复起 llama-server --version。
	runtimes := engine.DetectCached(filepath.Dir(*cfgPath), cfg.LlamaServer, cfg.RuntimeDirs, false)

	mgr := engine.NewManager(engine.Runtime{}, cfg.MaxInstances, time.Duration(cfg.LoadTimeoutSec)*time.Second)
	srv := server.New(*cfgPath, cfg, mgr, version, commit, builtAt)
	srv.AdoptRuntimes(runtimes)
	rt := mgr.Runtime()

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	// 监听失败通过这个通道回主线，不在协程里直接退出。
	serveErr := make(chan error, 1)

	if host, _, err := cfg.ListenAddr(); err == nil && host != "127.0.0.1" && host != "localhost" && host != "::1" {
		log.Printf("注意：监听在 %s，局域网内其他机器可以直接访问且没有鉴权，请只在可信网络使用", cfg.Listen)
	}

	go func() {
		log.Printf("UnionStudioEngine %s 监听 http://%s", version, cfg.Listen)
		// 服务跟模型解耦：这个地址一直在，但模型只由人显式加载，不按请求自动拉起。
		log.Printf("OpenAI 兼容入口 http://%s/v1（服务常驻，模型需先手动加载；未加载的模型请求返回 404）", cfg.Listen)
		if rt.OK {
			// 只是用户之前点选过的那一份，启动阶段不执行、不加载。
			log.Printf("运行时已选定 %s %s（未启动，加载模型时才拉起；路径见界面）", rt.Backend, rt.Version)
		} else {
			log.Printf("尚未选定运行时：在界面运行时页添加搜索目录并点选一份 llama-server")
		}
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serveErr <- err
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 监听失败（端口被占、地址写错）要按正常流程退出：先清理子进程再返回，
	// 不在后台协程里直接 os.Exit，否则 defer 与清理逻辑都会被跳过。
	select {
	case err := <-serveErr:
		log.Printf("监听 %s 失败: %v（端口可能已被占用，可改 config.json 里的 listen）", cfg.Listen, err)
		server.CancelDialogs()
		mgr.Shutdown()
		os.Exit(1)
	case <-ctx.Done():
	}

	// 退出要快：先撤掉还挂着的选择器请求，再并行结束实例，最后才关 HTTP。
	// 反过来等 HTTP 排空，会被打开着的长请求拖住，用户感觉像卡死。
	log.Printf("正在退出，清理子进程…")
	quitAt := time.Now()
	server.CancelDialogs()
	mgr.Shutdown()
	log.Printf("子进程已清理，用时 %s", time.Since(quitAt).Round(10*time.Millisecond))
	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutCtx); err != nil {
		_ = httpSrv.Close()
	}
	log.Printf("已退出，总用时 %s", time.Since(quitAt).Round(10*time.Millisecond))
}
