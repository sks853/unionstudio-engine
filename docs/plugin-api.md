# 插件协议（插件作者契约）

本文档是插件与 USE（UnionStudioEngine）之间的唯一协议契约。帧格式、错误码、平台能力、
能力协商、版本兼容以本文为准；仓库打包、安装、界面归属等入门内容见 [hub-plugins.md](hub-plugins.md)。

## 稳定性标注

| 标注 | 含义 |
| --- | --- |
| 冻结 | 格式与语义已冻结，改动即协议破坏，必须升协议主版本 |
| 稳定(v1) | 已随协议 v1 发布；兼容范围内允许增补可选字段，不删不改既有字段 |
| 实验 | 尚未定型，可能调整或移除；接入前先确认本期是否开放 |

## 1. 插件包结构与 `plugin.json`

### 1.1 目录约定

- 插件包是一个 zip，包根（或清单所在目录）放 `plugin.json` 与可执行文件；清单在压缩包根目录或外层多套一层目录均可，平台取层级最浅的那份 `plugin.json`，只解压清单所在目录里的内容。
- 安装后落在 `<配置文件所在目录>/plugins/<id>/`。
- 包内上限：文件数 2000、解压后总大小 512 MB、清单大小 1 MB。

### 1.2 清单字段（`plugin.json`）

| 字段 | 必填 | 类型 | 校验与缺省 | 稳定性 |
| --- | --- | --- | --- | --- |
| `id` | 是 | string | 仅字母、数字、`_`、`-`，1–64 字符；决定目录名与接口参数 | 稳定(v1) |
| `name` | 是 | string | 界面展示名 | 稳定(v1) |
| `version` | 否 | string | 卡片上显示的版本 | 稳定(v1) |
| `description` | 否 | string | 一句话说明 | 稳定(v1) |
| `kind` | 否 | string | `repo-container` / `repo-source` / `app`；空值按 `repo-source`；未知值拒绝安装 | 稳定(v1) |
| `container` | 否 | string | 来源挂到哪个容器；仅对 `repo-source` 有意义；空值按 `hub` | 稳定(v1) |
| `ui.mode` | 否 | string | `declarative`（缺省）/ `custom`；`custom` 能装但本期不加载 | `declarative` 稳定(v1)；`custom` 实验 |
| `ui.layout` | 否 | string | 容器用哪个页面渲染；空值按 `hub` | 稳定(v1) |
| `entry` | 条件 | string | 包内可执行文件相对路径；`kind=repo-container` 可省略，其余必填；不能是绝对路径，不能含 `..` | 稳定(v1) |
| `args` | 否 | string[] | 启动参数，原样传给进程，空项丢弃 | 稳定(v1) |
| `timeout_sec` | 否 | int | 单次调用超时（秒）；缺省 30，夹到 1–600 | 稳定(v1) |
| `capabilities` | 否 | string[] | 插件声明的能力名，见第 6 节 | 稳定(v1) |
| `config` | 否 | Field[] | 插件需要的参数面板，见 1.3 | 稳定(v1) |
| `contributes` | 否 | Contribution[] | 往平台已有页面插的块（插槽 v1），见 1.3.1 | 稳定(v1) |

### 1.3 `config` 参数项（Field）

| 字段 | 说明 | 稳定性 |
| --- | --- | --- |
| `key` | 参数名，小写字母、数字、`_`；它是环境变量名的一部分；空键、重复键、非法键丢弃 | 稳定(v1) |
| `label` | 控件标题，留空用 `key` | 稳定(v1) |
| `type` | `text` / `password` / `number` / `bool` / `select`；未知类型按 `text` | 稳定(v1) |
| `placeholder` / `hint` / `default` | 占位提示、控件说明、默认值 | 稳定(v1) |
| `required` | 只渲染一个必填标记，平台不拦空值，校验在插件内做 | 稳定(v1) |
| `options` | `select` 选项 `[{"value":"…","label":"…"}]`；无选项退回文本输入 | 稳定(v1) |

### 1.3.1 插槽声明（`contributes`）

`contributes` 是插件往平台已有页面里插的块（插槽 v1），元素为 `Contribution`：

| 字段 | 说明 | 稳定性 |
| --- | --- | --- |
| `slot` | 插入位置：`dashboard.card`（全局面板 KPI 卡）/ `model.section`（模型详情底部区块） | 稳定(v1) |
| `type` | 内容形态：`metric`（单数字）/ `kv`（键值表）/ `text`（一段文本） | 稳定(v1) |
| `title` | 区块标题；空标题整条丢弃，超过 12 字符截断 | 稳定(v1) |
| `op` | 取数据时调用的动作名，必须已在 `capabilities` 里声明 | 稳定(v1) |
| `field` | `type=metric` 时取数值的字段名；该形态下必填 | 稳定(v1) |
| `items` | `type=kv` 时列出要展示的键；非空才保留 | 稳定(v1) |
| `unit` | 可选，数值单位 | 稳定(v1) |

数量上限：每个插件 `dashboard.card` 最多 1 块、`model.section` 最多 2 块；校验不合格的单条静默丢弃，不影响插件安装。

### 1.4 配置如何进入进程

平台起进程时把清单参数铺成环境变量，与系统环境合并：

| 环境变量 | 内容 | 稳定性 |
| --- | --- | --- |
| `HUB_CFG_<KEY>` | 每个配置项一份，`KEY` 大写，例如 `token` → `HUB_CFG_TOKEN` | 稳定(v1) |
| `HUB_CONFIG` | 全部配置项的 JSON 对象 | 稳定(v1) |
| `HUB_TOKEN` | `token` 项另给一份 | 稳定(v1) |

## 2. 生命周期

### 2.1 probe（describe）

- 来源被加载时先起一次进程发 `describe`：确认能跑、拿到 `version` 与能力清单；失败不阻断其它来源，原因留在来源描述里。稳定性：稳定(v1)。

### 2.2 call（一次一个进程）

- 平台每发起一次操作就新起一个进程：stdin 写一行请求，stdout 读行，进程退出即结束。
- 整次调用（含插件发起的全部平台回调）共用一个 deadline；反复调平台不能续期。
- 进程回收：拿到最终响应后关闭 stdin；进程 2 秒内未退出则强杀。
- 稳定性：冻结（进程模型与管道语义）。

### 2.3 serve（常驻进程）

- 常驻进程模式为**实验**预留，本期未开放；当前所有调用均为一次性进程。协议冻结前不要依赖常驻语义。

## 3. 通信

### 3.1 请求帧（平台 → 插件，stdin 一行）

| 字段 | 类型 | 出现在 | 说明 | 稳定性 |
| --- | --- | --- | --- | --- |
| `v` | int | 全部 | 插件协议版本，当前为 `1` | 冻结 |
| `op` | string | 全部 | 操作名，见第 6 节 | 冻结 |
| `query` | string | `search` | 检索关键词 | 冻结 |
| `page` / `size` | int | `search` | 页码与建议页大小，插件可自行收敛 | 冻结 |
| `repo` | string | `files` / `resolve` / `detail` / `siblings` | 仓库标识，格式由插件定义 | 冻结 |
| `file` | string | `resolve` | 仓库内文件路径 | 冻结 |
| `owner` | string | `logo` | 发布方 | 稳定(v1) |
| `args` | object | 自定义动作 | 动作参数，平台不解释含义，原样转发 | 稳定(v1) |

### 3.2 最终响应帧（插件 → 平台，stdout 一行）

| 字段 | 类型 | 用途 | 稳定性 |
| --- | --- | --- | --- |
| `ok` | bool | 成功 `true`；失败 `false` | 冻结 |
| `error` | string | 失败原因；`ok=false` 时给出 | 冻结 |
| `offline` | bool | `true` 表示连不上社区；来源进入 20 秒冷却，见第 5 节 | 冻结 |
| `name` | string | `describe` 展示名 | 稳定(v1) |
| `version` | string | `describe` 插件版本 | 稳定(v1) |
| `capabilities` | string[] | `describe` 声明的能力 | 稳定(v1) |
| `models` | Model[] | `search` 结果 | 冻结 |
| `total` | int64 | `search` 总数；拿不到返回本页条数 | 冻结 |
| `files` | File[] | `files` 结果 | 冻结 |
| `url` | string | `resolve` 直链 | 冻结 |
| `headers` | object | `resolve` 请求头 | 冻结 |
| `size` | int64 | `resolve` 文件大小（仅用于进度显示） | 冻结 |
| `detail` / `siblings` / `logo` | object / Sibling[] / string | `detail` 详情、`siblings` 同族版本、`logo` 发布方图标 | 稳定(v1) |
| `data` | any | 自定义动作返回内容，平台原样交给调用方 | 稳定(v1) |

### 3.3 帧判定与输出上限

- **最终响应判定**：一行带 `ok` 字段即最终响应；旧写法（只有 `error`、没有 `ok`）也认，但该行带 `level` / `time` / `ts` / `msg` 任一日志特征键时按日志行跳过。
- 带非空 `host` 字段的行是平台回调帧，不是响应（见第 4 节）。
- 单行上限 16 MB；单次调用 stdout 总量上限 64 MB；stderr 只保留前 64 KB。
- 日志写到 stderr；混进 stdout 的非结果行会被跳过，但可能触发「输出的不是合法 JSON」类失败。
- 请求/响应均为 UTF-8 单个 JSON 对象，不带 BOM。
- 稳定性：冻结（行协议与上限）。

### 3.4 平台回调帧（插件 → 平台，stdout 一行）

| 帧 | 字段 | 说明 | 稳定性 |
| --- | --- | --- | --- |
| `HostFrame`（请求） | `v` | 平台协议版本，当前为 `1` | 冻结 |
| | `id` | 调用标识，由插件侧自增（`h1`、`h2`…） | 冻结 |
| | `host` | 平台方法名，见第 4 节白名单 | 冻结 |
| | `params` | 方法参数对象，可省略 | 冻结 |
| `HostReply`（回复） | `v` | 平台协议版本 | 冻结 |
| | `id` | 与请求帧 `id` 匹配 | 冻结 |
| | `ok` | 成功 `true` | 冻结 |
| | `result` | 方法结果，结构见第 4 节 | 冻结 |
| | `error` | 失败时的结构化错误，见第 5 节 | 冻结 |

- 一条管道上严格一问一答：`HostClient.Call` 内部用 mutex 串行化，帧发出后在同一 reader 上等对应回复；**不要并发调用，不要在一次 Call 未返回前发起第二次**。
- 回复不是合法 JSON 或通道提前关闭属于通道损坏，插件应放弃本次调用。
- 稳定性：冻结。

### 3.5 载荷结构

**Model**（`models` 条目）：`id`（`组织/模型`）、`display_name`、`description`、`downloads`、`likes`、`license`、`tasks`、`tags`、`file_size`、`params`、`gated`、`private`、`family`（聚合键；留空由平台按 `id` 归并）。

**File**（`files` 条目）：`path`（路径）、`name`（文件名）、`size`（int64）、`is_lfs`（bool）、`sha256`（string）。

**Sibling**：`repo`、`gguf`（bool）、`downloads`（int64）、`tasks`（string[]）。

**Job**（下载任务状态）：`id`、`source`、`repo`、`file`、`dest`、`done`、`total`、`state`（`running` / `done` / `failed` / `canceled`）、`err`、`started_at`、`sha256`。

## 4. 平台能力白名单

不在白名单内的方法一律回 `UNSUPPORTED`，不能当成参数错误或内部错误。来源由平台注入为「当前插件」，插件指定不了别的来源；任务只能查到、取消到自己发起的。

| 方法 | params | result | 边界与语义 | 稳定性 |
| --- | --- | --- | --- | --- |
| `download.enqueue` | `repo`、`file`、`dest?`、`size?`、`sha256?` | `{ "id": "<dl…>" }` | `repo` / `file` 必填；`dest` 为下载目录内相对路径，留空按仓库名建子目录；`dest` 不能是绝对路径、不能含 `..` 段、不能含冒号；落盘必须在下载目录内。**下载由平台完成**，插件不落盘、不做断点续传 | 冻结 |
| `download.status` | `{ "id": "<job>" }` | Job 快照 | 只能查本插件发起的任务；不存在或属别家任务回 `NOT_FOUND` | 稳定(v1) |
| `download.list` | 无 | `{ "jobs": Job[] }` | 只列本插件发起的任务 | 稳定(v1) |
| `download.cancel` | `{ "id": "<job>" }` | `{}` | 只能取消本插件发起的任务；任务不存在回 `NOT_FOUND` | 稳定(v1) |
| `log.write` | `level`、`msg`、`fields?` | `{}` | `msg` 必填；级别收敛为 `debug` / `warn` / `error` / `info`；字段名属凭据（`token` / `key` / `apikey` / `secret` / `password` / `passwd` / `credential` / `auth`）的值由平台统一打码，插件无需自行处理 | 稳定(v1) |
| `notify` | `level`、`text` | `{}` | `text` 必填；每插件每分钟 10 条，超限回 `RATE_LIMITED`（带 `retry_after`） | 稳定(v1) |
| `progress.report` | `phase`、`done`、`total` | `{}` | `phase` 留空按 `working`；`total` 为 0 表示总量未知，只报 `done` | 稳定(v1) |
| `config.get` | 无 | `map[string]string` | 只返回本插件自己声明过的配置项，读不到别家的 | 稳定(v1) |
| `secret.get` | `{ "key": "<键>" }` | `{ "value": "<值>" }` | 只返回本插件清单里声明过的键；未声明回 `NOT_FOUND`；键名查找忽略大小写；`token` 另由插件单令牌字段兜底 | 稳定(v1) |

## 5. 错误码与平台处理

错误码是固定集合，插件按码分支，不要解析 message；新增码需同时改两边与本文档。

| 码 | 语义 | 平台是否建议重试 | 授权提示 | 来源是否标离线 | 影响范围 |
| --- | --- | --- | --- | --- | --- |
| `UNSUPPORTED` | 方法不在白名单，或能力未声明 | 否 | 否 | 否 | 仅本次调用 |
| `BAD_PARAMS` | 参数缺失、类型非法、路径越界等 | 否 | 否 | 否 | 仅本次调用 |
| `AUTH_REQUIRED` | 凭据缺失（预留） | 否 | 引导填写令牌 | 否 | 仅本次调用；本期平台通道尚未产生此码 |
| `AUTH_EXPIRED` | 凭据过期（预留） | 否 | 引导重新填写令牌 | 否 | 仅本次调用；本期平台通道尚未产生此码 |
| `RATE_LIMITED` | 触发频率限制；`retry_after` 为需等待秒数 | 是（`retry=true`） | 否 | 否 | 仅本次调用，按 `retry_after` 退避 |
| `NOT_FOUND` | 任务、配置键等不存在 | 否 | 否 | 否 | 仅本次调用 |
| `UPSTREAM` | 上游社区临时失败（预留） | 是（`retry=true`） | 否 | 否 | 仅本次调用 |
| `TIMEOUT` | 上游或通道超时（预留） | 是（`retry=true`） | 否 | 否 | 仅本次调用 |
| `INTERNAL` | 平台内部错误或平台配置不可用 | 否 | 否 | 否 | 仅本次调用 |

补充规则：

- `HostError` 结构为 `{ "code", "message", "retry", "retry_after"? }`；`retry_after` 只在 `RATE_LIMITED` 出现，单位秒。
- **离线标记不由平台错误码产生**：来源是否离线看插件最终响应的 `offline` 字段。`offline=true` 时平台记一次网络失败，来源进入 20 秒冷却并带离线原因；普通业务错误（仓库不存在、无权限、文件未找到）不要置 `offline`。
- 成功一次即清掉离线冷却。
- 稳定性：冻结（错误码集合与结构）。

## 6. 能力协商

### 6.1 声明什么才调什么

- `describe` 响应的 `capabilities` 是能力清单；平台只放行清单里声明过的动作，未声明的调用在起进程前拒绝。
- 平台认识的内置能力：`search`、`files`、`resolve`、`detail`、`siblings`、`logo`；其余动作名（如 `bulk`）作为自定义动作转发，平台不解释其参数与结果。
- 没声明能力清单的老插件：按「至少支持检索」放行，由插件自己在响应里报不支持。
- 能力名在比对前归一为小写、去首尾空白。

### 6.2 平台操作

内置操作与请求/响应字段见 3.1、3.2：`describe`（探测）、`search` / `files` / `resolve`（冻结）、`detail` / `siblings` / `logo`（可选，稳定(v1)）；其余动作走自定义 `args` → `data`。

### 6.3 自定义动作 HTTP 入口

`POST /api/hub/plugins/{id}/op`，请求体 `{"op":"<动作名>", …其余字段原样作为 args 传给插件}`。来源归属由平台注入，插件不能指定别的来源。

成功 `200 {"ok":true,"data":<插件返回的 data>}`；插件未返回 `data` 时，响应里的 `data` 字段退回本次完整响应体。`400`：`op` 为空 / 未声明能力 / 请求体非法 JSON；`404`：无此插件；`409`：未加载（带原因）；`501`：不接受自定义动作；`502`：执行失败。

界面按来源 `capable` 列表决定入口：声明了 `bulk`，仓库详情页才出现「全部下载」按钮；平台不硬编码任何社区。

### 6.4 `bulk`（全部下载，示例自定义动作）

- args：`{ "repo": "<组织/模型>", "files"?: ["<文件路径>", …] }`；`files` 省略表示仓库全部文件。
- 逐个文件调平台 `download.enqueue`；单个文件失败不影响其余。
- `data`：

```json
{
  "repo": "org/repo",
  "total": 12,
  "submitted": 10,
  "jobs": [{ "file": "model-Q4_K_M.gguf", "id": "dl…" }],
  "errors": [{ "file": "broken.bin", "error": "…" }]
}
```

## 7. kind 与页面归属

| kind | 行为 | 是否起进程 | 稳定性 |
| --- | --- | --- | --- |
| `repo-container` | 只读清单拿 `name` / `version` / `ui.layout` / `page`，代表平台上的一个页面；页面可以由包里带（见 7.1）；没有容器就没有对应仓库页，来源装着也不显示 | 否 | 稳定(v1) |
| `repo-source` | 一个模型库来源，按 `container` 挂到某个容器下；容器缺失或未加载时，设置页照常列出、参数可改，但页面不渲染；可自带结果视图（见 7.2） | 是 | 稳定(v1) |
| `app` | 预留，独立应用形态，本期不落地 | 预留 | 实验 |

- 容器描述 `ContainerInfo`：`id`、`name`、`layout`、`page`（是否自带页面）、`loaded`、`error`；缺省 layout 为 `hub`。
- 来源描述 `SourceInfo`：`id`、`name`、`kind`、`container`、`ui_mode`、`enabled`、`loaded`、`capable`、`offline`、`offline_msg`、`contributes`、`view`、`error`。
- `ui.mode=custom` 为实验：包可安装、配置可改，但本期不加载，来源/容器带未加载原因。
- 容器与来源通过 `container` 字段按 id 关联；`ui.layout` 只决定容器页面用哪种渲染。

### 7.1 容器自带页面

清单字段 `page` 指向包内的一个 `.html` 片段（相对路径，≤512 KB）。平台把这段 HTML 挂进
`/p/hub` 的挂载点，页面脚本照常调平台接口；取页面的接口是 `GET /api/hub/page?container=<id>`，
返回 `{"id": ..., "page": "<html>"}`，容器未加载或没有页面时 404。

页面里可用的接口就是 `http-api.md` 里的 `/api/hub/*`；平台另外给几个只读助手
（`t` / `esc` / `fmtNum` / `relTime` / `capTags` / `famLabel`）。页面不直接连来源进程。

### 7.2 来源自带视图

来源包内放 `view/view.js`，定义 `renderItem(rep, group)` 返回一行结果主列的 HTML；
平台从 `GET /api/hub/view/<id>/view.js` 取它，取不到就用容器缺省样式。
`rep` 与 `group` 就是检索结果里的仓库对象与同族分组，视图只读不改。

## 8. 版本与兼容

- 插件协议版本：请求帧 `v`，当前 `pluginProtocol = 1`；平台回调帧 `v`，当前 `HostProtocol = 1`，两者各记各的。
- 协议主版本不兼容即拒绝；在同一主版本内新增可选字段不算破坏。
- 冻结清单：帧格式、错误码、`search` / `files` / `resolve`、`download.enqueue`。
- 实验清单：serve 常驻进程、`ui.mode=custom`、`app` 形态。
- `classify`：预留：模型分类器能力，接入后再补协议。

## 9. 最小示例与调试

### 9.1 Go 插件（一行 main）

```go
package main

import (
	"os"
	"unionstudio-engine/internal/hub"
)

func main() {
	hub.ServePlugin(yourSource{}, os.Stdin, os.Stdout)
}
```

需要调平台的来源实现 `HostCarrier`（`SetHostClient(*hub.HostClient)`）；带自定义动作的来源实现 `OpHandler`（`HandleOp`）与 `OpCapper`（`OpCaps`）。

### 9.2 最小 JSON 交互

请求：

```json
{ "v": 1, "op": "search", "query": "qwen", "page": 1, "size": 30 }
```

成功响应：

```json
{ "ok": true, "total": 1, "models": [{ "id": "org/repo", "display_name": "Repo" }] }
```

失败返回 `{ "ok": false, "error": "…", "offline": false }`；`offline` 语义见第 5 节。

### 9.3 本地调试

插件是普通命令行程序，可脱离平台手打一行请求验证：

```
echo {"v":1,"op":"describe"} | ./your-plugin
```

- 返回一行 JSON 即协议已通；异常栈打到 stderr，平台会把 stderr 摘要作为失败原因显示。
- 常见报错：

| 现象 | 排查方向 |
| --- | --- |
| 无法启动 | `entry` / 命令路径写错，或解释器不在 PATH；包形态下 `entry` 必须指向包内真实存在的文件 |
| 异常退出 | 看设置页显示的 stderr；先让程序把异常转成一行 `{"ok":false,"error":"…"}` |
| 输出的不是合法 JSON | stdout 混进了日志或打印；日志改到 stderr |
| 超时 | 单次调用超过 `timeout_sec`；先减小检索 `size`，排查上游接口耗时 |
| 装上但页面没有 | 设置页卡片状态：停用不加载；`describe` 失败会显示原因；来源所挂容器未加载时页面不渲染 |
