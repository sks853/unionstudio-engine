// Package ui 是 USE 的产品界面：四页片段与一份样式、脚本。
//
// 外壳、导航、语言、访问控制、日志、设置页全部由内核渲染，这里只提供
// 「这一层产品才有的东西」：面板、运行时、本地模型、模型仓库。
package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"unionstudio/platform/httpserver"
	"unionstudio/platform/web"
)

//go:embed pages/*.html assets/*
var files embed.FS

// 产品页 id：与 internal/ui/pages 下的文件名、脚本里的 PAGE 常量一一对应。
const (
	PageDash    = "dash"
	PageRuntime = "runtime"
	PageModels  = "models"
	PageHub     = "hub"
)

// Pages 返回产品的四页。片段只写页面主体，外壳由内核拼。
func Pages() []web.Page {
	return []web.Page{
		{ID: PageDash, Label: "全局面板", LabelKey: "nav.overview", Icon: "▦", Order: 10, Template: "dash.html", FS: mustSub("pages")},
		{ID: PageRuntime, Label: "运行时", LabelKey: "nav.runtime", Icon: "▶", Order: 20, Template: "runtime.html", FS: mustSub("pages")},
		{ID: PageModels, Label: "本地模型", LabelKey: "nav.models", Icon: "▤", Order: 30, Template: "models.html", FS: mustSub("pages")},
		{ID: PageHub, Label: "模型仓库", LabelKey: "nav.hub", Icon: "⇣", Order: 40, Template: "hub.html", FS: mustSub("pages")},
	}
}

// AssetModule 把样式与脚本挂到内核 mux 上。
type AssetModule struct{}

func (AssetModule) Name() string { return "engine-ui" }

func (AssetModule) Routes() []httpserver.Route {
	return []httpserver.Route{{
		Method:  http.MethodGet,
		Pattern: "/engine/assets/{name}",
		Handler: serveAsset,
	}}
}

// serveAsset 只认 assets 目录里的文件：名字取 basename，带斜杠或 .. 一律落到不存在。
func serveAsset(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.PathValue("name"))
	raw, err := files.ReadFile("assets/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(raw)
}

// Dict 是产品页与导航用到的词条。键是中文原文，内核按当前语言合并，
// 产品同名键优先；没给到的语言退回中文原文，不会露出键名。
func Dict() map[string]map[string]string {
	return map[string]map[string]string{
		"zh": {
			"nav.overview": "全局面板", "nav.runtime": "运行时", "nav.models": "本地模型", "nav.hub": "模型仓库",
		},
		"en": {
			"nav.overview": "Overview", "nav.runtime": "Runtime", "nav.models": "Local models", "nav.hub": "Model hub",
		},
		"ru": {
			"nav.overview": "Обзор", "nav.runtime": "Среда выполнения", "nav.models": "Локальные модели", "nav.hub": "Хранилище моделей",
		},
		"fr": {
			"nav.overview": "Vue d'ensemble", "nav.runtime": "Moteur d'exécution", "nav.models": "Modèles locaux", "nav.hub": "Dépôt de modèles",
		},
		"de": {
			"nav.overview": "Übersicht", "nav.runtime": "Laufzeit", "nav.models": "Lokale Modelle", "nav.hub": "Modellablage",
		},
		"ja": {
			"nav.overview": "全体パネル", "nav.runtime": "ランタイム", "nav.models": "ローカルモデル", "nav.hub": "モデルリポジトリ",
		},
		"ko": {
			"nav.overview": "전체 패널", "nav.runtime": "런타임", "nav.models": "로컬 모델", "nav.hub": "모델 저장소",
		},
	}
}

// mustSub 取 embed 的一个子目录；目录名是常量，取不到属于编译期就该发现的问题。
func mustSub(dir string) fs.FS {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		panic("界面目录缺失: " + dir)
	}
	return sub
}