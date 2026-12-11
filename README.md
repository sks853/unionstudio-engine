# UnionStudioEngine

把本机的 GGUF 模型文件变成一个能直接调用的推理服务。

它是一个单文件的后台程序，没有第三方依赖，自带网页界面。在网页里挑一个模型、点一次启动，它会把推理进程拉起来、分配端口、等到模型就绪；此后 `http://<监听地址>/v1` 就能按 OpenAI 的格式调用这个模型，换模型也不用改客户端地址。

它不做自动加载：哪个模型、什么时候启动、占多少显存，全部由人点击决定。请求点名一个没启动的模型会直接返回 404，不会在背后替你把进程拉起来。

## 它解决什么问题

模型攒到十几个之后，日常操作会变得很琐碎。

文件散在几个目录里，时间一长就忘了哪个是 4bit 哪个是 8bit、哪个能开 32K 上下文、哪个其实是半成品。推理程序每次都要在命令行里拼一长串参数，上下文、层数、线程数，改一个就得重敲一遍。更麻烦的是端口：推理进程起在哪个端口，客户端就得改成哪个地址，换个模型就得跟着改一次配置。

这个工具把这四件事收进一个页面：扫出来有哪些模型、每个模型的底细、用一组可复用的参数把它拉起来。对外只暴露一个固定地址，加载和卸载都不影响它。

## 设计取向

**对外地址稳定。** `/v1/*` 由引擎自己接住，再转给当前加载的模型进程。地址跟「进程活着」绑定，不跟「加载了哪个模型」绑定——换模型不用改客户端配置。早期做法是直接把推理进程的端口给出去，换模型就换端口，已经改掉了。

**不替用户做决定。** 请求点名一个没加载的模型，返回 404 并说明要先加载，不会在背后自动拉进程。哪个模型、什么时候加载、占多少显存，由人显式决定——自动加载听起来省事，实际会在你不知情的时候把显存吃满、把正在跑的实例挤掉。

**模型文件只读不搬。** 扫描只读元信息，不改名、不移动、不"整理"目录。下载是唯一会写入模型目录的操作，而且必须落在模型目录之内。删文件的入口有，但要求先确认，且只删下载记录对应的那份。

**显存预算宁可保守。** 加载前按可用显存预留一档余量，剩下的才给权重和 KV；算下来上下文小到没有实用价值时，减层走 CPU 而不是硬塞。目标不是精确，是"不必然 OOM"——真正的分配还是推理程序说了算。

**离线是常态，不是异常。** 零第三方依赖，仓库不可达时本地功能必须完整可用：检索和下载进入冷却并明确告知，不阻塞启动，不影响已加载的实例。

**状态必须看得见。** 加载进度按百分比显示，实例有日志入口，进程异常退出有明确标记，前端失联时保留上一次状态并标注，不装作一切正常。

## 定位

它管的是一台机器作为推理服务器这件事：多个实例并存、按档位预留显存、对外端点地址固定不随加载变化、加载参数可保存复用、仓库不可达时本地功能照常。这些决定来自本机实际部署里反复遇到的麻烦。

单个模型、随手跑跑的场景，用现成的桌面工具更省事；这个项目更适合把一台常开的机器当成固定的推理服务来用。

## 功能

**扫描。** 递归扫描配置里的模型目录，识别 GGUF 文件并读出量化方式、参数量、上下文长度等元信息。按目录去重，同一份文件的不同写法（大小写、分隔符、软链接）合并成一条。

**加载。** 为选中的模型拉起一个推理进程，占用独立端口，就绪后对页面和 `/v1` 可见。同时运行的实例数由 `max_instances` 限制，超出时按显存预留档位判断还能不能再塞一个。

**下载。** 从公开模型仓库检索，按需下载到指定目录，支持断点续传（`.part` 中间文件）与进度查看。原始权重仓库始终提供「查看文件」入口，非 GGUF 文件也能单独下。完成的任务可以清理记录或删除文件。

**整理。** 收藏、最近使用、参数预设都能在页面里改，存在与配置文件同目录的旁路文件里。

**对外服务。** `/v1/models` 只列已加载的模型，`/v1/chat/completions`、`/v1/completions`、`/v1/embeddings` 转给对应进程。整体不设总超时（生成可能几分钟），但设了连接超时与响应头超时，避免进程卡死时请求永远挂着。

## 快速开始

环境要求：Go 1.24 或更高，无第三方依赖，离线可构建；本地推理程序放在 `runtime_dirs` 指定的目录里；模型为 GGUF 格式。

构建：

```powershell
pwsh -File scripts/build.ps1        # 产物在 bin/ 下
```

POSIX 环境用 `make build`，开发时 `go run ./cmd/unionstudio-engine`。

准备配置：把 `config.example.json` 复制成 `config.json`，把 `<模型目录>` 和 `<运行时目录>` 换成实际位置。

运行：

```powershell
./bin/unionstudio-engine.exe -listen localhost:8099
```

打开 `http://localhost:8099/` 就是管理页；`http://localhost:8099/v1` 是对外端点，可以填进任何 OpenAI 兼容客户端。

启动参数：

| 参数 | 说明 |
| --- | --- |
| `-config` | 配置文件路径，默认为工作目录下的 `config.json` |
| `-listen` | 覆盖配置文件里的监听地址 |
| `-version` | 打印版本、提交号、构建时间后退出 |

## 配置

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `listen` | string | `localhost:8099` | 监听地址，管理页与 `/v1` 共用 |
| `model_dirs` | array | — | 模型目录列表，递归扫描 |
| `runtime_dirs` | array | — | 推理程序所在目录列表 |
| `llama_server` | string | 空 | 指定推理程序路径，留空则从 `runtime_dirs` 里找 |
| `max_instances` | int | 3 | 同时运行的实例上限 |
| `capacity_level` | string | `loose` | 显存预留档位，见下 |
| `load_timeout_sec` | int | 240 | 单个模型加载超时 |
| `modelscope_token` | string | 空 | 下载用的访问令牌，不填也能下公开模型 |
| `download_dir` | string | 空 | 下载落盘目录，须在模型目录之内，留空用第一个模型目录 |

显存预留档位只有五档，不接受任意百分比：

| 档位 | 预留比例 | 适用 |
| --- | --- | --- |
| `none` | 0% | 独占用卡，知道自己要多少 |
| `loose` | 10% | 默认，日常使用 |
| `normal` | 35% | 卡上还有别的程序 |
| `cautious` | 40% | 同时跑着显示输出、浏览器 |
| `strict` | 50% | 极度保守，宁可跑慢 |

路径与目录的校验规则：`model_dirs` 必须存在且可读，`download_dir` 必须落在某个模型目录之下，不接受相对路径跳到目录外。路径比较时忽略大小写与末尾多余的目录分隔符，Windows 上反斜杠与斜杠混用视为同一路径。

`config.json` 与旁路文件（`runtime-cache.json`、`params.json`、`favorites.json`、`recent.json`）都属本机状态，已在 `.gitignore` 里排除。

## HTTP 接口

状态与配置：

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/status` | 总览：模型数、实例、显存预算、仓库是否离线 |
| `GET /api/config`、`POST /api/config` | 读取配置、部分更新 |
| `GET /api/config/export` | 导出配置（信封结构，带产品标识与结构版本） |
| `POST /api/config/import` | 导入配置，产品标识不匹配则拒绝 |

模型：

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/models` | 扫描结果，支持分页、筛选 |
| `GET /api/models/one` | 单个模型的元信息 |
| `GET /api/models/detail` | 详情页数据：文件、量化、上下文、关联预设 |
| `GET /api/models/params`、`POST /api/models/params` | 读取与保存参数预设 |
| `GET /api/models/favorites`、`POST /api/models/favorites` | 收藏列表与设置 |
| `GET /api/runtimes`、`POST /api/runtimes/select` | 可用推理程序列表与选择 |

实例：

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/instances` | 当前实例与状态 |
| `POST /api/instances` | 加载一个模型 |
| `POST /api/instances/batch` | 批量加载 |
| `DELETE /api/instances/{id}` | 卸载 |
| `GET /api/instances/{id}/logs` | 实例日志 |

模型仓库：

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/hub/search` | 检索模型 |
| `GET /api/hub/detail`、`/api/hub/files`、`/api/hub/siblings`、`/api/hub/logo` | 详情、文件清单、同系列、图标 |
| `GET /api/hub/downloads`、`POST /api/hub/downloads` | 下载任务列表与新建 |
| `POST /api/hub/downloads/{id}/cancel` | 取消 |
| `POST /api/hub/downloads/{id}/delete` | 删除文件并摘记录 |
| `DELETE /api/hub/downloads` | 清理已完成记录 |

对外端点：

| 方法与路径 | 说明 |
| --- | --- |
| `GET /v1/models`、`GET /v1/models/{id}` | 仅列已加载的模型 |
| `POST /v1/chat/completions`、`/v1/completions`、`/v1/embeddings` | 转给对应实例，流式透传 |
| `GET /health` | 存活检查 |

错误约定：模型未加载返回 404 并给出提示；显存不足返回 409 并说明差多少；仓库离线时检索与下载返回离线提示，本地功能不受影响。

## 架构

```
cmd/unionstudio-engine/   入口：参数、装配、启动服务
internal/config/          配置读写、校验、导入导出
internal/model/           GGUF 解析、目录扫描、文件指纹与查询
internal/engine/          实例生命周期、显存预算、参数组装、运行时探测
internal/hub/             模型仓库检索、下载任务、品牌信息
internal/pathutil/        路径归一化与比较
internal/server/          路由、管理接口、/v1 网关、目录选择对话框
internal/web/             页面模板与渲染
```

加载一个模型的完整过程：

1. 选中模型，读该模型的参数预设（没有就用默认值）。
2. 查当前实例数与 `max_instances`，再按 `capacity_level` 预留后的可用显存估算能不能放下：权重 + KV 缓存 + 固定开销。放不下就拒绝，并说明差多少。
3. 找推理程序：优先用 `llama_server` 指定的路径，否则按 `runtime_dirs` 逐个探测可用版本。
4. 分配一个空闲端口，组装参数（上下文长度、GPU 层数、线程数、批大小等）。
5. 拉起子进程。Windows 上放进独立进程组，确保卸载时整组退出，不留孤儿进程。
6. 轮询进程健康检查直到就绪，期间按进度更新页面；超时或进程提前退出则收集 stderr 末段作为失败原因。
7. 就绪后登记为可用实例，`/v1/models` 里出现，页面按钮从「加载」变成「卸载」。

进程生命周期的几个细节值得注意：卸载时先发终止信号，等不到退出就强杀整组；引擎自身退出时会清理自己拉起的实例，避免留下占着显存的进程；实例异常退出会被标记，页面不会继续显示为可用。

配置与旁路文件都用临时文件加原子改名的方式写入，避免写到一半断电导致文件损坏。配置里带 BOM 时会被忽略，不会因为用记事本另存过就启动失败。

## 开发

```sh
go build ./...                 # 编译全部包
go vet ./...                   # 静态检查
go test ./...                  # 测试
gofmt -l .                     # 格式检查，应无输出
```

`internal/web` 有渲染测试，覆盖标题注入、版本注入与 HTML 转义。引擎层（显存估算、参数组装、路径归一）是最值得补测试的地方——这些逻辑纯函数化程度高，且出错的表现是"加载失败"而不是编译错误。

改代码时容易踩的几处：

- **路径比较**要统一走 `internal/pathutil`。Windows 上大小写不敏感、分隔符可混用、末尾可能多一个分隔符，直接字符串比较会在真实环境里判错。
- **进程与信号**的代码分平台：`sysproc_windows.go` 与 `sysproc_other.go`，改动时两边都要看。
- **页面模板**改动后跑一次渲染测试。`html/template` 会剥离 HTML、CSS、JS 注释，别靠注释传递信息。
- **下载任务**的状态机有 `running` / `done` / `failed` / `canceled`，删除只允许在非运行态，否则文件句柄与记录会不一致。
- 只用标准库。引入第三方依赖需要先说明理由——离线构建是这个项目的前提。

## 目录结构

```
cmd/unionstudio-engine/   程序入口
internal/config/          配置读写与校验
internal/model/           模型扫描与元信息解析
internal/engine/          进程生命周期、显存预算、参数组装
internal/hub/             下载与检索
internal/pathutil/        路径归一化
internal/server/          HTTP 路由与管理接口
internal/web/             页面模板与渲染（templates/index.html）
docs/                     开发、接口、配置三份文档
scripts/                  构建脚本
config.example.json       配置模板
VERSION                   版本号唯一来源
CHANGELOG.md              变更记录
```

## 文档

- [开发指南](docs/development.md)：架构、包职责、启动与请求链路、实例生命周期、扩展步骤与排查手册。
- [接口说明](docs/http-api.md)：全部端点、参数、返回结构与错误码。
- [配置说明](docs/configuration.md)：每个字段的类型、默认值与校验规则。

## 版本与发布

版本号唯一来源是根目录的 `VERSION`，构建时通过 `-ldflags -X` 注入 `main.version`、`main.commit`、`main.builtAt`，产物 `-version` 输出必须与文件一致。每个版本的改动记在 [CHANGELOG.md](CHANGELOG.md)。

## 许可

[MIT](LICENSE)
