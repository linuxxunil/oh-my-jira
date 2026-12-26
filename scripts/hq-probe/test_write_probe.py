"""以本機模擬總部測試寫入實測腳本。執行：python3 -m unittest discover -s scripts/hq-probe"""
import json
import os
import tempfile
import threading
import unittest
import urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import write_probe

TOKEN = "SECRET-TOKEN-VALUE"
META = {"projects": [{"key": "TESTP", "issuetypes": [
    {"id": "1", "name": "Task", "subtask": False},
    {"id": "2", "name": "Epic", "subtask": False},
    {"id": "3", "name": "Sub-task", "subtask": True}]}]}
FIELDS = [{"id": "customfield_1", "schema": {"custom": "com.pyxis.greenhopper.jira:gh-epic-link"}},
          {"id": "customfield_2", "schema": {"custom": "com.pyxis.greenhopper.jira:gh-epic-label"}}]


class Handler(BaseHTTPRequestHandler):
    calls = []
    issues = 0
    forest = ""
    structure_writable = True

    def reply(self, status, body=None):
        self.send_response(status)
        self.end_headers()
        if body is not None:
            self.wfile.write(json.dumps(body).encode())

    def handle_any(self, method):
        url = urllib.parse.urlparse(self.path)
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        Handler.calls.append((method, url.path, self.headers.get("Authorization"), raw))
        p = url.path
        if method == "GET" and p == "/rest/api/2/search":
            return self.reply(200, {"total": 1, "issues": []})
        if method == "GET":
            routes = {"/rest/api/2/issue/createmeta": META, "/rest/api/2/field": FIELDS,
                      "/rest/api/2/issueLinkType": {"issueLinkTypes": [{"name": "Blocks"}]},
                      "/rest/structure/2.0/forest/latest": {"formula": Handler.forest, "version": {"signature": 1, "version": len(Handler.forest)}}}
            if p.endswith("/transitions"):
                return self.reply(200, {"transitions": [{"id": "11", "name": "開始", "fields": {}},
                                                        {"id": "21", "name": "解決", "fields": {"resolution": {"required": True}}}]})
            return self.reply(200, routes[p]) if p in routes else self.reply(404)
        if p == "/rest/api/2/issue" and method == "POST":
            body = json.loads(raw)
            if not body["fields"].get("summary") or "ohj-probe" not in body["fields"]["labels"]:
                return self.reply(400, {"errors": {"labels": "x"}})
            Handler.issues += 1
            return self.reply(201, {"key": f"TESTP-{Handler.issues}", "id": str(1000 + Handler.issues)})
        if p == "/rest/structure/2.0/structure" and method == "POST":
            return self.reply(200, {"id": 77})
        if p == "/rest/structure/2.0/forest/update":
            if not Handler.structure_writable:
                return self.reply(403, {"errorMessages": ["機密錯誤訊息"]})
            action = json.loads(raw)["actions"][0]
            Handler.forest = "5:0:1001" if action["action"] == "add" else ""
            return self.reply(200, {})
        if method == "PUT" and "notifyUsers=false" in self.path:
            return self.reply(403, {"errorMessages": ["需要管理權限"]})
        return self.reply(204 if method in ("PUT", "DELETE") else 201, {} if method == "POST" else None)

    def do_GET(self):
        self.handle_any("GET")

    def do_POST(self):
        self.handle_any("POST")

    def do_PUT(self):
        self.handle_any("PUT")

    def do_DELETE(self):
        self.handle_any("DELETE")

    def log_message(self, *args):
        pass


class WriteProbeTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.base = "http://127.0.0.1:%d" % cls.server.server_port

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()

    def setUp(self):
        Handler.calls.clear()
        Handler.issues = 0
        Handler.forest = ""
        Handler.structure_writable = True
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.out = os.path.join(self.tmp.name, "report.md")
        os.environ.update(JIRA_BASE_URL=self.base, JIRA_TOKEN=TOKEN, JIRA_TEST_PROJECT="TESTP")

    def run_probe(self, *args):
        write_probe.main(["--allow-http", "--delay", "0", "--out", self.out, *args])
        if not os.path.exists(self.out):
            return ""
        with open(self.out, encoding="utf-8") as f:
            return f.read()

    def test_without_yes_sends_nothing(self):
        self.run_probe("--writes", "--structure")
        self.assertEqual(Handler.calls, [])

    def test_writes(self):
        text = self.run_probe("--writes", "--yes")
        writes = [(m, p) for m, p, _, _ in Handler.calls if m != "GET"]
        self.assertIn(("POST", "/rest/api/2/issue/TESTP-1/comment"), writes)
        self.assertIn(("POST", "/rest/api/2/issue/TESTP-1/attachments"), writes)
        self.assertIn(("POST", "/rest/api/2/issueLink"), writes)
        self.assertIn(("POST", "/rest/api/2/issue/TESTP-1/transitions"), writes)
        # 只執行不需填欄位的轉換
        body = [json.loads(r) for m, p, _, r in Handler.calls if p.endswith("/transitions") and m == "POST"][0]
        self.assertEqual(body["transition"]["id"], "11")
        # 不刪除總部 issue
        self.assertFalse(any(m == "DELETE" and "/issue/" in p for m, p in writes))
        self.assertIn("設定 Epic Link：HTTP 204", text)
        self.assertIn("以labels標記搜尋：找得到", text)
        self.assertIn("notifyUsers=false", text)
        self.assertIn("HTTP 403", text)
        self.assertIn("共 4 張 issue", text)
        for secret in [TOKEN, "TESTP", "需要管理權限"]:
            self.assertNotIn(secret, text)
        self.assertTrue(all(a == "Bearer " + TOKEN for _, _, a, _ in Handler.calls))

    def test_structure_read_write(self):
        text = self.run_probe("--structure", "--yes")
        self.assertIn("可讀寫 → 雙向", text)
        self.assertIn(("DELETE", "/rest/structure/2.0/structure/77"), [(m, p) for m, p, _, _ in Handler.calls])
        self.assertIn("forest 節點數：1", text)

    def test_structure_read_only(self):
        Handler.structure_writable = False
        text = self.run_probe("--structure", "--yes")
        self.assertIn("只可讀 → 單向匯入", text)
        self.assertNotIn("機密錯誤訊息", text)


if __name__ == "__main__":
    unittest.main()
