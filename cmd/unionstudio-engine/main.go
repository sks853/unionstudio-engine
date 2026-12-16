// UnionStudioEngine（USE）是「内核 + 插件集」的产品：壳、导航、设置、日志、
// 插件页由 UnionStudio 内核提供，引擎只负责模型库、模型仓库与推理运行时。
//
//	go run ./cmd/unionstudio-engine             # 走内核
//	go run ./cmd/unionstudio-engine -legacy     # 旧形态：自带页面，不接内核
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"unionstudio-engine/internal/product"
)

var (
	version = "dev"
	commit  = "none"
	builtAt = "unknown"
)

func main() {
	var (
		listen  = flag.String("listen", "", "监听地址；留空取 config.json 里的 admin_listen")
		cfgPath = flag.String("config", "", "内核配置文件，默认与可执行文件同目录的 config.json")
		engPath = flag.String("engine", "", "引擎配置文件，默认与可执行文件同目录的 engine.json")
		legacy  = flag.Bool("legacy", false, "按旧形态独立运行（自带页面，不接内核）")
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
	dir := filepath.Dir(exe)
	if *cfgPath == "" {
		*cfgPath = filepath.Join(dir, "config.json")
	}
	if *engPath == "" {
		*engPath = filepath.Join(dir, "engine.json")
	}

	if *legacy {
		runLegacy(*engPath, *listen)
		return
	}
	if err := product.Run(product.Options{
		ConfigPath: *cfgPath,
		EnginePath: *engPath,
		Listen:     *listen,
		Version:    version,
		Commit:     commit,
		BuiltAt:    builtAt,
	}); err != nil {
		log.Fatalf("%v", err)
	}
}