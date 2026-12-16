# 模型社区插件（入门与仓库）

USE 的模型仓库页通过插件接入任意模型社区：魔塔（ModelScope）是随程序发布的第一个插件，
Hugging Face、公司私有仓库、内部制品库同样以插件形式挂进来，内置与外部没有特权差别。
平台只负责调用插件、展示结果、把文件下到本地；社区之间的差异由插件承担，接新社区不需要改 USE、不需要重新编译。

> 协议契约（帧格式、请求/响应字段、平台能力、错误码、能力协商、版本兼容）统一见
> [plugin-api.md](plugin-api.md)，本文只讲打包、安装、仓库页归属与排查，不重复协议细节。

## 插件包长什么样

一个 zip，里面放清单 `plugin.json` 和可执行文件；清单在根目录或外层多套一层目录均可，
平台取层级最浅的那份清单，只解压清单所在目录里的内容。

```
unionstudio-hub-modelscope-1.0.0.zip
├── plugin.json
└── unionstudio-hub-modelscope.exe
```

最小清单：

```json
{
  "id": "modelscope",
  "name": "魔塔社区",
  "version": "1.0.0",
  "description": "检索模型、查看文件并下载到模型目录。",
  "entry": "unionstudio-hub-modelscope.exe",
  "kind": "repo-source",
  "requires": ["hub"],
  "container": "hub",
  "capabilities": ["search", "files", "resolve"],
  "config": [
    { "key": "token", "label": "访问令牌", "type": "password", "hint": "只有私有仓库需要。" }
  ]
}
```

- `id`：仅字母、数字、`_`、`-`，1–64 字符，决定解压目录名与接口参数。
- `entry`：包内可执行文件相对路径；`kind=repo-container`（页面容器）可省略。
- `kind`：`repo-source`（来源，缺省）/ `repo-container`（页面容器）/ `app`（预留）。
- `requires`：依赖的插件 id 列表。第二层（来源）写容器 id，容器没就绪就不加载它。
- 全部字段、校验规则与配置项控件类型见 [plugin-api.md](plugin-api.md) 第 1 节。
- 包内上限：2000 个文件、解压后 512 MB、清单 1 MB。

## 安装

**设置页安装（推荐）**：设置页「模型插件」→「安装插件…」，选一个或多个 `.zip`，
装完立即生效。一次选多个包时，某个包有问题只影响它自己，其余照装，失败原因按文件名逐条回显。
同一个 `id` 再装一次就是升级，已填参数与停用状态原样保留。

**手动放置**：把解压目录放到 `<配置文件所在目录>/plugins/<id>/`，并在配置的 `hub_plugins`
里登记 `dir` / `entry`（老写法见下文），保存设置或重启后生效。配置里存相对路径，
搬机器时把 `plugins/` 和配置文件一起拷过去即可。

每个插件卡片有「设置」（编辑参数）、「停用 / 启用」、「移除」：停用只改标志、保留目录与参数；
移除先从配置摘除再删 `plugins/` 下的目录，配置里写了绝对路径也不会顺着删别处。

## 仓库页：容器与来源

插件分两层，依赖只能从下往上：

- **第一层：容器**（`kind=repo-container`）代表平台上的一个页面，只读清单、不起进程。
  没有容器就没有对应仓库页。随包的 `hub`（模型仓库）就是这一层，清单里 `requires` 为空。
- **第二层：来源**（`kind=repo-source`）挂在容器下，用 `container` 指定挂载点，
  并在 `requires` 里列出依赖的第一层插件 id（魔搭写的是 `"requires": ["hub"]`）。
  容器没装、被停用或清单读不出来时，来源**不会起进程**：卡片上直接给原因
  「依赖的仓库容器没有就绪：模型仓库」，参数仍可改，把容器装回来并启用就自动恢复。
- 安装入口就在仓库页底部「模型插件」：先装容器，再装来源。
- 仓库页按来源分面板：每个插件一个标签，各自的检索词、结果、选中仓库、滚动位置互相独立。
  加载失败的插件也留着标签，点开能看到失败原因；一个插件都没有时页面显示空态。
- 详情页的「全部下载」只在来源声明了 `bulk` 能力时出现：一次把仓库文件全部提交到下载队列，
  任务在左下浮层里、可逐条取消，关掉浮层再打开状态仍在；未声明 `bulk` 就没有入口。args/data 见 [plugin-api.md](plugin-api.md) 6.4。
- 页面归属与来源描述的完整字段见 [plugin-api.md](plugin-api.md) 第 7 节。

来源与容器的当前状态由 `GET /api/hub/sources` 返回：`containers`（容器列表）、
`sources`（来源列表，带 `loaded` / `capable` / `offline` / `view` / `error`）、`default`（默认来源）。

### 页面由容器提供

仓库页的正文属于容器，不在平台代码里。容器包内带一份页面，清单里写：

```json
{ "id": "hub", "kind": "repo-container", "page": "page.html" }
```

- 页面是一段 HTML 片段，平台把它挂到 `/p/hub` 的挂载点里，随后照常 `data-i18n` 走当前语言。
  换一个容器插件，这一页的版式就跟着换，平台不用改一行代码。
- 页面上能调用的是平台给的那几个接口与助手（`/api/hub/*`、`t()`、`toast()` 等），
  取数一律走接口，不直连来源。
- 页面文件只认包内相对路径与 `.html`；超过 512 KB 不加载。没有 `page` 的容器用平台缺省布局。

### 结果区由来源提供（可选）

来源插件可以自带结果视图，让容器把结果行交给它画：

```
plugins/modelscope/
├── plugin.json
├── unionstudio-hub-modelscope.exe
└── view/view.js
```

`view/view.js` 定义一个 `renderItem(rep, group)`，返回一行结果主列的 HTML；
平台给的是只读助手 `esc` / `t` / `fmtNum` / `relTime` / `capTags` / `famLabel`。
行外层的点击、选中态、发布方头像由容器负责。带视图的来源在 `/api/hub/sources` 里带 `view: true`，
视图脚本从 `GET /api/hub/view/<id>/view.js` 取；没带视图的来源用容器缺省样式。

### 两个插件怎么通信

层次固定为「页面 → 平台 → 插件进程」：

1. 容器页面在浏览器里跑，只调平台接口；
2. 平台按 `source` 参数挑来源，把请求转成一次插件调用，走 stdin/stdout 帧（见 plugin-api.md）；
3. 插件进程返回 JSON，平台回给页面，容器再用来源视图（如有）画出来。

容器与来源之间没有直连通道：来源接触不到别的插件，也接触不到磁盘，下载和落盘都经平台。

## 参数与凭据

清单 `config` 里的每一项在设置页渲染成一个控件，平台不认识它的语义。配置项以环境变量
传给进程（`HUB_CFG_<KEY>` / `HUB_CONFIG` / `HUB_TOKEN`，见 plugin-api.md 第 1.4 节）。

凭据类字段（名字含 `token` / `key` / `secret` / `password` 等）只显示末四位，形如
`***a1b2`；输入框留空或原样回传打码值都表示沿用原值，改别的参数不会抹掉已填令牌。

接私有仓库：在 `config` 声明一个 `token` 项，在设置页填；插件从环境变量读到它，
在检索/列文件/取直链时带上凭据，鉴权头由 `resolve` 结果返回。凭据不要写进代码或打进包里。

## 老写法：不打包也能接

直接在配置文件 `hub_plugins` 里写命令，适合临时试脚本；没有清单也就没有参数面板。
条目字段：`id` / `name` / `command`（程序或解释器）/ `args`（原样传参）/ `env`（追加环境变量）/
`config`（参数值）/ `timeout_sec` / `disabled`；插件包形态用 `dir` / `entry`，有目录时优先走包形态。

## 管理接口

脚本里也可以直接调，完整字段见 [http-api.md](http-api.md)：

| 接口 | 用途 |
| --- | --- |
| `GET /api/hub/plugins` | 列出全部插件：元信息、加载状态、失败原因、参数定义与当前参数（凭据打码） |
| `POST /api/hub/plugins/install` | `multipart/form-data`，字段名 `file`，可带多个包 |
| `POST /api/hub/plugins/{id}/config` | 保存参数；留空或回传打码值表示沿用原值 |
| `POST /api/hub/plugins/{id}/toggle` | `{"disabled":true}` 停用，`false` 启用 |
| `POST /api/hub/plugins/{id}/op` | 把一次自定义动作转给插件执行（body `{op, …}`，只放行已加载且声明过的动作），细节见 [plugin-api.md](plugin-api.md) 6.3 |
| `DELETE /api/hub/plugins/{id}` | 移除插件并删除 `plugins/` 下目录 |

装完或删完立即重建来源、重新探测，不需要重启。

## 现成例子

- `packaging/hub-core`（容器）与 `packaging/hub-modelscope`（来源）：随包清单，可照抄骨架。
- `examples/hub-plugin/demo_hub.py`：不联网假数据插件；`examples/hub-plugin/hf_hub.py`：Hugging Face 接入示例。

## 常见故障

| 现象 | 排查方向 |
| --- | --- |
| 插件无法启动 | `entry` / 命令路径写错，或解释器不在 PATH；包形态下 `entry` 必须指向包内真实存在的文件 |
| 插件异常退出 | 看设置页显示的 stderr；先让程序把异常转成一行 JSON 失败响应，栈信息留给 stderr |
| 输出的不是合法 JSON | stdout 混进了日志或打印；日志改到 stderr |
| 插件超时 | 单次调用超过 `timeout_sec`；先减小检索页大小，排查上游接口耗时 |
| 安装被拒 | 清单文件名必须是 `plugin.json`；`id` 只能用字母、数字、`_`、`-`，最多 64 字符 |
| 装上了但仓库页没有 | 看设置页卡片：停用不加载，`describe` 失败会显示原因；再检查所挂容器是否已加载 |
| 私有仓库取不到文件 | 令牌未填或已过期；`resolve` 返回的鉴权头是否随下载请求带上 |
