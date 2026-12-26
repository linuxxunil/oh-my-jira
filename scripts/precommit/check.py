#!/usr/bin/env python3
"""提交前檢查：版本庫是公開的，擋下權杖、私鑰、總部網址與不該提交的檔案。

用法：check.py --staged（git hook）或 check.py --all（CI）
"""
import re
import subprocess
import sys

FORBIDDEN_PATHS = [
    r"(^|/)\.env($|\.(?!example$))", r"(^|/)hq-reports/", r"(^|/)docs/ui/hq-",
    r"hq-api-findings.*\.md$", r"(^|/)wiki-samples/",
]
SECRET_PATTERNS = [
    ("權杖或私鑰指派", re.compile(
        r"\b(JIRA_TOKEN|OHJ_HQ_SERVICE_TOKEN|OHJ_TOKEN_PRIVATE_KEY|OHJ_LDAP_BIND_PASSWORD|OHJ_SMTP_PASSWORD)"
        r"\s*[=:]\s*[\"']?[A-Za-z0-9+/_\-]{16,}")),
    ("Bearer 權杖", re.compile(r"\bBearer\s+[A-Za-z0-9+/=_\-]{30,}")),
    ("PEM 私鑰", re.compile(r"-----BEGIN [A-Z ]*PRIVATE KEY-----")),
]
URL = re.compile(r"https?://([A-Za-z0-9.\-]+)")
HQ_ASSIGN = re.compile(r"\b(JIRA_BASE_URL|OHJ_HQ_BASE_URL)\s*[=:]\s*[\"']?https?://([A-Za-z0-9.\-]+)")
# 虛構或公開文件用的主機
FICTIONAL = re.compile(
    r"(^|\.)(example(\.(com|org|net))?|invalid|test|localhost)$|^127\.|^0\.0\.0\.0$"
    r"|(^|\.)atlassian\.(com|net)$|^docs\.atlassian\.com$|^help\.tempo\.io$|^hq$|^sim$")
# Lock 檔與圖片不做內容檢查
SKIP_CONTENT = re.compile(r"(package-lock\.json|go\.sum)$|\.(png|jpg|ico|woff2?|gz|zip)$")


def check(path, content):
    """回傳問題清單。content 為 None 代表只檢查路徑。"""
    problems = []
    for pattern in FORBIDDEN_PATHS:
        if re.search(pattern, path):
            problems.append(f"{path}: 這個檔案不可提交")
    if content is None or SKIP_CONTENT.search(path):
        return problems
    for number, line in enumerate(content.splitlines(), 1):
        where = f"{path}:{number}"
        for name, pattern in SECRET_PATTERNS:
            if pattern.search(line):
                problems.append(f"{where}: 疑似{name}")
        for match in HQ_ASSIGN.finditer(line):
            if not FICTIONAL.search(match.group(2).lower()):
                problems.append(f"{where}: 總部網址只能用虛構網域（*.example、*.invalid）")
        for match in URL.finditer(line):
            host = match.group(1).lower().rstrip(".")
            if "jira" in host and not FICTIONAL.search(host):
                problems.append(f"{where}: 疑似總部 Jira 網址 {host}")
    return problems


def git(*args):
    return subprocess.run(["git", *args], check=True, capture_output=True).stdout


def main(argv):
    staged = "--staged" in argv
    listing = git("diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z") if staged else git("ls-files", "-z")
    problems = []
    for path in filter(None, listing.decode().split("\0")):
        try:
            if staged:
                raw = git("show", f":{path}")
            else:
                with open(path, "rb") as handle:
                    raw = handle.read()
        except (OSError, subprocess.CalledProcessError):
            continue
        content = None if b"\0" in raw[:8000] else raw.decode("utf-8", "replace")
        problems += check(path, content)
    if problems:
        print("提交前檢查未通過：", *problems, sep="\n  ", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
