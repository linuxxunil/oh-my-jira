import os
import subprocess
import tempfile
import unittest

import check

HERE = os.path.dirname(os.path.abspath(__file__))
# 測試字串在執行時組合，避免本檔案自己被檢查擋下
TOKEN = "A" * 44
REAL_HOST = "jira.corp-internal" + ".com.tw"


class CheckTest(unittest.TestCase):
    def test_blocks_token(self):
        self.assertTrue(check.check("a.sh", "export JIRA_" + "TOKEN=" + TOKEN))
        self.assertTrue(check.check("a.md", "Authorization: " + "Bearer " + TOKEN))

    def test_blocks_real_hq_url(self):
        self.assertTrue(check.check("a.md", "see https://" + REAL_HOST + "/browse/X-1"))
        self.assertTrue(check.check("a.env", "OHJ_HQ_BASE_" + "URL=https://track.corp-internal" + ".com"))

    def test_blocks_forbidden_paths(self):
        for path in [".env", "hq-reports/x.md", "docs/ui/hq-issue.png", "docs/hq-api-findings.md"]:
            self.assertTrue(check.check(path, None), path)
        self.assertFalse(check.check(".env.example", ""))

    def test_allows_fictional_and_docs(self):
        text = "https://jira.example.com https://confluence.atlassian.com/jira https://hq.example.invalid"
        self.assertEqual(check.check("a.md", text), [])

    def test_hook_blocks_commit(self):
        with tempfile.TemporaryDirectory() as repo:
            def run(*args):
                return subprocess.run(args, cwd=repo, capture_output=True)
            run("git", "init", "-q")
            with open(os.path.join(repo, "s.sh"), "w") as handle:
                handle.write("JIRA_" + "TOKEN=" + TOKEN)
            run("git", "add", "s.sh")
            result = run("python3", os.path.join(HERE, "check.py"), "--staged")
            self.assertEqual(result.returncode, 1)
            self.assertNotIn(TOKEN.encode(), result.stderr)


if __name__ == "__main__":
    unittest.main()
