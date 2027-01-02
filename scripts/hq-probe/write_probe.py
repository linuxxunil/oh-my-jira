#!/usr/bin/env python3
"""總部 Jira 寫入實測（任務 1.2 後半與 1.3）。會在總部建立資料，必須加 --yes 才真的寫入。

  --structure  自建一個測試 structure，測試加入、搬移、移除節點，最後刪除該 structure（任務 1.2）
  --writes     在測試專案建立 issue、留言、附件、工時、連結、Epic Link、轉換與通知選項（任務 1.3）

環境變數：
  JIRA_BASE_URL       例如 https://jira.example.com（可含 context path）
  JIRA_TOKEN          個人存取權杖（只從環境變數讀取）
  JIRA_TEST_PROJECT   總部核准的測試專案 key（--writes 與 --structure 都需要，用來放測試 issue）

總部 issue 不能刪除，因此建立的 issue 一律加上標籤 ohj-probe，摘要以「[oh-my-jira 探測]」開頭，
報告會列出這些 issue 的代稱與數量，請事後在總部依標籤篩選並視需要關閉。
"""
import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

import probe

LABEL = "ohj-probe"
PREFIX = "[oh-my-jira 探測]"


class WriteClient(probe.Client):
    """在唯讀 Client 之上加上寫入方法；同樣不跟隨轉址。"""

    def send(self, method, path, body=None, params=None, files=None):
        url = self.base + path
        if params:
            url += "?" + urllib.parse.urlencode(params)
        headers = {"Authorization": "Bearer " + self.token, "Accept": "application/json"}
        data = None
        if files:
            boundary = uuid.uuid4().hex
            parts = []
            for name, (filename, content) in files.items():
                parts.append((f"--{boundary}\r\nContent-Disposition: form-data; name=\"{name}\"; filename=\"{filename}\"\r\n"
                              "Content-Type: text/plain\r\n\r\n").encode() + content + b"\r\n")
            data = b"".join(parts) + f"--{boundary}--\r\n".encode()
            headers["Content-Type"] = "multipart/form-data; boundary=" + boundary
            headers["X-Atlassian-Token"] = "no-check"
        elif body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(url, method=method, data=data, headers=headers)
        time.sleep(self.delay)
        start = time.monotonic()
        try:
            with self.opener.open(request, timeout=60) as response:
                status, raw = response.status, response.read()
        except urllib.error.HTTPError as error:
            status, raw = error.code, error.read() or b""
        except (urllib.error.URLError, TimeoutError, OSError):
            status, raw = 0, b""
        elapsed = time.monotonic() - start
        try:
            parsed = json.loads(raw) if raw else None
        except ValueError:
            parsed = None
        return status, parsed, elapsed


class WriteReport(probe.Report):
    def step(self, name, result, ok_codes=(200, 201, 204)):
        """記錄一個寫入步驟；回傳 (是否成功, 回應)。錯誤訊息只保留總部回傳的錯誤欄位名稱，不含內容。"""
        status, data, elapsed = result
        ok = status in ok_codes
        self.timings.append((name, elapsed))
        note = "成功" if ok else "失敗"
        detail = ""
        if not ok and isinstance(data, dict):
            fields = sorted((data.get("errors") or {}).keys())
            count = len(data.get("errorMessages") or [])
            detail = f"；錯誤欄位 {fields or '無'}，錯誤訊息 {count} 則"
        self.add(f"- {name}：HTTP {status}，{elapsed:.2f} 秒，{note}{detail}")
        return ok, data


def types_path(project):
    # Jira 9.0 起舊的 /issue/createmeta?projectKeys= 已移除，只剩分層端點
    return "/rest/api/2/issue/createmeta/%s/issuetypes" % urllib.parse.quote(project, safe="")


def find_type(meta, want):
    for t in (meta or {}).get("values", []):
        if want(t):
            return t
    return None


def is_epic(t):
    return t.get("name") in ("Epic", "史詩")


def field_by_schema(fields, custom):
    for f in fields or []:
        if (f.get("schema") or {}).get("custom") == custom:
            return f["id"]
    return None


def new_issue(client, report, name, project, type_id, extra=None):
    fields = {"project": {"key": project}, "issuetype": {"id": type_id},
              "summary": f"{PREFIX} {name} {time.strftime('%Y%m%d-%H%M%S')}", "labels": [LABEL],
              "description": "oh-my-jira 寫入實測建立，可關閉。"}
    fields.update(extra or {})
    ok, data = report.step(f"建立 issue（{name}）", client.send("POST", "/rest/api/2/issue", {"fields": fields}))
    return (data or {}).get("key") if ok else None, (data or {}).get("id") if ok else None


def check_marker_search(client, report, marker, waits=(0, 2, 5, 15)):
    """建立後能否用唯一標記找回 issue（design D11 冪等建立的前提）。"""
    for name, jql in [("labels", 'labels = "%s"' % marker), ("描述文字", 'text ~ "\\"%s\\""' % marker)]:
        waited, found = 0, False
        for wait in waits:
            time.sleep(wait if client.delay else 0)
            waited += wait
            status, data, _ = client.get("/rest/api/2/search", jql=jql, maxResults=2, fields="summary")
            if status == 200 and (data or {}).get("total") == 1:
                found = True
                break
        report.add(f"- 以{name}標記搜尋：{'找得到（建立後約 %d 秒內）' % waited if found else '找不到（等待 %d 秒後）' % waited}")


def run_writes(client, report, project):
    report.add("## 寫入實測（任務 1.3）")
    report.add(f"測試專案以 T1 代稱。建立的 issue 都帶標籤 `{LABEL}`。\n")
    meta = report.check("createmeta", client.get(types_path(project), maxResults=50))
    fields = report.check("欄位清單", client.get("/rest/api/2/field"))
    std = find_type(meta, lambda t: not t.get("subtask") and not is_epic(t))
    if not std:
        report.add("- 找不到可建立的 issue 類型，停止。")
        return []
    created = []
    marker = "ohj-m-" + uuid.uuid4().hex[:16]
    key_a, id_a = new_issue(client, report, "A", project, std["id"],
                            {"labels": [LABEL, marker], "description": "oh-my-jira 寫入實測建立，可關閉。標記 " + marker})
    if key_a:
        check_marker_search(client, report, marker)
    key_b, _ = new_issue(client, report, "B", project, std["id"])
    created += [k for k in (key_a, key_b) if k]
    if not key_a:
        return created
    report.step("修改摘要（PUT）", client.send("PUT", f"/rest/api/2/issue/{key_a}", {"fields": {"summary": f"{PREFIX} A 已修改"}}))
    report.step("修改且不寄通知（notifyUsers=false，需專案管理權限）",
                client.send("PUT", f"/rest/api/2/issue/{key_a}", {"fields": {"description": "notifyUsers=false 測試"}}, params={"notifyUsers": "false"}))
    report.step("留言", client.send("POST", f"/rest/api/2/issue/{key_a}/comment", {"body": "oh-my-jira 寫入實測留言"}))
    report.step("附件", client.send("POST", f"/rest/api/2/issue/{key_a}/attachments", files={"file": ("ohj-probe.txt", b"oh-my-jira probe\n")}))
    report.step("工時", client.send("POST", f"/rest/api/2/issue/{key_a}/worklog", {"timeSpent": "1m", "comment": "oh-my-jira 寫入實測"}))
    link_types = (client.get("/rest/api/2/issueLinkType")[1] or {}).get("issueLinkTypes", [])
    if key_b and link_types:
        report.step("issue 連結", client.send("POST", "/rest/api/2/issueLink",
                                              {"type": {"name": link_types[0]["name"]}, "inwardIssue": {"key": key_a}, "outwardIssue": {"key": key_b}}))
    else:
        report.add("- issue 連結：略過（沒有連結類型或第二張 issue 建立失敗）")
    report.step("遠端連結", client.send("POST", f"/rest/api/2/issue/{key_a}/remotelink",
                                       {"object": {"url": "https://example.invalid/ohj-probe", "title": "oh-my-jira 探測"}}))
    epic = find_type(meta, is_epic)
    epic_link = field_by_schema(fields, "com.pyxis.greenhopper.jira:gh-epic-link")
    epic_name = field_by_schema(fields, "com.pyxis.greenhopper.jira:gh-epic-label")
    if epic and epic_link:
        key_e, _ = new_issue(client, report, "Epic", project, epic["id"], {epic_name: f"{PREFIX} Epic"} if epic_name else None)
        if key_e:
            created.append(key_e)
            report.step("設定 Epic Link", client.send("PUT", f"/rest/api/2/issue/{key_a}", {"fields": {epic_link: key_e}}))
    else:
        report.add("- Epic Link：略過（專案沒有 Epic 類型或找不到 Epic Link 欄位）")
    sub = find_type(meta, lambda t: t.get("subtask"))
    if sub:
        key_s, _ = new_issue(client, report, "子任務", project, sub["id"], {"parent": {"key": key_a}})
        if key_s:
            created.append(key_s)
    trans = report.check("可用轉換", client.get(f"/rest/api/2/issue/{key_a}/transitions", expand="transitions.fields"))
    options = (trans or {}).get("transitions", [])
    simple = [t for t in options if not any(f.get("required") for f in (t.get("fields") or {}).values())]
    report.add(f"  - 可用轉換 {len(options)} 個，其中不需填欄位 {len(simple)} 個")
    if simple:
        report.step("執行轉換", client.send("POST", f"/rest/api/2/issue/{key_a}/transitions", {"transition": {"id": simple[0]["id"]}}))
    report.add("\n### 通知信行為\n")
    report.add("腳本無法讀取信箱。請 issue 的經辦人或關注者確認以上步驟各收到幾封信，填入下表：\n")
    report.add("| 步驟 | 是否收到通知信 | 備註 |\n|---|---|---|")
    for s in ["建立 issue", "修改摘要", "notifyUsers=false 修改", "留言", "附件", "工時", "連結", "轉換"]:
        report.add(f"| {s} |  |  |")
    report.add("")
    return created


def run_structure(client, report, project):
    report.add("## Structure 寫入實測（任務 1.2）")
    meta = client.get(types_path(project), maxResults=50)[1]
    std = find_type(meta, lambda t: not t.get("subtask"))
    issue_key, issue_id = (new_issue(client, report, "Structure 節點", project, std["id"]) if std else (None, None))
    ok, data = report.step("建立 structure", client.send("POST", "/rest/structure/2.0/structure",
                                                         {"name": f"{PREFIX} {time.strftime('%Y%m%d-%H%M%S')}", "description": "oh-my-jira 寫入實測，完成後刪除"}))
    sid = (data or {}).get("id") if ok else None
    can_read = can_write = False
    if sid:
        spec = json.dumps({"structureId": sid})
        forest = report.check("讀取 forest", client.get("/rest/structure/2.0/forest/latest", s=spec))
        can_read = forest is not None
        version = (forest or {}).get("version")
        if issue_id and version is not None:
            ok, _ = report.step("加入 issue 節點", client.send("POST", "/rest/structure/2.0/forest/update", {
                "spec": {"structureId": sid}, "version": version,
                "actions": [{"action": "add", "under": 0, "after": 0, "before": 0, "forest": f"-100:0:{issue_id}"}]}))
            can_write = ok
            after = report.check("再次讀取 forest", client.get("/rest/structure/2.0/forest/latest", s=spec))
            formula = (after or {}).get("formula", "")
            report.add(f"  - forest 節點數：{len([x for x in formula.split(',') if x])}")
            row_id = formula.split(":")[0] if formula else None
            if row_id and after:
                report.step("移除節點", client.send("POST", "/rest/structure/2.0/forest/update", {
                    "spec": {"structureId": sid}, "version": after.get("version"),
                    "actions": [{"action": "remove", "row": int(row_id)}]}))
        report.step("刪除測試 structure", client.send("DELETE", f"/rest/structure/2.0/structure/{sid}"))
    result = "可讀寫 → 雙向三方合併（節點層級）" if can_read and can_write else "只可讀 → 單向匯入" if can_read else "不可讀 → 只同步原生關係，structure 僅存在本地"
    report.add(f"\n**design D10 結論：{result}**\n")
    return [issue_key] if issue_key else []


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--structure", action="store_true", help="任務 1.2：Structure 寫入實測")
    parser.add_argument("--writes", action="store_true", help="任務 1.3：測試專案寫入實測")
    parser.add_argument("--yes", action="store_true", help="確認要在總部建立資料；未加時只列出計畫")
    parser.add_argument("--out", default="hq-reports/hq-api-findings-write.md")
    parser.add_argument("--delay", type=float, default=0.5)
    parser.add_argument("--allow-http", action="store_true")
    args = parser.parse_args(argv)
    base = os.environ.get("JIRA_BASE_URL", "")
    token = os.environ.get("JIRA_TOKEN", "")
    project = os.environ.get("JIRA_TEST_PROJECT", "").strip()
    if not (base and token and project):
        parser.error("需要環境變數 JIRA_BASE_URL、JIRA_TOKEN、JIRA_TEST_PROJECT")
    if not base.startswith("https://") and not args.allow_http:
        parser.error("JIRA_BASE_URL 不是 https；確定要用明文傳輸權杖時加 --allow-http")
    if not (args.structure or args.writes):
        parser.error("請指定 --structure 和／或 --writes")
    if not args.yes:
        print("計畫（未寫入）：")
        if args.structure:
            print("  - 建立 1 張測試 issue 與 1 個測試 structure，加入、移除節點後刪除該 structure")
        if args.writes:
            print("  - 建立 2～4 張測試 issue，並測試修改、留言、附件、工時、連結、Epic Link、子任務、轉換")
        print(f"  - issue 會留在總部測試專案，標籤 {LABEL}。確認後加 --yes 執行。")
        return 0
    client = WriteClient(base, token, args.delay)
    report = WriteReport()
    report.add("# 總部寫入實測結果\n")
    report.add(f"執行時間：{time.strftime('%Y-%m-%d %H:%M')}。內容已去識別化，提交前請人工看過。\n")
    created = []
    if args.structure:
        created += run_structure(client, report, project)
    if args.writes:
        created += run_writes(client, report, project)
    report.add(f"## 留在總部的測試資料\n\n共 {len(created)} 張 issue，可在總部以 `labels = {LABEL}` 找到。\n")
    text = "\n".join(report.lines).replace(project, "T1") + "\n"
    os.makedirs(os.path.dirname(args.out) or ".", exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        f.write(text)
    print(f"報告已寫到 {args.out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
