#!/usr/bin/env python3
"""最小模型库插件示例。

它不联网，只返回固定数据，用来验证插件能不能被 USE 正确加载：
读一行 JSON 请求，写一行 JSON 响应，进程退出。

    python demo_hub.py            # 手动试：粘贴一行请求再回车

在 USE 设置页登记：
    标识    demo
    命令    python
    参数    <本文件的绝对路径>

协议说明见仓库 docs/hub-plugins.md。
"""

import json
import sys


MODELS = [
    {
        "id": "demo/tiny-chat-gguf",
        "display_name": "示例小模型",
        "description": "插件示例用的假模型，用来确认检索、文件列表和下载链路是通的。",
        "downloads": 1234,
        "likes": 56,
        "license": "apache-2.0",
        "tasks": ["text-generation"],
        "tags": ["gguf", "text-generation"],
        "file_size": 0,
    }
]

FILES = [
    {"path": "README.md", "name": "README.md", "size": 256},
    {"path": "tiny-q4_k_m.gguf", "name": "tiny-q4_k_m.gguf", "size": 0},
]


def handle(req):
    op = req.get("op")

    if op == "describe":
        return {
            "ok": True,
            "name": "示例社区",
            "version": "1.0",
            "capabilities": ["search", "files", "resolve"],
        }

    if op == "search":
        q = (req.get("query") or "").lower()
        hits = [m for m in MODELS if q in m["id"].lower() or q in m["display_name"].lower()]
        return {"ok": True, "models": hits, "total": len(hits)}

    if op == "files":
        return {"ok": True, "files": FILES}

    if op == "resolve":
        return {
            "ok": False,
            "error": "示例插件不提供真实下载地址；换成你自己的实现即可",
        }

    return {"ok": False, "error": "不支持的 op：%s" % op}


def main():
    line = sys.stdin.readline()
    if not line.strip():
        print(json.dumps({"ok": False, "error": "请求为空"}))
        return
    try:
        req = json.loads(line)
    except ValueError as e:
        print(json.dumps({"ok": False, "error": "请求不是合法 JSON：%s" % e}))
        return
    # 任何异常都要变成一行 JSON 返回，栈信息留给 stderr：
    # 平台会把 stderr 当失败原因显示，直接崩溃反而看不到有效信息。
    try:
        resp = handle(req)
    except Exception as e:  # noqa: BLE001
        import traceback

        traceback.print_exc(file=sys.stderr)
        resp = {"ok": False, "error": str(e)}
    print(json.dumps(resp, ensure_ascii=False))


if __name__ == "__main__":
    main()