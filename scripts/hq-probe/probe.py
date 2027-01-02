#!/usr/bin/env python3
"""總部 Jira 唯讀探測。只發送 GET，輸出去識別化的 Markdown 報告。

環境變數：
  JIRA_BASE_URL  例如 https://jira.example.com（可含 context path）
  JIRA_TOKEN     個人存取權杖（只從環境變數讀取）
  JIRA_PROJECTS  要探測的專案 key，逗號分隔
"""
import argparse
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

# 這些鍵的字串值描述資料型別或產品版本，不含使用者內容
SAFE_STRING_KEYS = {"type", "items", "system", "custom", "deploymentType", "version"}
PERMISSIONS = [
    "BROWSE_PROJECTS", "CREATE_ISSUES", "EDIT_ISSUES", "TRANSITION_ISSUES",
    "ADMINISTER_PROJECTS", "MODIFY_REPORTER", "ADD_COMMENTS", "CREATE_ATTACHMENTS",
    "WORK_ON_ISSUES", "LINK_ISSUES", "DELETE_ISSUES", "SCHEDULE_ISSUES", "MANAGE_SPRINTS_PERMISSION",
    "ASSIGN_ISSUES", "RESOLVE_ISSUES", "MANAGE_WATCHERS", "SET_ISSUE_SECURITY",
]
HIERARCHY_TYPES = {
    "com.pyxis.greenhopper.jira:gh-epic-link": "Epic Link",
    "com.atlassian.jpo:jpo-custom-field-parent": "Parent Link",
}


def redact(value, key=None):
    if isinstance(value, dict):
        return {k: redact(v, k) for k, v in value.items()}
    if isinstance(value, list):
        return [redact(v, key) for v in value[:2]]
    if value is None or isinstance(value, bool):
        return value
    if isinstance(value, (int, float)):
        return 0
    if key in SAFE_STRING_KEYS:
        return value
    if re.match(r"\d{4}-\d\d-\d\dT", value):
        return "<datetime>"
    return "<str>"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    """不跟隨轉址，避免把權杖送到其他主機。"""

    def redirect_request(self, *args, **kwargs):
        return None


class Client:
    def __init__(self, base_url, token, delay):
        self.base = base_url.rstrip("/")
        self.token = token
        self.delay = delay
        self.opener = urllib.request.build_opener(NoRedirect)

    def get(self, path, **params):
        """回傳 (HTTP 狀態碼或 0, JSON 或 None, 秒數)。"""
        url = self.base + path
        if params:
            url += "?" + urllib.parse.urlencode(params)
        request = urllib.request.Request(url, method="GET", headers={
            "Authorization": "Bearer " + self.token,
            "Accept": "application/json",
        })
        time.sleep(self.delay)
        start = time.monotonic()
        try:
            with self.opener.open(request, timeout=60) as response:
                status, body = response.status, response.read()
        except urllib.error.HTTPError as error:
            status, body = error.code, b""
        except (urllib.error.URLError, TimeoutError, OSError):
            status, body = 0, b""
        elapsed = time.monotonic() - start
        try:
            data = json.loads(body) if body else None
        except ValueError:
            data = None
        return status, data, elapsed


class Report:
    def __init__(self):
        self.lines = []
        self.timings = []

    def add(self, text=""):
        self.lines.append(text)

    def check(self, name, result):
        status, data, elapsed = result
        ok = status == 200 and data is not None
        self.timings.append((name, elapsed))
        note = "" if ok else "（失敗或非 JSON）"
        self.add(f"- {name}：HTTP {status}，{elapsed:.2f} 秒{note}")
        return data if ok else None

    def sample(self, title, data):
        text = json.dumps(redact(data), ensure_ascii=False, indent=2)
        if len(text) > 4000:
            text = text[:4000] + "\n…（已截斷）"
        self.add(f"\n<details><summary>{title}（去識別化）</summary>\n\n```json\n{text}\n```\n\n</details>\n")


def render_pairs(issue):
    """回傳 (wiki 原文, 總部渲染 HTML)；略過有安全層級的 issue 與限制可見度的留言。"""
    fields = issue.get("fields") or {}
    rendered = issue.get("renderedFields") or {}
    if fields.get("security"):
        return
    yield fields.get("description"), rendered.get("description")
    html_by_id = {c.get("id"): c.get("body")
                  for c in (rendered.get("comment") or {}).get("comments", [])}
    for comment in (fields.get("comment") or {}).get("comments", []):
        if not comment.get("visibility"):
            yield comment.get("body"), html_by_id.get(comment.get("id"))


def collect_samples(client, report, projects, out_dir, limit):
    """把 wiki 原文與總部渲染結果存成 TestAgainstHQ 的樣本。內容未去識別化。"""
    report.add("\n## 渲染樣本")
    os.makedirs(out_dir, exist_ok=True)
    for index, key in enumerate(projects, 1):
        quoted = key.replace("\\", "\\\\").replace('"', '\\"')
        page = report.check(f"P{index} 渲染樣本搜尋", client.get(
            "/rest/api/2/search", jql='project = "%s" ORDER BY updated DESC' % quoted,
            maxResults=limit, fields="description,comment,security", expand="renderedFields"))
        seen = set()
        for issue in (page or {}).get("issues", []):
            for wiki, html in render_pairs(issue):
                if len(seen) >= limit or not wiki or not html or wiki in seen:
                    continue
                seen.add(wiki)
                path = os.path.join(out_dir, "p%d-%04d.json" % (index, len(seen)))
                descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
                with os.fdopen(descriptor, "w", encoding="utf-8") as handle:
                    json.dump({"wiki": wiki, "html": html}, handle, ensure_ascii=False)
        report.add(f"  - P{index} 產生 {len(seen)} 個樣本")


def probe_global(client, report):
    report.add("## 伺服器與帳號")
    info = report.check("serverInfo", client.get("/rest/api/2/serverInfo"))
    if info:
        report.add(f"  - 版本 {info.get('version')}，部署類型 {info.get('deploymentType')}")
    if report.check("myself（權杖驗證）", client.get("/rest/api/2/myself")) is None:
        return False
    projects = report.check("專案清單", client.get("/rest/api/2/project"))
    if projects is not None:
        report.add(f"  - 可見專案 {len(projects)} 個")
    fields = report.check("欄位清單", client.get("/rest/api/2/field"))
    if fields is not None:
        types = {}
        for field in fields:
            if field.get("custom"):
                kind = (field.get("schema") or {}).get("custom", "未知")
                types[kind] = types.get(kind, 0) + 1
        report.add(f"  - 欄位 {len(fields)} 個；自訂欄位類型如下")
        for kind, count in sorted(types.items()):
            report.add(f"    - `{kind}`：{count}")
        for kind, label in HIERARCHY_TYPES.items():
            report.add(f"  - {label} 欄位：{'有' if kind in types else '未發現'}")
    report.check("issue link 類型", client.get("/rest/api/2/issueLinkType"))
    meta = report.check("附件設定", client.get("/rest/api/2/attachment/meta"))
    if meta:
        report.add(f"  - 啟用 {meta.get('enabled')}，上限 {meta.get('uploadLimit')} bytes")
    return True


def probe_project(client, report, key, label):
    report.add(f"\n## 專案 {label}")
    quoted = urllib.parse.quote(key, safe="")
    perms = report.check("我的權限", client.get(
        "/rest/api/2/mypermissions", projectKey=key, permissions=",".join(PERMISSIONS)))
    if perms:
        found = perms.get("permissions", {})
        for name in PERMISSIONS:
            if name in found:
                report.add(f"  - {name}：{'有' if found[name].get('havePermission') else '無'}")
    statuses = report.check("各類型狀態", client.get(f"/rest/api/2/project/{quoted}/statuses"))
    if statuses is not None:
        for index, item in enumerate(statuses, 1):
            report.add(f"  - 類型 {index}（子任務 {item.get('subtask')}）：{len(item.get('statuses', []))} 個狀態")
    report.check("workflow scheme（預期需管理員）",
                 client.get(f"/rest/api/2/project/{quoted}/workflowscheme"))
    types = report.check("createmeta 類型", client.get(
        f"/rest/api/2/issue/createmeta/{quoted}/issuetypes", maxResults=50))
    if types and types.get("values"):
        type_id = urllib.parse.quote(str(types["values"][0]["id"]), safe="")
        meta = report.check("createmeta 欄位", client.get(
            f"/rest/api/2/issue/createmeta/{quoted}/issuetypes/{type_id}", maxResults=100))
        if meta:
            ids = [v.get("fieldId") for v in meta.get("values", [])]
            report.add(f"  - 建立畫面欄位 {len(ids)} 個；含 labels：{'是' if 'labels' in ids else '否'}")
            report.sample("createmeta 欄位", meta)
    probe_search(client, report, key)


def probe_search(client, report, key):
    base = 'project = "%s"' % key.replace("\\", "\\\\").replace('"', '\\"')
    page = report.check("搜尋（要求 1000 筆）", client.get(
        "/rest/api/2/search", jql=base + " ORDER BY updated DESC", maxResults=1000, fields="*all"))
    if not page:
        return
    issues = page.get("issues", [])
    report.add(f"  - 總數 {page.get('total')}，單頁實得 {len(issues)}，maxResults 回報 {page.get('maxResults')}")
    for title, jql in [
        ("updated 增量查詢（1 天）", base + " AND updated >= -1d"),
        ("匯入範圍估計（未結案或 2 年內更新）",
         base + " AND (resolution IS EMPTY OR updated >= -104w)"),
    ]:
        counted = report.check(title, client.get("/rest/api/2/search", jql=jql, maxResults=0))
        if counted:
            report.add(f"  - 符合 {counted.get('total')} 筆")
    restricted = {"issue 安全層級": 0, "限制可見度的留言": 0, "限制可見度的工時": 0}
    for issue in issues:
        fields = issue.get("fields", {})
        restricted["issue 安全層級"] += bool(fields.get("security"))
        for name, field, items in [("限制可見度的留言", "comment", "comments"),
                                   ("限制可見度的工時", "worklog", "worklogs")]:
            restricted[name] += sum(bool(c.get("visibility"))
                                    for c in (fields.get(field) or {}).get(items, []))
    report.add(f"- 受限內容（僅本頁 {len(issues)} 筆內、且為權杖看得到者）："
               + "，".join(f"{k} {v}" for k, v in restricted.items()))
    if not issues:
        return
    issue_key = urllib.parse.quote(issues[0]["key"], safe="")
    detail = report.check("單一 issue 含 changelog", client.get(
        f"/rest/api/2/issue/{issue_key}", expand="changelog"))
    if detail:
        log = detail.get("changelog", {})
        report.add(f"  - changelog 總數 {log.get('total')}，實得 {len(log.get('histories', []))}")
        report.sample("issue 與 changelog", detail)
    transitions = report.check("可用轉換與畫面欄位", client.get(
        f"/rest/api/2/issue/{issue_key}/transitions", expand="transitions.fields"))
    if transitions:
        report.add(f"  - 可用轉換 {len(transitions.get('transitions', []))} 個")
        report.sample("transitions", transitions)
    for part in ("comment", "worklog", "remotelink"):
        report.check(part, client.get(f"/rest/api/2/issue/{issue_key}/{part}"))


def probe_agile(client, report):
    report.add("\n## 看板與 sprint")
    boards = report.check("看板清單", client.get("/rest/agile/1.0/board", maxResults=50))
    if boards and boards.get("values"):
        board = int(boards["values"][0]["id"])
        report.check("看板設定", client.get(f"/rest/agile/1.0/board/{board}/configuration"))
        report.check("sprint 清單（Kanban 看板預期失敗）",
                     client.get(f"/rest/agile/1.0/board/{board}/sprint"))


def probe_structure(client, report):
    report.add("\n## Structure（只測讀取）")
    listing = report.check("structure 清單", client.get(
        "/rest/structure/2.0/structure", withPermissions="true", limit=50))
    readable = False
    structures = (listing or {}).get("structures", [])
    if listing is not None:
        report.add(f"  - 可見 structure {len(structures)} 個")
    for index, item in enumerate(structures[:3], 1):
        spec = json.dumps({"structureId": item["id"]})
        forest = report.check(f"structure {index} 的 forest",
                              client.get("/rest/structure/2.0/forest/latest", s=spec))
        if not forest:
            continue
        readable = True
        rows = [r.split(":") for r in forest.get("formula", "").split(",") if r]
        depth = max((int(r[1]) for r in rows if len(r) > 2), default=0)
        non_issue = sum(1 for r in rows if len(r) > 2 and "/" in r[2])
        report.add(f"  - {len(rows)} 列，最大深度 {depth}，非 issue 項目 {non_issue} 列")
        report.add(f"  - 項目類型：{sorted(str(v) for v in forest.get('itemTypes', {}).values())}")
    report.add(f"\n**讀取結論：** {'權杖可讀取 forest' if readable else '尚未能以權杖讀到任何 forest'}。"
               "寫入未測試（需總部同意），design D10 的類別尚未定案。")


def run(client, projects, samples=None, sample_limit=100):
    report = Report()
    report.add("# 總部 API 實測結果（唯讀探測）\n")
    report.add(f"探測日期：{time.strftime('%Y-%m-%d')}。本報告不含 issue 內容、人名、專案 key 與權杖；"
               "提交前仍請人工檢查一次。\n")
    ok = probe_global(client, report)
    if ok:
        for index, key in enumerate(projects, 1):
            probe_project(client, report, key, f"P{index}")
        probe_agile(client, report)
        probe_structure(client, report)
        if samples:
            collect_samples(client, report, projects, samples, sample_limit)
    else:
        report.add("\n權杖驗證失敗，後續檢查未執行。")
    return ok, "\n".join(report.lines) + "\n"


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--out", default="hq-reports/hq-api-findings.md")
    parser.add_argument("--delay", type=float, default=0.5, help="每次請求前等待秒數")
    parser.add_argument("--allow-http", action="store_true", help="允許非 HTTPS（權杖會以明文傳輸）")
    parser.add_argument("--samples", nargs="?", const="hq-reports/wiki-samples", metavar="目錄",
                        help="另存 wiki 渲染樣本（含實際內容，不可提交）")
    parser.add_argument("--sample-limit", type=int, default=100, help="每個專案最多幾個樣本")
    args = parser.parse_args(argv)
    base = os.environ.get("JIRA_BASE_URL", "")
    token = os.environ.get("JIRA_TOKEN", "")
    projects = [p.strip() for p in os.environ.get("JIRA_PROJECTS", "").split(",") if p.strip()]
    if not (base and token and projects):
        parser.error("需要環境變數 JIRA_BASE_URL、JIRA_TOKEN、JIRA_PROJECTS")
    if not base.startswith("https://") and not args.allow_http:
        parser.error("JIRA_BASE_URL 不是 https；確定要用明文傳輸權杖時加 --allow-http")
    ok, text = run(Client(base, token, args.delay), projects,
                   args.samples, args.sample_limit)
    os.makedirs(os.path.dirname(args.out) or ".", exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as handle:
        handle.write(text)
    print(f"報告已寫入 {args.out}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
