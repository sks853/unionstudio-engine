# 模型社区插件接口

USE 的模型仓库页可以接入任意模型社区。魔塔（ModelScope）是随程序发布的第一个插件，
Hugging Face、公司私有仓库、内部制品库同样以**插件**的形式挂进来——它们之间没有内置与
外部的区别，魔塔也不享有特权：删掉它，仓库页就没有来源了。

平台只负责三件事：调用插件、展示结果、把文件下到本地。社区之间的差异（接口长什么样、
怎么鉴权、怎么列文件）全部由插件承担，所以接一个新社区不需要改 USE、不需要重新编译。

插件以**插件包**的形式安装：一个 zip，里面放可执行文件和一份 `plugin.json` 清单。清单说明
这个插件叫什么、怎么启动、需要用户填哪些参数；设置页上传即装，参数面板按清单渲染。

仓库页按来源分面板：每个插件一个标签，各自的检索词、结果、选中的仓库、滚动位置互相独立，
切走再切回来还是原来那一页。加载失败的插件也留着标签，点开就能看到失败原因；插件全部移除后，
仓库页只剩「没有可用来源」。

## 为什么是子进程

插件不是动态库，而是一个**可执行程序**：每次请求起一个进程，读一行 JSON，写一行 JSON，然后退出。

这样换来三件事：

- 任何语言都能写，Python、Go、Node、Rust 都行，不需要和 USE 的 Go 版本、编译器对齐；
- 插件崩溃只死它自己那一次调用，带不崩 USE；
- 插件可以单独发版、单独替换，离线环境把文件拷过去就能用。

代价是每次调用有一次进程启动开销（解释型语言约几十到几百毫秒）。检索、列文件、取下载地址
都是低频操作，这个开销可以接受；下载本身不经过插件，见下文。

## 安装插件包

设置页「模型仓库插件」→「安装插件…」，选一个或多个 `.zip`，装完立即生效，仓库页的标签条上
就多一块面板。

包里必须有 `plugin.json`，其余布局随意：清单在根目录可以，外面多套一层目录（压缩时手滑把
文件夹一起打进去）也可以——平台找层级最浅的那份清单，只解压清单所在目录里的内容，包外面
夹带的说明书、密钥不会被铺进来。

解压位置跟着配置文件走：`<配置文件所在目录>/plugins/<id>/`。搬机器时把 `plugins/` 和
`config.json` 一起拷过去就行，配置里存的是相对路径。

安装是「先解到同一盘上的临时目录、全部成功再换名覆盖」：装到一半失败不会留下残缺插件，
升级失败也不会把还能用的旧版本弄丢。同一个 `id` 再装一次就是升级，已填的参数与停用状态
原样保留。

一次选了多个包时，某个包有问题只影响它自己，其余照装，失败原因按文件名逐条回显。

| 限制 | 值 | 为什么 |
| --- | --- | --- |
| 包内文件数 | 2000 | 防解压炸弹 |
| 解压后总大小 | 512 MB | 模型社区插件是几十 MB 量级，够了 |
| 清单大小 | 1 MB | 清单只放元信息，不该塞数据 |
| `entry` | 包内相对路径 | 不许指到包外面去 |

## 插件包长什么样

```
unionstudio-hub-modelscope-1.0.0.zip
├── plugin.json
└── unionstudio-hub-modelscope.exe
```

`plugin.json`：

```json
{
  "id": "modelscope",
  "name": "魔塔社区",
  "version": "1.0.0",
  "description": "在魔塔社区（ModelScope）检索 GGUF 模型，查看仓库文件并下载到模型目录。",
  "entry": "unionstudio-hub-modelscope.exe",
  "timeout_sec": 30,
  "capabilities": ["search", "files", "resolve", "detail", "siblings", "logo"],
  "config": [
    {
      "key": "token",
      "label": "访问令牌",
      "type": "password",
      "placeholder": "可留空",
      "hint": "只有私有仓库需要。"
    }
  ]
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `id` | 是 | 插件标识，只能用字母、数字、`_`、`-`；决定解压目录名，也出现在接口参数里 |
| `name` | 是 | 界面展示名 |
| `version` | 否 | 显示在插件卡片上，便于确认装的是哪一版 |
| `description` | 否 | 卡片上的一句话说明 |
| `entry` | 是 | 包内可执行文件的相对路径，Windows 上写 `.exe` |
| `args` | 否 | 启动参数，原样传给进程 |
| `timeout_sec` | 否 | 单次调用超时，默认 30 秒，上限 600 秒 |
| `capabilities` | 否 | 声称支持的能力；缺省按 `search`/`files`/`resolve` 处理 |
| `config` | 否 | 需要用户填的参数，下一节 |

`config` 的每一项在设置页就是一个控件，平台不认识它的语义：

| 字段 | 说明 |
| --- | --- |
| `key` | 参数名，小写字母、数字、`_`；它就是环境变量名的一部分 |
| `label` | 控件标题，留空用 `key` |
| `type` | `text` / `password` / `number` / `bool` / `select`；写错按 `text` 处理 |
| `placeholder` `hint` | 输入提示与说明 |
| `required` | 只标一个 `*`，平台不拦空值，校验在插件里做 |
| `options` | `select` 的选项：`[{"value":"…","label":"…"}]`；没给选项会退回文本输入 |

## 参数怎么到插件手里

平台起进程时把 `config` 铺成环境变量，三个出口：

| 环境变量 | 内容 |
| --- | --- |
| `HUB_CFG_<KEY>` | 每个配置项一份，`KEY` 大写，例如 `token` → `HUB_CFG_TOKEN` |
| `HUB_CONFIG` | 全部配置项的 JSON，有嵌套或需要整体处理时用 |
| `HUB_TOKEN` | `token` 项另给一份，各家社区最普遍的就是这一个参数 |

设置页里凭据类字段（名字含 `token` / `key` / `secret` / `password` 等）只显示末四位，形如
`***a1b2`；输入框留空或原样回传这个打码值都表示「沿用原值」，改别的参数不会把已经填好的
令牌抹掉。每个插件卡片上还有「设置」（编辑参数）、「停用 / 启用」、「移除」三个动作：
停用只改一个标志、保留目录和参数；移除先从配置里摘掉再删 `plugins/` 下的目录，配置里写了
绝对路径也不会顺着它删别处。

## 老写法：不打包也能接

直接写一条命令的路径仍然可用，适合临时试一个脚本。代价是没有清单，也就没有参数面板，
`token` 与 `env` 得手写；设置页也没有手工添加的入口，要自己写进 `config.json`。配置文件字段：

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
| `dir` `entry` | 插件包形态：目录相对配置文件所在目录，`entry` 是目录里的可执行文件 |
| `config` | 插件包形态：清单里声明的参数值，凭据也在其中 |
| `command` | 要执行的程序；老形态用，有 `dir` 时忽略 |
| `args` | 参数数组，原样传给进程 |
| `env` | 追加的环境变量，与系统环境合并 |
| `token` | 旧版单令牌字段，读取时并入 `config.token`，之后不再写 |
| `timeout_sec` | 单次调用超时，默认 30 秒，最大 600 秒 |
| `disabled` | 置 true 保留配置但不加载，方便临时停用 |

打包形态的条目在 `config.json` 里长这样，`dir` / `entry` 由安装或迁移写入，一般不用手改：

```json
{
  "id": "modelscope",
  "name": "魔塔社区",
  "dir": "plugins/modelscope",
  "entry": "unionstudio-hub-modelscope.exe",
  "config": { "token": "" },
  "timeout_sec": 30,
  "disabled": false
}
```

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

1. 在 `plugin.json` 的 `config` 里声明一个 `token` 项（`"type": "password"` 即可），用户在设置页填；
   插件从 `HUB_TOKEN`（或 `HUB_CFG_TOKEN`）读到它，不要把凭据写进代码或打进包里；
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

`unionstudio-hub-modelscope` 是引擎包里一起发、按插件包形态摆好的魔塔社区实现：

- 构建产物是 `plugins/modelscope/`：`unionstudio-hub-modelscope.exe` 加一份 `plugin.json`。
  它和第三方插件走完全相同的加载路径，参数面板同样由清单渲染，没有编进引擎的特权；
- 根目录仍留一份同名 exe：老配置里只写文件名 `unionstudio-hub-modelscope.exe` 的条目照样能跑。
  平台先到引擎所在目录找，找不到再交给 PATH，整个目录搬到别的机器上不会失效；
- 首次运行时把它写进 `hub_plugins`：目录里有清单就记成包形态（`dir` / `entry`），没有清单
  就退回命令形态。之后配置里多了 `"hub_seeded": true`，用户删掉它不会被自动加回来——
  删一次、重启一次又冒出来，等于不给删；
- 老配置里只写了 `command` 的条目，启动时会被认领到 `plugins/<id>/`（目录里有清单就补上
  `dir` / `entry` / 名字 / 超时），并回写一次 `config.json`。所以从旧版本升上来的配置也能
  直接用上参数面板，不用手工重建；
- 想加回来：把包重新装一次。设置页只列已装的插件，没有手工添加表单；老写法要自己写进
  `config.json` 的 `hub_plugins` 里，重启或保存设置后生效。
- 一个插件都没有时，仓库页只显示「没有可用来源」，搜索输入框与按钮禁用，主体提示去设置里
  添加插件。本地模型、运行时、实例管理完全不受影响。

配套地，仓库页原来那个「访问令牌」输入框已经去掉：魔塔的令牌就是它清单里声明的 `token` 项，
填在设置页里，统一走 `HUB_TOKEN`。旧配置里的 `modelscope_token` 与单令牌字段 `token` 在读取时
自动并入该项。

## 管理接口

设置页上的这些操作都走 HTTP 接口，脚本里也能用：

| 接口 | 用途 |
| --- | --- |
| `GET /api/hub/plugins` | 列出全部插件：清单元信息、加载状态与失败原因、参数定义、当前参数（凭据打码） |
| `POST /api/hub/plugins/install` | `multipart/form-data`，字段名 `file`，可带多个包；返回 `installed` 与 `failed` 两个数组 |
| `POST /api/hub/plugins/{id}/config` | 请求体 `{"config":{"token":"…"}}`；留空或回传打码值表示沿用原值 |
| `POST /api/hub/plugins/{id}/toggle` | 请求体 `{"disabled":true}` 停用，`false` 启用 |
| `DELETE /api/hub/plugins/{id}` | 从列表移除并删除插件目录（只删 `plugins/` 下的） |

装完或删完都会立即重建来源、重新探测，不需要重启。设置页保存其它字段时带
`POST /api/config?plugins=keep`：这次保存不碰插件列表，免得页面里那份旧快照把刚装好的插件
顶掉。完整字段见 [http-api.md](http-api.md)。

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
| 插件无法启动 | `entry` / `command` 写错，或者解释器不在 PATH 里；包形态下 `entry` 必须指到包里真实存在的文件 |
| 插件异常退出 | 进程非 0 退出，看设置页显示的 stderr 内容 |
| 输出的不是合法 JSON | stdout 里混进了日志，把日志改到 stderr |
| 插件超时 | 单次调用超过了 `timeout_sec`；检索接口太慢就先减少 `size` |
| 上传包报「包里没有 plugin.json」 | 清单文件名必须是 `plugin.json`，大小写敏感 |
| 上传包报 id 不合法 | `id` 只能用字母、数字、`_`、`-`，最多 64 个字符 |
| 装上了但仓库页没有 | 看设置页卡片状态：停用的不加载，`describe` 失败会显示原因 |

## 现成的例子

- `packaging/hub-modelscope/plugin.json`：随包魔塔插件的清单，可直接照抄成自己插件的骨架；
- `examples/hub-plugin/demo_hub.py`：不联网的假数据插件，用来验证加载链路；
- `examples/hub-plugin/hf_hub.py`：Hugging Face 真实接入，只用标准库，支持镜像地址。

两个脚本都是单文件，套一个 `plugin.json` 打成 zip 就能装进 USE；也可以不打包，按老写法在
配置里直接写命令。