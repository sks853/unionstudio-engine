# UnionStudioEngine 接口说明

USE 在同一端口上暴露两类 HTTP 接口：

| 前缀 | 用途 | 面向 |
| --- | --- | --- |
| `/api/*` | 面板自身的管理接口：模型库、实例、仓库检索、下载、配置 | 内嵌页面，也可脚本调用 |
| `/v1/*` | OpenAI 兼容入口，供各类客户端直接使用 | 外部客户端 |

本文以 `localhost:8099` 举例，实际地址由配置里的 `listen` 决定。所有接口都没有鉴权，请勿把服务暴露在不可信网络。

## 1. 通用约定

- 编码：请求与响应均为 UTF-8；请求体必须是合法 JSON。
- 跨域：所有响应带 `Access-Control-Allow-Origin: *`，允许任意来源直连；`OPTIONS` 预检直接返回 204。
- 错误响应统一为：

```json
{ "error": "<中文原因>" }
```

- 状态码：参数不合法、路径越界、目标不存在一律用 4xx 表达，不靠 `error` 字段里的文案区分；5xx 表示本机状态或磁盘操作失败。
- 请求体上限：管理接口 1 MB；选择运行时 64 KB。
- 路径参数：模型相关接口用 `path`（查询参数）或请求体里的 `path` / `model_path` 传递。除扫描目录本身之外，接口不接受任意路径——下载目录、运行时路径都要先落在配置允许的范围里。

## 2. 快速自检

```bash
curl http://localhost:8099/health
curl http://localhost:8099/api/status
```

`/health` 只表示"入口进程活着"，与模型是否加载、运行时是否可用无关。判断可用性请看 `/api/status` 里的 `runtime` 字段。

## 3. 接口清单

| 分组 | 方法与路径 |
| --- | --- |
| 入口 | `GET /`、`GET /health` |
| 状态 | `GET /api/status` |
| 模型库 | `GET /api/models`、`GET /api/models/one`、`GET /api/models/detail` |
| 模型参数 | `GET /api/models/params`、`POST /api/models/params` |
| 收藏 | `GET /api/models/favorites`、`POST /api/models/favorites` |
| 运行时 | `GET /api/runtimes`、`POST /api/runtimes/select` |
| 实例 | `GET /api/instances`、`POST /api/instances`、`POST /api/instances/batch`、`DELETE /api/instances/{id}`、`GET /api/instances/{id}/logs` |
| 模型仓库 | `GET /api/hub/sources`、`GET /api/hub/page`、`GET /api/hub/view/{id}/view.js`、`GET /api/hub/search`、`GET /api/hub/detail`、`GET /api/hub/files`、`GET /api/hub/siblings`、`GET /api/hub/logo` |
| 社区插件 | `GET /api/hub/plugins`、`POST /api/hub/plugins/install`、`POST /api/hub/plugins/{id}/config`、`POST /api/hub/plugins/{id}/toggle`、`DELETE /api/hub/plugins/{id}` |
| 下载 | `GET /api/hub/downloads`、`POST /api/hub/downloads`、`POST /api/hub/downloads/{id}/cancel`、`POST /api/hub/downloads/{id}/delete`、`DELETE /api/hub/downloads` |
| 配置 | `GET /api/config`、`POST /api/config`、`GET /api/config/export`、`POST /api/config/import` |
| 目录选择 | `POST /api/dialog/folder` |
| 兼容入口 | `GET /v1/models`、`GET /v1/models/{id}`、`POST /v1/chat/completions`、`POST /v1/completions`、`POST /v1/embeddings` |

## 4. 状态

### `GET /api/status`

一次拿到面板首屏需要的全部本机信息。

```json
{
  "version": "<版本号>",
  "commit": "<提交标识>",
  "build_time": "<构建时间>",
  "listen": "localhost:8099",
  "uptime_sec": 3600,
  "model_dirs": ["<模型根目录>/gguf"],
  "download_dir": "<模型根目录>/gguf",
  "max_instances": 3,
  "loaded": 1,
  "hardware": {
    "source": "nvidia-smi",
    "gpus": [{ "name": "<显卡型号>", "vram_total_mb": 12288, "vram_free_mb": 11000 }],
    "vram_total_mb": 12288,
    "vram_free_mb": 11000
  },
  "hub_offline": false,
  "hub_msg": "",
  "hub_source": "modelscope",
  "hub_sources": [{ "id": "modelscope", "name": "魔塔社区", "kind": "repo-source", "enabled": true, "capable": ["search", "files", "resolve", "detail", "siblings", "logo"], "offline": false }],
  "runtime": { "path": "<运行时路径>", "name": "llama-server", "backend": "cuda", "version": "<版本号>", "ok": true, "err": "" }
}
```

字段口径：

- `loaded` 是处于 `ready` 状态的实例数，不含正在加载的。
- `hardware.source` 为 `none` 表示没读到 NVIDIA 显卡信息，推荐参数会退到保守值，`note` 里会说明原因。
- `hub_offline` / `hub_msg` 描述的是**默认来源**的连通性；`hub_source` 是默认来源标识，
  `hub_sources` 是全部来源的精简列表（完整信息用 `/api/hub/sources`）。某个社区连不上时，
  本地模型与已加载实例完全不受影响。

## 5. 模型库

### `GET /api/models`

| 参数 | 说明 |
| --- | --- |
| `q` | 关键词，匹配模型名、量化、目录名 |
| `filter` | `all`（默认）/ `loaded` / `starred` / `recent` / `vision` / `broken` |
| `sort` | `name`（默认）/ `size` / `ctx` / `recent` / `quant` |
| `offset` | 起始位置，负数按 0 |
| `limit` | 单页条数；`0` 表示不限；上限 500 |
| `pin` | `1` 表示把收藏项的置顶（`filter=starred` 时自动开启） |

返回：

```json
{
  "models": [
    {
      "path": "<模型根目录>/gguf/example-Q4_K_M.gguf",
      "name": "example-Q4_K_M",
      "dir": "<模型根目录>/gguf",
      "arch": "qwen2",
      "quant": "Q4_K_M",
      "size": 4939212390,
      "ctx": 32768,
      "blocks": 32,
      "shard": 1,
      "shards": 1,
      "mod_time": 1765400000,
      "vision": false,
      "loaded": "example-Q4_K_M",
      "progress": 0,
      "phase": "",
      "fav": false,
      "recent": 1765400000
    }
  ],
  "dirs": ["<模型根目录>/gguf"],
  "total": 1,
  "total_all": 42,
  "offset": 0,
  "limit": 50,
  "has_more": false,
  "filter": "all",
  "sort": "name",
  "q": "",
  "total_size": 1234567890,
  "stats": { "total": 42, "total_size": 1234567890, "loaded": 1, "vision": 2, "fav": 3, "recent": 5, "broken": 0 }
}
```

几点口径要清楚：

- `total_size` 与 `stats` 永远是全量统计，不随 `filter` / `q` 变化；`total` 是筛选后的条数。
- 同一份模型文件出现在多个目录时只返回一条，其余位置在 `paths` 里。
- 同名但内容不同会在 `conflict` 里记下对方路径，界面据此提示，不会静默合并。
- `loaded` 非空表示已有实例在跑这个模型，`progress` 与 `phase` 同步给出加载进度。

### `GET /api/models/one?path=`

返回单个模型的一行状态，字段与上表 `models` 中的一条完全相同（不额外包一层）。模型不在已配置目录里时返回 404，说明它可能已被移动或删除。

用于详情页刷新：只关心一个模型时，不必拉整页列表。

### `GET /api/models/detail?path=`

读取 GGUF 文件头。`path` 必须指向 `.gguf` 文件。返回字段与内部结构体同名（首字母大写）：

```json
{
  "Path": "<模型根目录>/gguf/example-Q4_K_M.gguf",
  "Size": 4939212390,
  "Arch": "qwen2",
  "Name": "example",
  "FileType": 15,
  "Quant": "Q4_K_M",
  "ContextSize": 32768,
  "EmbedSize": 3584,
  "BlockCount": 32,
  "ExpertCount": 0,
  "VocabSize": 152064,
  "Shard": 1,
  "Shards": 1,
  "ParseErr": ""
}
```

`ParseErr` 非空表示文件头不完整或损坏，此时其余字段可能为零值。

## 6. 模型参数

### `GET /api/models/params?path=`

打开加载对话框时调用，用于预填表单。

```json
{
  "path": "<模型根目录>/gguf/example-Q4_K_M.gguf",
  "recommend": { "context": 8192, "gpu_layers": "auto", "parallel": 1, "flash_attn": "auto" },
  "hardware": {
    "source": "nvidia-smi",
    "gpus": [{ "name": "<显卡型号>", "vram_total_mb": 12288, "vram_free_mb": 11000 }],
    "vram_total_mb": 12288,
    "vram_free_mb": 11000
  },
  "has_saved": true,
  "saved": { "context": 16384, "gpu_layers": 32 },
  "presets": { "长上下文": { "context": 32768 } },
  "preset_names": ["长上下文"]
}
```

`saved` 只在存在默认套时出现。`recommend` 由本机硬件、模型体积、层数、训练上下文算出来，`capacity_level` 影响其中的预留比例。

### `POST /api/models/params`

保存或删除参数套。

```json
{ "path": "<模型路径>", "name": "", "params": { "context": 16384 } }
```

- `name` 为空：写默认套（点「加载」时使用）。
- `name` 非空：写命名预设，名字最长 40 字。
- `params` 为 `null`：删除对应的套，返回 `{"ok":true,"cleared":true,...}`。

参数在保存前会做归一化与校验，非法值返回 400 并说明是哪一项。返回 `{"ok":true,"name":...,"params":...,"presets":...,"preset_names":...}`。

## 7. 收藏

### `GET /api/models/favorites`

返回 `{"paths": ["<模型路径>", ...]}`。

### `POST /api/models/favorites`

```json
{ "path": "<模型路径>", "on": true }
```

`on` 为 `true` 表示收藏，`false` 表示取消。返回 `{"ok":true,"paths":[...],"count":N}`，`paths` 是更新后的完整收藏列表。

## 8. 运行时

### `GET /api/runtimes`

返回 `{"runtimes": [...], "current": {...}}`。`runtimes` 是扫描 `runtime_dirs` 得到的所有可用运行时：

```json
{
  "path": "<运行时目录>/llama-server",
  "name": "llama-server",
  "backend": "cuda",
  "version": "2.86.1",
  "ok": true,
  "err": ""
}
```

带 `?refresh=1` 强制重新探测（会真的执行一次 `--version`），默认走缓存。

### `POST /api/runtimes/select`

```json
{ "path": "<运行时目录>/llama-server" }
```

约束：

- 文件名必须是 `llama-server`（可带 `.exe`），否则拒绝——这个接口会真的执行文件。
- 路径必须位于某个 `runtime_dirs` 之下，否则返回 400 并提示先添加目录。
- 探测失败返回 400 并带上失败原因。

成功时选中结果写入配置并返回运行时对象。`current` 与配置里的 `llama_server` 始终一致。

## 9. 实例

### `GET /api/instances`

返回 `{"instances": [...]}`，每个实例：

```json
{
  "id": "example-Q4_K_M",
  "model": "example-Q4_K_M",
  "model_path": "<模型路径>",
  "port": 8101,
  "pid": 12345,
  "context": 8192,
  "gpu_layers": 32,
  "parallel": 1,
  "state": "ready",
  "progress": 100,
  "phase": "ready",
  "started_at": "2026-01-01T00:00:00Z",
  "ready_at": "2026-01-01T00:00:20Z",
  "last_error": "",
  "exit_code": 0,
  "runtime_path": "<运行时路径>",
  "runtime_backend": "cuda13",
  "runtime_version": "2.86.0",
  "inflight": 0,
  "draining": false
}
```

`state` 取值：`starting` / `ready` / `stopping` / `stopped` / `crashed`。
`phase` 取值：`spawn` / `metadata` / `tensors` / `context` / `serving` / `ready`，`progress` 为 0–100。

**实例 ID**：`id` 才是实例的唯一标识，`model` 是模型名（同一文件的各份实例共用）。第一个实例的 `id` 等于模型名，第二份起依次是 `模型名:2`、`模型名:3`。删除、看日志、精确路由都用 `id`；按 `model` 操作时落到该模型最近启动或最近就绪的那一份。

### `POST /api/instances`

加载一个模型。请求体是「加载请求 + 平铺参数」：

```json
{
  "model_path": "<模型路径>",
  "port": 8101,
  "persist": false,
  "use": "",
  "preset": "",
  "runtime_path": "",
  "context": 8192,
  "gpu_layers": "auto",
  "parallel": 1,
  "batch": 512,
  "ubatch": 128,
  "flash_attn": "auto",
  "cache_type_k": "f16",
  "cache_type_v": "f16",
  "temperature": 0.7,
  "top_p": 0.95,
  "min_p": 0.05,
  "top_k": 40,
  "repeat_penalty": 1.1,
  "seed": -1,
  "mmproj": "",
  "extra_args": ""
}
```

参数语义：

| 字段 | 说明 |
| --- | --- |
| `model_path` | 必填，`.gguf` 路径；视觉投影文件不能单独加载 |
| `port` | 端口，占用时自动另选 |
| `use` | 只有一个取值 `quick`：用「命名预设 → 已保存默认套 → 本机推荐」的顺序取参数，忽略平铺参数 |
| `preset` | 指定命名预设，名字不存在直接 400 |
| `persist` | `true` 时把这次参数存为该模型的默认套（界面上就是「覆盖这个模型的默认参数」）；`false`（默认）时这组参数只作用于本次实例 |
| `runtime_path` | 这一份实例用的 `llama-server`，留空跟随全局默认运行时；必须是已探测或已授权目录内的可执行文件，否则 400 |
| `gpu_layers` | `auto` / `max` / 数字 |
| `flash_attn` | `auto` / `on` / `off` |
| `cache_type_k` / `cache_type_v` | 白名单：`f16` `f32` `q8_0` `q5_1` `q5_0` `q4_1` `q4_0` `iq4_nl` `bf16` |
| `mmproj` | 视觉投影文件，留空时自动在模型同目录找 |
| `extra_args` | 原样追加给运行时的额外参数 |

`use` 与 `preset` 只能二选一，同时给会返回 400。

**多实例规则**

- 同一个模型文件可以同时加载多份，条件是参数或运行时至少有一项不同——这正是"同一模型跑不同上下文 / 不同后端"的用法。
- 模型、参数、运行时三者完全一致的重复提交不会起第二个进程，而是等同一个加载结果后返回同一份实例。
- 同名但文件不同的两份模型不允许并存：客户端拿到两个同名条目会随机挑一个，因此直接 400 并指明冲突的那份。
- 想让同一个模型扛更高并发，优先调 `parallel`（`-np`）共享权重与 KV，比多进程省显存。

返回的是实例快照本身（字段与 `GET /api/instances` 的一项相同，顶格不包裹），另附：

```json
{ "id": "example-Q4_K_M:2", "model": "example-Q4_K_M", "state": "starting", "params_source": "saved", "params_saved": true }
```

- `params_source`：`body`（用请求里的平铺参数）、`saved`、`recommend`、`preset`；用平铺参数时该字段为空字符串。
- `params_saved`：仅在 `persist=true` 时出现，表示参数是否已落盘。
- `params_error`：保存失败时出现。保存失败不影响本次加载，属于"能跑但没记住"。

常见 4xx：并发已达 `max_instances`、模型路径为空或非法、同名不同文件冲突、运行时未选定或该运行时不可用、参数校验不通过。

### `POST /api/instances/batch`

```json
{ "action": "load", "paths": ["<模型路径>"], "use": "quick" }
```

- `action`：`load` 或 `stop`。
- `paths`：一次最多 32 个。
- `use`：`load` 时可选 `quick`。

加载是**顺序**执行的：并发起多个进程会同时抢显存，反而更容易失败。`stop` 按路径处理：同一个文件上的多份实例会一起停掉。

返回逐项结果：

```json
{ "results": [{ "path": "<模型路径>", "ok": true, "model": "example-Q4_K_M", "port": 8101 }], "ok": 1, "failed": 0 }
```

失败项用 `error` 代替 `model` / `port`，单项失败不影响其余项。

### `DELETE /api/instances/{id}`

`{id}` 可以是实例 ID，也可以是模型名。给实例 ID 时只停那一份；给模型名时停掉该模型最近启动的那一份。停止并回收实例，返回 `{"ok":true}`。进程会被清理，不留孤儿。

### `GET /api/instances/{id}/logs?lines=`

`lines` 默认 200，上限 2000。返回 `{"model":"<实例 ID>","lines":["..."]}`；实例不存在返回 404。

## 10. 模型仓库

这些接口访问模型社区。所有来源都是插件，随包的魔塔（ModelScope）只是其中一个，接入方式见
[hub-plugins.md](hub-plugins.md)。所有接口都接受 `source` 参数指定来源，不传就用默认来源；
来源标识不存在时返回 400 和 `code: "source_not_found"`。

上游连续失败时该来源进入冷却，期间返回离线提示（`code: "offline"`），不做无意义重试。

### `GET /api/hub/sources`

返回全部可用来源；界面的来源下拉和排查插件问题都用它。`kind` 取插件清单声明，取值 `repo-source` / `repo-container` / `app`（见 `internal/hub/manifest.go`）。来源一个都没有时返回 `{"default":"","containers":[],"sources":[]}`，界面据此把检索区置为不可用。

```json
{
  "default": "modelscope",
  "containers": [
    { "id": "hub", "name": "模型仓库", "layout": "hub", "page": true, "loaded": true, "error": "" }
  ],
  "sources": [
    {
      "id": "modelscope",
      "name": "魔塔社区",
      "kind": "repo-source",
      "enabled": true,
      "capable": ["search", "files", "resolve", "detail", "siblings", "logo"],
      "offline": false,
      "view": true
    },
    {
      "id": "huggingface",
      "name": "Hugging Face",
      "kind": "repo-source",
      "enabled": false,
      "capable": [],
      "offline": false,
      "error": "插件 huggingface 无法启动：…"
    }
  ]
}
```

`enabled` 为假时 `error` 说明哪里配错了。`capable` 是这个来源支持的操作：只有
`search`/`files`/`resolve` 是必须的，`detail`/`siblings`/`logo` 缺了只影响详情页的增强展示。
`page` 表示容器包里带了自己的页面，`view` 表示来源包里带了自己的结果视图。

### `GET /api/hub/page?container=`

取容器自带的页面（HTML 片段），界面把它挂进仓库页的挂载点。不带 `container` 时取第一个可用容器；
没有容器或容器没有页面返回 404 与 `{"error": "容器没有自带页面"}`，界面退回空态。

```json
{ "id": "hub", "page": "<div class=\"hub-tabs\" id=\"hubTabs\"></div>…" }
```

### `GET /api/hub/view/{id}/view.js`

取来源插件自带的结果视图脚本（`view/view.js`），以 `text/javascript` 原样返回；
插件没带视图时 404。只放行 `view.js` 这一个名字。

### 社区插件管理

`GET /api/hub/plugins` 返回全部插件；参数面板按这里返回的 `fields` 渲染，装的是哪一版、有没有
加载起来、失败原因也都在这里：

```json
{
  "root": "<配置目录>/plugins",
  "plugins": [
    {
      "id": "modelscope",
      "name": "魔塔社区",
      "version": "1.0.0",
      "description": "在魔塔社区（ModelScope）检索 GGUF 模型…",
      "dir": "plugins/modelscope",
      "entry": "unionstudio-hub-modelscope.exe",
      "timeout_sec": 30,
      "disabled": false,
      "packaged": true,
      "loaded": true,
      "error": "",
      "fields": [
        { "key": "token", "label": "访问令牌", "type": "password", "placeholder": "可留空", "hint": "…", "required": false }
      ],
      "config": { "token": "***a1b2" }
    }
  ]
}
```

`packaged` 为假表示这是只写了命令的老条目，没有清单也就没有 `fields`。`config` 里的凭据按名字
识别后打码（`***` 加末四位）。

`POST /api/hub/plugins/install` 接收 `multipart/form-data`，字段名 `file`，可以带多个包。
每个 `id` 装到 `<配置目录>/plugins/<id>/`，同一个 `id` 再装一次就是升级，已填参数与停用状态
保留。返回：

```json
{
  "installed": [{ "id": "modelscope", "name": "魔塔社区", "version": "1.0.0" }],
  "failed": [{ "name": "broken.zip", "error": "包里没有 plugin.json" }]
}
```

单个包失败不影响其它包；一个都没收到返回 400。

`POST /api/hub/plugins/{id}/config` 保存插件自己的参数：请求体 `{"config":{"token":"…"}}`。
**留空或回传上面那个打码值都表示「沿用原值」**，所以改别的参数不会把令牌抹掉。参数以
`HUB_CFG_<KEY>`、`HUB_CONFIG`、`HUB_TOKEN` 三种方式传给插件进程。

`POST /api/hub/plugins/{id}/toggle` 请求体 `{"disabled":true}`；`DELETE /api/hub/plugins/{id}`
从列表移除并删除 `plugins/` 下的目录，目录删不掉时返回 `notice` 说明原因，配置已经落地。

### `GET /api/hub/search?q=&size=&page=`

| 参数 | 说明 |
| --- | --- |
| `q` | 关键词 |
| `size` | 每页条数，上限 50 |
| `page` | 页码，从 1 开始 |
| `source` | 来源标识；不传用默认来源 |

返回：

```json
{
  "models": [
    {
      "id": "<组织>/<仓库>",
      "display_name": "<显示名>",
      "description": "<描述>",
      "downloads": 12345,
      "likes": 67,
      "license": "apache-2.0",
      "tasks": ["text-generation"],
      "tags": ["gguf"],
      "file_size": 4939212390,
      "params": 7,
      "gated": false,
      "private": false,
      "family": "<同族标识>"
    }
  ],
  "query": "<关键词>",
  "total": 100,
  "page": 1
}
```

### `GET /api/hub/detail?repo=&source=`

`repo` 形如 `<组织>/<仓库>`。返回详情：

```json
{
  "repo": "<组织>/<仓库>",
  "homepage": "<仓库网页地址，来源没提供时为空>",
  "display_name": "<名称>",
  "chinese_name": "",
  "description": "<描述>",
  "nick_name": "",
  "org_name": "<组织>",
  "org_full_name": "<组织全称>",
  "avatar": "<头像地址>",
  "downloads": 12345,
  "stars": 67,
  "updated_at": 1765400000,
  "license": "apache-2.0",
  "arch": "qwen2",
  "format": "gguf",
  "storage_size": 4939212390,
  "certified": true,
  "tags": ["gguf"],
  "tasks": ["text-generation"],
  "base_models": ["<基座模型>"],
  "quants": [
    { "name": "Q4_K_M", "size": 4939212390, "files": [{ "name": "example-Q4_K_M.gguf", "size": 4939212390 }] }
  ],
  "readme": "<README 原文，截断到 200 KB>",
  "siblings": [{ "repo": "<同族仓库>", "gguf": true, "downloads": 1234, "tasks": ["text-generation"] }]
}
```

`quants` 是按量化档位聚合的结果，`files` 是可以单独下载的文件清单。`readme` 超过 200 KB 会截断，避免大仓库把响应撑爆。

来源不支持详情（`capable` 里没有 `detail`）时，这里退化成一个最小详情：`quants` 只有一档
「全部文件」，内容来自该来源的文件列表——界面仍然能列文件、能下载，只是没有量化分组和 README。

### `GET /api/hub/files?repo=&source=`

仓库的完整文件清单，不区分格式——原始权重（非 GGUF）也会列出来，便于按需单独下载。

```json
{
  "repo": "<组织>/<仓库>",
  "files": [{ "path": "<仓库内相对路径>", "name": "<文件名>", "size": 1024, "is_lfs": true, "sha256": "<摘要>" }]
}
```

`is_lfs` 为真表示该文件由大文件存储托管，下载时按解析后的真实地址取。

### `GET /api/hub/siblings?repo=&source=`

返回同族仓库列表（不同量化、不同尺寸的兄弟仓库），结构同 `detail.siblings`。
来源不支持同族时返回空列表，不算错误。

### `GET /api/hub/logo?owner=&source=`

按组织名取商标头像，返回 `{"owner":"<组织>","logo":"<头像地址>"}`。取不到时 `logo` 为空字符串而不是报错——列表里的破图由前端自己兜底。结果在进程内缓存。

## 11. 下载

### `GET /api/hub/downloads`

返回 `{"jobs": [...]}`。任务结构：

```json
{
  "id": "<任务标识>",
  "source": "<来源标识>",
  "repo": "<组织>/<仓库>",
  "file": "<仓库内相对路径>",
  "dest": "<落盘路径>",
  "done": 1048576,
  "total": 4939212390,
  "state": "running",
  "err": "",
  "started_at": 1765400000
}
```

`state` 取值：`running` / `done` / `failed` / `canceled`。`done` 与 `total` 均为字节数，进度由前端算百分比。下载中的文件以 `.part` 结尾，完成后改名。

### `POST /api/hub/downloads`

```json
{ "source": "<来源标识>", "repo": "<组织>/<仓库>", "file": "<仓库内相对路径>", "dir": "" }
```

- `source` 留空用默认来源；来源不存在返回 400。
- `dir` 留空时：优先用配置的 `download_dir`，其次第一个模型目录。
- `dir` 必须是已配置模型目录及其子目录，否则 400。
- 落盘位置为 `<dir>/<repo>/<file>`，仓库名里的 `..` 段会被拒绝，路径不允许逃出目标目录。
- 下载由 USE 自己完成：向来源要一个直链后，跟随重定向、写 `.part`、断点续传、报进度，
  插件不参与落盘。

返回新建的任务对象。

### `POST /api/hub/downloads/{id}/cancel`

取消进行中的下载，返回 `{"ok":true}`。已完成的任务调用无副作用。

### `POST /api/hub/downloads/{id}/delete`

删除一个非 `running` 任务，并把已下载的文件一并删掉。

- 目标是分片文件时，同基线的其余分片一起删。
- 只清理空目录，不会删模型根目录。
- `running` 状态返回 400，先取消再删。

返回 `{"ok":true,"jobs":[...]}`，`jobs` 是删除后的完整任务列表，界面据此重绘。

### `DELETE /api/hub/downloads`

"清理已完成"：摘掉所有非 `running` 记录，返回 `{"ok":true,"jobs":[...]}`。与上一条的区别是它不动磁盘文件。

## 12. 配置

### `GET /api/config`

返回当前配置全文，结构见《配置说明》。`modelscope_token` 与插件 `config` 里的凭据字段返回的都是**打码值**（形如 `***` 加末四位），原样提交回来时服务端会保留本机真实值，不会写进打码字符串。只有导出文件才需要绝对不含令牌，所以两处都不暴露明文。

### `POST /api/config`

提交整份配置，服务端归一化 + 校验后落盘：

```json
{ "listen": "localhost:8099", "model_dirs": ["<模型根目录>/gguf"], "max_instances": 3 }
```

成功返回 `{"ok":true,"config":{...}}`。`listen` 变化时额外带 `notice`，提示需要重启才生效。校验失败返回 400，`error` 以「配置不合法: 」开头。

带 `?plugins=keep` 时这次保存不碰插件列表与默认来源：设置页只改监听地址、目录这类字段，
不该把刚装好或刚移除的插件覆盖成页面里的旧快照。插件本身用 `/api/hub/plugins/*` 管理。

### `GET /api/config/export`

以文件下载形式返回导出 JSON，文件名带版本号与时间戳，`Cache-Control: no-store`。`_export` 段的字段说明与导入规则见《配置说明》。令牌在此接口中被替换为 `***`。

### `POST /api/config/import`

请求体是导出文件内容（或一份裸配置）。带 `?dry=1` 时只校验并返回差异，不动磁盘：

```json
{
  "ok": true,
  "dry": true,
  "meta": { "version": "<当前版本>", "export_schema": 1, "from_product": "UnionStudio Engine" },
  "changes": [{ "field": "max_instances", "from": "3", "to": "5" }],
  "warnings": ["导出它的版本是 <旧版本>，当前是 <当前版本>"]
}
```

不带 `dry` 时真正落盘，返回同样结构并附 `config`。

## 13. 目录选择

### `POST /api/dialog/folder`

在本机弹出系统目录选择框，供设置页挑模型目录 / 运行时目录 / 下载位置。

```json
{ "title": "<对话框标题>", "initial": "<起始目录>" }
```

返回 `{"path":"<选中目录>"}`。取消选择时 `path` 为空。这个接口依赖本机桌面环境，无界面环境下调用会失败——脚本场景请直接改配置。

## 14. OpenAI 兼容入口 `/v1`

### 语义

- 与面板同进程、同端口，**常驻**：服务在，入口就在。
- **不按请求自动加载模型**。模型必须先通过 `/api/instances` 显式加载。
- 请求里点名的模型若没有 ready 实例，返回 404；点名可用三种写法：实例名、模型文件的完整路径、带扩展名或不带扩展名的文件名。
- 不点名时：有 ready 实例就用 `ready_at` 最新的那个；一个都没有返回 400，提示先加载模型。
- 请求体上限 64 MB（够放多轮上下文与图片）。
- 转发时逐跳剥离 `Connection`、`Keep-Alive` 等逐跳头，其余请求头透传；响应头同样过滤；`Content-Type` 固定按 JSON 发给实例。
- 响应附 `X-Use-Model: <实际使用的实例名>`，用来确认到底是哪个模型答的。
- 流式响应以 32 KB 为单位边读边 flush，不做整体缓冲。
- 实例正在停止或已卸载时返回 503，提示稍后重试——这类竞态不做排队重试，避免请求挂死。

### `GET /v1/models`

```json
{
  "object": "list",
  "data": [
    {
      "id": "example-Q4_K_M",
      "object": "model",
      "owned_by": "unionstudio-engine",
      "created": 1765400000,
      "loaded": true,
      "state": "ready",
      "context": 8192,
      "instances": [
        { "id": "example-Q4_K_M", "state": "ready", "runtime": "cuda13", "version": "2.86.0", "port": 8101 },
        { "id": "example-Q4_K_M:2", "state": "ready", "runtime": "vulkan", "version": "2.86.0", "port": 8102 }
      ]
    }
  ]
}
```

同名模型只出一条，`instances` 列出它当前加载的每一份（可能在跑不同上下文或不同运行时）。`loaded` 仅在 `state` 为 `ready` 时为真；未加载的模型也会出现在列表里，但 `loaded` 为假。

### `GET /v1/models/{id}`

`{id}` 既可以是模型名，也可以是实例 ID。模型名返回同上结构；实例 ID 返回这一份实例的详情（含 `model_name`、`runtime`、`version`、`port`）。都找不到时 404。

### `POST /v1/chat/completions`、`POST /v1/completions`、`POST /v1/embeddings`

请求体原样转给对应实例，`model` 字段用于挑选实例后仍会一并转发。支持 `stream: true`。

`model` 的解析顺序是：实例 ID 精确匹配 → 模型名 / 完整路径 / 带扩展名的文件名；同一个模型有多份实例而只给了模型名时，落到最近就绪的那一份。响应头会带 `X-Use-Model`（模型名）和 `X-Use-Instance`（实例 ID），便于确认这一次打到了哪一份。

错误体沿用 OpenAI 形状，`code` 字段与 HTTP 状态码相同：

```json
{ "error": { "message": "模型 \"example-Q4_K_M\" 没有已加载的实例：要么没加载，要么还在启动中（GET /v1/models 里 loaded=true 的才可以立刻用）", "type": "invalid_request_error", "code": 404 } }
```

常见状态码：

| 状态码 | 含义 |
| --- | --- |
| 400 | 请求体读取失败；或请求没点名模型且当前没有任何 ready 实例 |
| 404 | 点名的模型没有 ready 实例；`GET /v1/models/{id}` 里 id 不存在 |
| 502 | 转发到实例失败，通常是进程已退出或端口不可达 |
| 503 | 实例正在停止或已卸载 |

## 15. 调用示例

查询就绪实例：

```bash
curl http://localhost:8099/api/instances
```

用兼容入口对话（请求体写文件再提交，避免命令行转义把中文和引号拆坏）：

```bash
curl http://localhost:8099/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d @body.json
```

`body.json`：

```json
{
  "model": "example-Q4_K_M",
  "messages": [{ "role": "user", "content": "用一句话说明什么是 KV 缓存" }],
  "stream": false
}
```

## 16. 排错要点

- **`/health` 正常但对话 404**：入口进程与模型实例是两件事，先看 `/api/instances` 里有没有 `state=ready`。
- **检索和下载突然全部失败**：看 `/api/status` 的 `hub_offline`，上游进入冷却后会保持一段时间，期间本地功能不受影响。
- **下载返回"必须是已配置的模型目录及其子目录"**：当前 `download_dir` 不在任何模型目录下，改配置或显式传 `dir`。
- **`/api/runtimes/select` 一直 400**：路径既要文件名合规，也要放在 `runtime_dirs` 之下，两步都满足才会被接受。
