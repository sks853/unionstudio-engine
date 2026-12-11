# UnionStudioEngine

本机模型运行时：扫描本地模型文件，按需拉起推理进程，把「加载 / 对话 / 卸载」收敛到一个本地页面里完成。

## 它做什么

- **扫描**：递归扫描配置里的模型目录，识别 GGUF 文件并读出量化、参数量、上下文长度等元信息，按目录去重、合并同一文件的不同写法。
- **加载**：为选中的模型拉起一个推理进程，占用独立端口；同时开几个由 `max_instances` 决定，超出时按显存预留档位判断能不能再塞一个。
- **对话**：页面里直接试聊，走 OpenAI 兼容接口，流式输出。
- **下载**：从魔搭检索模型并按需下载，落盘到指定目录，支持断点续传与进度查看。
- **整理**：收藏、最近使用、参数预设，都能在页面里改。
- **适配上游**：进程就绪后把地址报给上游网关，注册与注销自动完成。

## 环境要求

- Go 1.24 或更高版本，无第三方依赖，离线可构建。
- 本地推理程序（llama.cpp 之类）放在 `runtime_dirs` 指定的目录里，程序会自己找。
- 模型文件为 GGUF 格式。

## 构建与运行

Windows：

```powershell
pwsh -File scripts/build.ps1
./bin/unionstudio-engine.exe -listen localhost:8099
```

POSIX：

```sh
make build
./bin/unionstudio-engine
```

开发时直接 `go run ./cmd/unionstudio-engine`，或用 `make run`。

## 配置

首次运行前把 `config.example.json` 复制成 `config.json`，把占位目录换成自己的路径。

| 字段 | 说明 |
| --- | --- |
| `listen` | 监听地址，默认 `localhost:8099` |
| `model_dirs` | 模型目录列表，递归扫描 |
| `runtime_dirs` | 推理程序所在目录列表 |
| `llama_server` | 指定推理程序路径，留空则从 `runtime_dirs` 里找 |
| `max_instances` | 同时运行的实例上限 |
| `capacity_level` | 显存预留档位：`none` / `loose` / `normal` / `cautious` / `strict` |
| `load_timeout_sec` | 单个模型加载超时秒数 |
| `modelscope_token` | 下载用的访问令牌，不填也能下公开模型 |
| `download_dir` | 下载落盘目录，须在模型目录之内，留空则用第一个模型目录 |

字段含义与校验规则的完整说明见 [docs/configuration.md](docs/configuration.md)。

## 目录结构

```
cmd/unionstudio-engine/  程序入口
internal/config/         配置读写与校验
internal/model/          模型扫描与元信息解析
internal/engine/         进程生命周期、显存预算、参数组装
internal/hub/            下载与检索
internal/pathutil/       路径归一化
internal/server/         HTTP 路由与管理接口
internal/web/            页面模板与渲染
docs/                    开发、接口、配置三份文档
scripts/                 构建脚本
```

## 文档

- [开发指南](docs/development.md)：包职责、数据流、构建与调试。
- [接口说明](docs/http-api.md)：管理接口清单、请求与响应示例。
- [配置说明](docs/configuration.md)：每个字段的类型、默认值与校验。

## 版本

版本号唯一来源是根目录的 `VERSION`，构建时连同提交号、构建时间一起注入，`-version` 输出必须与之一致。每个版本的改动记在 [CHANGELOG.md](CHANGELOG.md)。

## 许可

[MIT](LICENSE)
