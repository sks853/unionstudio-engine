package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// ServePlugin 让一个 Go 写的来源直接充当插件。
//
// 平台每做一次操作就起一个进程、写一行 JSON、读一行 JSON 就结束，所以这里
// 也只处理这一次请求：读一行、调来源、写一行，然后返回。
// 用 Go 写插件，main 里一行就够：
//
//	func main() {
//		hub.ServePlugin(hub.New(os.Getenv("HUB_TOKEN")), os.Stdin, os.Stdout)
//	}
//
// 出错也照样输出一行 JSON，让平台把原因显示到界面上；一个空输出换来的只是
// 「插件没有输出」这种没用的提示。
func ServePlugin(src Source, r io.Reader, w io.Writer) error {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return writePluginResp(w, pluginResp{Error: "没有收到请求"})
	}
	var req pluginReq
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &req); err != nil {
		return writePluginResp(w, pluginResp{Error: "请求不是合法 JSON：" + err.Error()})
	}
	return writePluginResp(w, dispatchPlugin(src, req))
}

// dispatchPlugin 把一次请求翻译成对来源的调用。
func dispatchPlugin(src Source, req pluginReq) pluginResp {
	// 平台侧有自己的超时（默认 30 秒），这里不再叠一层，免得两边打架。
	ctx := context.Background()
	switch req.Op {
	case "describe":
		return pluginResp{OK: true, Name: src.Name(), Capabilities: pluginCapabilities(src)}

	case "search":
		models, total, err := src.Search(ctx, req.Query, req.Size, req.Page)
		if err != nil {
			return pluginFail(err)
		}
		return pluginResp{OK: true, Models: models, Total: total}

	case "files":
		files, err := src.Files(ctx, req.Repo)
		if err != nil {
			return pluginFail(err)
		}
		return pluginResp{OK: true, Files: files}

	case "resolve":
		link, err := src.Resolve(ctx, req.Repo, req.File)
		if err != nil {
			return pluginFail(err)
		}
		return pluginResp{OK: true, URL: link.URL, Headers: link.Headers, Size: link.Size}

	case "detail":
		d, ok := src.(Detailer)
		if !ok {
			return pluginResp{Error: "来源没有实现 detail"}
		}
		detail, err := d.Detail(ctx, req.Repo)
		if err != nil {
			return pluginFail(err)
		}
		b, err := json.Marshal(detail)
		if err != nil {
			return pluginFail(err)
		}
		return pluginResp{OK: true, Detail: b}

	case "siblings":
		d, ok := src.(Detailer)
		if !ok {
			return pluginResp{Error: "来源没有实现 siblings"}
		}
		_, list, err := d.Siblings(ctx, req.Repo)
		if err != nil {
			return pluginFail(err)
		}
		return pluginResp{OK: true, Siblings: list}

	case "logo":
		d, ok := src.(Detailer)
		if !ok {
			return pluginResp{Error: "来源没有实现 logo"}
		}
		url, err := d.OrgAvatar(ctx, req.Owner)
		if err != nil {
			return pluginFail(err)
		}
		return pluginResp{OK: true, Logo: url}
	}
	return pluginResp{Error: "不支持的操作：" + req.Op}
}

// pluginCapabilities 按来源真实实现的能力上报，平台据此决定详情页怎么降级。
func pluginCapabilities(src Source) []string {
	caps := []string{"search", "files", "resolve"}
	if _, ok := src.(Detailer); ok {
		caps = append(caps, "detail", "siblings", "logo")
	}
	return caps
}

// pluginFail 区分「连不上」和「其它错误」：前者置 offline，平台会冷却 20 秒，
// 后者只是这一次没成，别让整个来源被标成离线。
func pluginFail(err error) pluginResp {
	if errors.Is(err, ErrOffline) {
		return pluginResp{Error: err.Error(), Offline: true}
	}
	return pluginResp{Error: err.Error()}
}

// writePluginResp 输出一行 JSON 并换行，平台按行读。
func writePluginResp(w io.Writer, resp pluginResp) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}