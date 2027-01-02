"""以本機模擬伺服器測試探測腳本。執行：python3 -m unittest discover -s scripts/hq-probe"""
import json
import os
import tempfile
import threading
import unittest
import urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import probe

TOKEN = "SECRET-TOKEN-VALUE"
ISSUE = {"key": "ABC-1", "fields": {
    "summary": "機密摘要", "security": {"name": "機密層級"},
    "reporter": {"name": "someone", "displayName": "王小明"},
    "comment": {"comments": [{"body": "機密留言", "visibility": {"value": "機密角色"}}]},
}}
ROUTES = {
    "/rest/api/2/serverInfo": {"version": "9.12.0", "deploymentType": "Server"},
    "/rest/api/2/myself": {"name": "someone"},
    "/rest/api/2/project": [{"key": "ABC"}],
    "/rest/api/2/field": [{"custom": True, "name": "機密欄位",
                           "schema": {"custom": "com.pyxis.greenhopper.jira:gh-epic-link"}}],
    "/rest/api/2/search": {"total": 1, "maxResults": 1000, "issues": [ISSUE]},
    "/rest/api/2/issue/ABC-1": dict(ISSUE, changelog={"total": 0, "histories": []}),
    "/rest/structure/2.0/structure": {"structures": [{"id": 7, "name": "機密結構"}]},
    "/rest/structure/2.0/forest/latest": {"formula": "1:0:100,2:1:101,3:1:4/5",
                                          "itemTypes": {"4": "type-folder"}},
}


class Handler(BaseHTTPRequestHandler):
    seen = []

    def do_GET(self):
        path = urllib.parse.urlparse(self.path).path
        Handler.seen.append((path, self.headers.get("Authorization")))
        if path == "/redirect":
            self.send_response(302)
            self.send_header("Location", "/stolen")
            self.end_headers()
            return
        body = ROUTES.get(path)
        self.send_response(200 if body is not None else 404)
        self.end_headers()
        if body is not None:
            self.wfile.write(json.dumps(body).encode())

    def log_message(self, *args):
        pass


class ProbeTest(unittest.TestCase):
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
        Handler.seen.clear()

    def test_report_covers_checks_without_sensitive_text(self):
        ok, text = probe.run(probe.Client(self.base, TOKEN, 0), ["ABC"])
        self.assertTrue(ok)
        for expected in ["9.12.0", "Epic Link 欄位：有", "issue 安全層級 1", "限制可見度的留言 1",
                         "3 列，最大深度 1，非 issue 項目 1 列", "權杖可讀取 forest"]:
            self.assertIn(expected, text)
        for secret in [TOKEN, "機密", "王小明", "someone", "ABC"]:
            self.assertNotIn(secret, text)
        self.assertTrue(all(auth == "Bearer " + TOKEN for _, auth in Handler.seen))

    def test_samples_skip_restricted_content(self):
        public = {"key": "ABC-2", "fields": {"description": "*粗體*", "comment": {"comments": [
            {"id": "1", "body": "_公開_"},
            {"id": "2", "body": "限制", "visibility": {"value": "x"}}]}},
            "renderedFields": {"description": "<p><b>粗體</b></p>", "comment": {"comments": [
                {"id": "1", "body": "<p><em>公開</em></p>"}, {"id": "2", "body": "<p>限制</p>"}]}}}
        secured = {"key": "ABC-3", "fields": {"security": {"name": "x"}, "description": "秘密"},
                   "renderedFields": {"description": "<p>秘密</p>"}}
        saved = ROUTES["/rest/api/2/search"]
        ROUTES["/rest/api/2/search"] = {"total": 2, "issues": [public, secured]}
        try:
            with tempfile.TemporaryDirectory() as out:
                report = probe.Report()
                probe.collect_samples(probe.Client(self.base, TOKEN, 0), report, ["ABC"], out, 10)
                samples = []
                for name in sorted(os.listdir(out)):
                    with open(os.path.join(out, name), encoding="utf-8") as handle:
                        samples.append(json.load(handle))
        finally:
            ROUTES["/rest/api/2/search"] = saved
        self.assertEqual([s["wiki"] for s in samples], ["*粗體*", "_公開_"])
        self.assertEqual(samples[1]["html"], "<p><em>公開</em></p>")
        self.assertNotIn("公開", "\n".join(report.lines))

    def test_stops_when_token_rejected(self):
        saved = ROUTES.pop("/rest/api/2/myself")
        try:
            ok, text = probe.run(probe.Client(self.base, TOKEN, 0), ["ABC"])
        finally:
            ROUTES["/rest/api/2/myself"] = saved
        self.assertFalse(ok)
        self.assertNotIn("/rest/api/2/search", [p for p, _ in Handler.seen])

    def test_does_not_follow_redirect(self):
        status, _, _ = probe.Client(self.base, TOKEN, 0).get("/redirect")
        self.assertEqual(status, 302)
        self.assertEqual([p for p, _ in Handler.seen], ["/redirect"])


if __name__ == "__main__":
    unittest.main()
