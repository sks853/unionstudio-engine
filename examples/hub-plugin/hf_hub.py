#!/usr/bin/env python3
"""Hugging Face 模型库插件。

只用标准库（urllib），不需要装任何依赖。
国内网络访问不了 huggingface.co 时，把 hf-mirror.com 之类的镜像地址填进
环境变量 HF_ENDPOINT，插件会把所有请求打到镜像上。

在 USE 设置页登记：
    标识    huggingface
    显示名  Hugging Face
    命令    python
    参数    <本文件的绝对路径>
    令牌    需要访问私有仓库时填（会通过 HUB_TOKEN 传进来）

能力：
    search / files / resolve / detail / siblings / logo 全部实现。
"""

import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

BASE = (os.environ.get("HF_ENDPOINT") or "https://huggingface.co").rstrip("/")
TOKEN = os.environ.get("HUB_TOKEN") or ""
TIMEOUT = 20


def api(path, query=None, raw=False):
    url = BASE + path
    if query:
        url += "?" + urllib.parse.urlencode(query)
    req = urllib.request.Request(url)
    if TOKEN:
        req.add_header("Authorization", "Bearer " + TOKEN)
    req.add_header("User-Agent", "UnionStudioEngine-hub-plugin")
    with urllib.request.urlopen(req, timeout=TIMEOUT) as r:
        body = r.read()
        if raw:
            return body.decode("utf-8", "replace")
        return json.loads(body)


def to_model(m):
    card = m.get("cardData") or {}
    tasks = []
    if m.get("pipeline_tag"):
        tasks.append(m["pipeline_tag"])
    return {
        "id": m.get("id") or m.get("modelId") or "",
        "display_name": (m.get("id") or "").split("/")[-1],
        "description": "",
        "downloads": m.get("downloads") or 0,
        "likes": m.get("likes") or 0,
        "license": card.get("license") or "",
        "tasks": tasks,
        "tags": m.get("tags") or [],
        "file_size": 0,
        "private": bool(m.get("private")),
        "gated": bool(m.get("gated")),
    }


def handle(req):
    op = req.get("op")

    if op == "describe":
        return {
            "ok": True,
            "name": "Hugging Face",
            "version": "1.0",
            "capabilities": ["search", "files", "resolve", "detail", "siblings", "logo"],
        }

    if op == "search":
        q = req.get("query") or ""
        size = req.get("size") or 30
        data = api("/api/models", {"search": q, "limit": size, "full": "true"})
        models = [to_model(m) for m in data]
        # 这个接口不返回总数，用本页条数兜底：界面上的「命中 N」够用了。
        return {"ok": True, "models": models, "total": len(models)}

    if op == "files":
        repo = req.get("repo") or ""
        data = api("/api/models/%s/tree/main" % repo, {"recursive": "true"})
        files = []
        for f in data:
            if f.get("type") != "file":
                continue
            files.append({
                "path": f.get("path") or "",
                "name": (f.get("path") or "").split("/")[-1],
                "size": f.get("size") or 0,
                "is_lfs": bool((f.get("lfs") or {}).get("oid")),
                "sha256": (f.get("lfs") or {}).get("oid") or "",
            })
        return {"ok": True, "files": files}

    if op == "resolve":
        repo = req.get("repo") or ""
        file = req.get("file") or ""
        url = "%s/%s/resolve/main/%s" % (BASE, repo, urllib.parse.quote(file))
        headers = {}
        if TOKEN:
            headers["Authorization"] = "Bearer " + TOKEN
        return {"ok": True, "url": url, "headers": headers}

    if op == "detail":
        repo = req.get("repo") or ""
        m = api("/api/models/%s" % repo, {"full": "true"})
        card = m.get("cardData") or {}
        detail = to_model(m)
        detail.update({
            "repo": repo,
            "description": card.get("summary") or m.get("description") or "",
            "homepage": "%s/%s" % (BASE, repo),
            "tasks": [m["pipeline_tag"]] if m.get("pipeline_tag") else [],
            "format": "GGUF" if any("gguf" in str(t).lower() for t in (m.get("tags") or [])) else "",
        })
        return {"ok": True, "detail": detail}

    if op == "siblings":
        # Hugging Face 没有「同族仓库」这个概念，返回空列表即可。
        return {"ok": True, "siblings": []}

    if op == "logo":
        owner = req.get("owner") or ""
        return {"ok": True, "logo": "%s/%s/avatar" % (BASE, owner)}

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

    try:
        resp = handle(req)
    except urllib.error.HTTPError as e:
        # 404 是仓库不存在（不是网络问题）；其余状态码按离线处理，
        # 让界面提示「稍后再试」而不是把它当成业务错误。
        offline = e.code >= 500
        print(json.dumps({"ok": False, "error": "HTTP %d" % e.code, "offline": offline}))
        return
    except urllib.error.URLError as e:
        print(json.dumps({"ok": False, "error": str(e.reason), "offline": True}))
        return
    except Exception as e:  # noqa: BLE001
        import traceback

        traceback.print_exc(file=sys.stderr)
        print(json.dumps({"ok": False, "error": str(e)}))
        return

    print(json.dumps(resp, ensure_ascii=False))


if __name__ == "__main__":
    main()