# 模型社区插件接口

USE 的模型仓库页可以接入任意模型社区。魔塔（ModelScope）是随程序发布的第一个插件，
Hugging Face、公司私有仓库、内部制品库同样以**插件**的形式挂进来——它们之间没有内置与
外部的区别，魔塔也不享有特权：删掉它，仓库页就没有来源了。

平台只负责三件事：调用插件、展示结果、把文件下到本地。社区之间的差异（接口长什么样、
怎么鉴权、怎么列文件）全部由插件承担，所以接一个新社区不需要改 USE、不需要重新编译。

## 为什么是子进程

插件不是动态库，而是一个**可执行程序**：每次请求起一个进程，读一行 JSON，写一行 JSON，然后退出。

这样换来三件事：

- 任何语言都能写，Python、Go、Node、Rust 都行，不需要和 USE 的 Go 版本、编译器对齐；
- 插件崩溃只死它自己那一次调用，带不崩 USE；
- 插件可以单独发版、单独替换，离线环境把文件拷过去就能用。

代价是每次调用有一次进程启动开销（解释型语言约几十到几百毫秒）。检索、列文件、取下载地址
都是低频操作，这个开销可以接受；下载本身不经过插件，见下文。

## 在 USE 里登记

设置页「模型社区插件」填一条即可，保存后立即生效，仓库页的来源下拉里就会出现它。

对应的配置文件字段：

```json
{
  "hub_default": "modelscope",
  "hub_plugins": [
    {
      "id": "huggingface",
      "name": "Hugging Face",
      "command": "python",
      "args": ["plugins/hf_hub.py"],
      "env": { "HF_ENDPOINT": "https://another-host" },
      "token": "",
      "timeout_sec": 30,
      "disabled": false
    }
  ]
}
```

| 字段 | 说明 |
| --- | --- |
| `id` | 来源标识，只能用字母、数字、`_`、`-`；会出现在接口参数里 |
| `name` | 界面展示名；留空就用插件 `describe` 返回的名字 |
| `command` | 要执行的程序；解释型语言写解释器，脚本路径放进 `args` |
| `args` | 参数数组，原样传给进程 |
| `env` | 追加的环境变量，与系统环境合并 |
| `token` | 插件凭据，以 `HUB_TOKEN` 环境变量传给进程；界面和接口里都是打码显示 |
| `timeout_sec` | 单次调用超时，默认 30 秒，最大 600 秒 |
| `disabled` | 置 true 保留配置但不加载，方便临时停用 |

`hub_default` 指默认来源；留空或指向不存在的来源时置空，由界面选中列表里的第一个。

## 协议

平台每次调用启动一个新进程：

1. 向 stdin 写入**一行** JSON 请求，然后关闭 stdin；
2. 从 stdout 读**一行** JSON 响应；
3. 进程以 0 退出。退出码非 0 时，stderr 的内容会当作失败原因显示在界面上。

约定：

- 请求和响应都必须是单个 JSON 对象，UTF-8 编码，不要带 BOM；
- 除响应之外不要往 stdout 打日志，要打就打到 stderr；
- 单次输出上限 16 MB，stderr 只保留前 64 KB。

### 请求

```json
{ "v": 1, "op": "search", "query": "qwen", "page": 1, "size": 30 }
```

| 字段 | 出现在 | 说明 |
| --- | --- | --- |
| `v` | 全部 | 协议版本，当前为 `1` |
| `op` | 全部 | `describe` / `search` / `files` / `resolve` / `detail` / `siblings` / `logo` |
| `query` `page` `size` | `search` | 关键词与分页；`size` 是平台给出的建议值，插件可以自行收敛 |
| `repo` | `files` `resolve` `detail` `siblings` | 仓库标识，格式由插件自己定义（魔塔是 `组织/模型`） |
| `file` | `resolve` | 仓库内文件路径 |
| `owner` | `logo` | 发布方 |

### 响应

成功时 `ok` 为 true，失败时 `ok` 为 false 并带上 `error`。

```json
{ "ok": true, "models": [], "total": 0 }
```

失败：

```json
{ "ok": false, "error": "仓库不存在", "offline": false }
```

`offline` 为 true 表示**连不上**（DNS 失败、连接超时、5xx）。平台据此把来源标成离线并进入
20 秒冷却，界面提示「稍后再试」而不是把一段网络错误甩给用户。业务错误（仓库不存在、
无权限、文件没找到）不要置 `offline`。

### describe

平台加载来源时先调一次，用来确认插件能跑、拿到它支持哪些操作。

```json
{ "ok": true, "name": "Hugging Face", "version": "1.0",
  "capabilities": ["search", "files", "resolve", "detail", "siblings", "logo"] }
```

`capabilities` 里没写的能力，平台不会调用。`search`、`files`、`resolve` 是基础能力；
`detail`、`siblings`、`logo` 可选，缺了只影响详情页的增强展示（描述、同族版本、发布方图标），
检索和下载照常可用。

`describe` 失败不会阻止其它来源工作：这个插件会带着失败原因显示在设置页里，改好配置保存即可。

### search

```json
{ "ok": true, "total": 1240, "models": [
  { "id": "org/repo", "display_name": "Repo", "description": "…",
    "downloads": 1000, "likes": 10, "license": "apache-2.0",
    "tasks": ["text-generation"], "tags": ["gguf"], "file_size": 0,
    "params": 0, "gated": false, "private": false }
] }
```

`total` 拿不到时返回本页条数即可。`family` 留空时平台按 `id` 自己聚合同族仓库。

### files

```json
{ "ok": true, "files": [
  { "path": "Q4_K_M/model.gguf", "name": "model.gguf", "size": 4194304,
    "is_lfs": true, "sha256": "" }
] }
```

### resolve

把「仓库 + 文件」换成一个可以直接 HTTP GET 的地址，以及必要的请求头。

```json
{ "ok": true, "url": "https://another-host/org/repo/resolve/main/model.gguf",
  "headers": { "Authorization": "Bearer …" }, "size": 4194304 }
```

**下载由平台完成**：它自己发请求、跟随重定向、写 `.part` 文件、断点续传、报进度。
插件不需要落盘，也不要自己下载。带上 `size` 能让进度条在开始时就显示总量。

## 私有仓库怎么接

私有仓库和公开社区没有区别，只是多一步鉴权：

1. 把访问凭据填在插件配置的 `token` 里，插件通过环境变量 `HUB_TOKEN` 读到；不要把凭据写进代码；
2. `search` / `files` / `resolve` 的请求里带上凭据（`Authorization`、`X-Api-Key` 等，取决于你的系统）；
3. `resolve` 返回的 `headers` 里也可以带凭据，平台下载时会原样附加。

一个最小的私有仓库插件只需要实现三个操作：

```python
def handle(req):
    op = req.get("op")
    if op == "describe":
        return {"ok": True, "name": "内部模型库", "capabilities": ["search", "files", "resolve"]}
    if op == "search":
        return {"ok": True, "models": search_internal(req["query"]), "total": 1}
    if op == "files":
        return {"ok": True, "files": list_files(req["repo"])}
    if op == "resolve":
        # 返回带鉴权的直链，剩下的事交给 USE
        return {"ok": True, "url": direct_url(req["repo"], req["file"]),
                "headers": {"Authorization": "Bearer " + os.environ.get("HUB_TOKEN", "")}}
```

如果内网接口只接受会话登录（Cookie / 签名 URL），在插件里先换好一次，再把最终地址返回即可；
平台只在当前这次下载里使用它。

## 随程序发布的默认插件

`unionstudio-hub-modelscope` 是引擎包里一起发的可执行文件，就是魔塔社区的插件实现：

- 首次运行引擎时，它被自动写进 `hub_plugins`，标识 `modelscope`，`command` 只写文件名
  `unionstudio-hub-modelscope.exe`。平台先到引擎所在目录找这个文件，找不到再交给 PATH，
  所以整个目录搬到别的机器上不会失效；
- 之后配置里多了 `"hub_seeded": true`。用户删掉这个插件后不会被自动加回来——删一次、
  重启一次又冒出来，等于不给删；
- 想加回来：设置页新增一条，标识 `modelscope`（或别的名字）、命令填
  `unionstudio-hub-modelscope.exe`；
- 一个插件都没有时，仓库页的下拉显示「没有可用来源」，搜索输入框与按钮禁用，主体提示去
  设置里添加插件。本地模型、运行时、实例管理完全不受影响。

配套地，仓库页原来那个「访问令牌」输入框已经去掉：魔塔的令牌现在就是它那条插件记录的
令牌，填在设置页里，统一走 `HUB_TOKEN`。旧配置里的 `modelscope_token` 在读取时会自动搬到
`modelscope` 这条插件记录上。

## 用 Go 写插件

Go 写的插件不需要自己拼协议，直接复用引擎里的实现：

```go
package main

import (
	"os"

	"unionstudio-engine/internal/hub"
)

func main() {
	// hub.New 返回魔塔来源；换成自己实现的 Source 就是自己的社区。
	hub.ServePlugin(hub.New(os.Getenv("HUB_TOKEN")), os.Stdin, os.Stdout)
}
```

`hub.ServePlugin` 做三件事：读一行请求、按操作调 `Source`、写一行响应。一个 `Source`
只需要实现检索、列文件、取直链；实现了 `Detailer`（详情、同族、图标）就自动上报这三项
可选能力。上面的 `cmd/hub-modelscope` 就是这么写成的，二十行。

## 调试

插件本身是一个普通的命令行程序，可以脱离 USE 直接试：

```
echo {"v":1,"op":"describe"} | python demo_hub.py
```

返回一行 JSON 就说明协议通了。常见问题：

| 现象 | 原因 |
| --- | --- |
| 插件无法启动 | `command` 写错，或者解释器不在 PATH 里 |
| 插件异常退出 | 进程非 0 退出，看设置页显示的 stderr 内容 |
| 输出的不是合法 JSON | stdout 里混进了日志，把日志改到 stderr |
| 插件超时 | 单次调用超过了 `timeout_sec`；检索接口太慢就先减少 `size` |

## 现成的例子

- `examples/hub-plugin/demo_hub.py`：不联网的假数据插件，用来验证加载链路；
- `examples/hub-plugin/hf_hub.py`：Hugging Face 真实接入，只用标准库，支持镜像地址。

两个都是单文件，复制出去改几行就能变成自己的社区插件。