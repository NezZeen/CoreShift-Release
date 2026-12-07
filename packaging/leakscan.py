#!/usr/bin/env python3
"""Leak scan: no personal data in what goes public.

Scans every file version, commit message and tag message reachable from the
given refs (all history, not only the tip) and fails when it finds:

  - keys and tokens (GitHub, GitLab, Telegram bot, Anthropic, OpenAI, AWS,
    private key blocks, signing material);
  - a line of the private denylist: one regular expression per line in
    %USERPROFILE%\\.coreshift\\private-patterns.txt (~/.coreshift/... elsewhere).
    It holds what must never be published: real addresses and networks,
    provider names, hosts from real journals. It is never put in a repository;
  - a public IP address or a domain name that is not in the reviewed list
    packaging/leakscan-allow.txt. Sample data in tests uses *.example hosts
    and the documentation ranges 192.0.2.0/24, 198.51.100.0/24,
    203.0.113.0/24, which always pass.

    python packaging/leakscan.py main --tags          scan, exit 1 on a finding
    python packaging/leakscan.py --baseline main      print the names and
        addresses found, for a reviewed packaging/leakscan-allow.txt

The pre-push hook of the public copy runs it on everything being pushed.
"""
import ipaddress
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ALLOW = os.path.join(HERE, "leakscan-allow.txt")
PRIVATE = os.path.join(os.path.expanduser("~"), ".coreshift", "private-patterns.txt")

SECRETS = {
    "GitHub token": rb"gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,}",
    "GitLab token": rb"glpat-[A-Za-z0-9_\-]{15,}",
    "Telegram bot token": rb"\b\d{8,10}:AA[A-Za-z0-9_\-]{30,}",
    "Anthropic key": rb"sk-ant-[A-Za-z0-9_\-]{10,}",
    "OpenAI key": rb"\bsk-(?:proj-)?[A-Za-z0-9]{32,}",
    "AWS key": rb"AKIA[0-9A-Z]{16}",
    "private key": rb"-----BEGIN [A-Z ]*PRIVATE KEY-----",
    "user folder": rb"(?i)C:[\\/]{1,2}Users[\\/]{1,2}(?!(?:Public|Default|runneradmin|user|me|you|name)[\\/]|<)[A-Za-z0-9_.-]+[\\/]",
}
IP = re.compile(rb"(?<![\d.])(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})(?![\d.])")
TLDS = (
    "ru|su|com|net|org|io|xyz|pro|online|site|space|me|cc|top|club|fun|link|app|dev|vip|shop|store|"
    "cloud|host|world|tech|biz|info|one|icu|digital|network|website|in|uk|de|nl|fi|se|kz|by|ua|tv|co|ai|gg|ly|to|is|am|ws"
)
DOMAIN = re.compile(rb"(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+(?:" + TLDS.encode() + rb")\b")
DOC_NETS = [ipaddress.ip_network(n) for n in ("192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "100.64.0.0/10", "198.18.0.0/15")]


def git(*args, data=None):
    return subprocess.run(["git", *args], input=data, capture_output=True, check=True).stdout


def public_ip(s):
    try:
        ip = ipaddress.ip_address(s)
    except ValueError:
        return False
    if ip.is_private or ip.is_loopback or ip.is_reserved or ip.is_multicast or ip.is_unspecified or ip.is_link_local:
        return False
    return not any(ip in n for n in DOC_NETS)


def load_lines(path):
    if not os.path.exists(path):
        return []
    with open(path, encoding="utf-8") as f:
        return [l.strip() for l in f if l.strip() and not l.lstrip().startswith("#")]


def texts(refs):
    """(where, bytes) for every blob, commit message and tag message."""
    revs = git("rev-list", "--objects", *refs).decode("utf-8", "replace").splitlines()
    objs = []
    for line in revs:
        sha, _, path = line.partition(" ")
        objs.append((sha, path))
    p = subprocess.Popen(["git", "cat-file", "--batch"], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    for sha, path in objs:
        p.stdin.write(sha.encode() + b"\n")
        p.stdin.flush()
        kind_line = p.stdout.readline().split()
        kind, size = kind_line[1], int(kind_line[2])
        data = p.stdout.read(size)
        p.stdout.read(1)
        if kind == b"blob":
            if b"\0" in data[:8000]:
                continue
            yield (path or sha[:10]), data
        elif kind in (b"commit", b"tag"):
            body = data.split(b"\n\n", 1)
            yield f"{kind.decode()} {sha[:10]} message", body[1] if len(body) > 1 else b""
    p.stdin.close()
    p.wait()


def main():
    args = sys.argv[1:]
    baseline = "--baseline" in args
    refs = [a for a in args if a != "--baseline"] or ["HEAD"]
    allow = {l.lower() for l in load_lines(ALLOW)}
    private = [re.compile(p.encode(), re.I) for p in load_lines(PRIVATE)]
    if not private and not baseline:
        print(f"leakscan: no private denylist at {PRIVATE}: refusing to vouch for the push", file=sys.stderr)
        return 2
    found = {}
    seen = set()
    for where, data in texts(refs):
        for name, rx in SECRETS.items():
            for m in re.finditer(rx, data):
                found.setdefault((name, m.group(0)[:40].decode("utf-8", "replace")), set()).add(where)
        for rx in private:
            for m in rx.finditer(data):
                found.setdefault(("private denylist", rx.pattern.decode()), set()).add(where)
        for m in IP.finditer(data):
            s = m.group(1).decode()
            if public_ip(s):
                seen.add(s)
                if s not in allow:
                    found.setdefault(("unreviewed IP", s), set()).add(where)
        for m in DOMAIN.finditer(data):
            d = m.group(0).decode("utf-8", "replace").lower()
            if d.endswith(".example") or ".example." in d:
                continue
            seen.add(d)
            if d not in allow:
                found.setdefault(("unreviewed domain", d), set()).add(where)
    if baseline:
        print("\n".join(sorted(seen)))
        return 0
    if not found:
        print(f"leakscan: clean ({', '.join(refs)})")
        return 0
    print("leakscan: possible personal data; nothing is pushed:", file=sys.stderr)
    for (kind, what), wheres in sorted(found.items()):
        w = sorted(wheres)
        print(f"  {kind}: {what}  in {w[0]}" + (f" (+{len(w) - 1})" if len(w) > 1 else ""), file=sys.stderr)
    print("Anonymize it (*.example, 192.0.2.x/198.51.100.x/203.0.113.x) and rewrite the commits; add to\n"
          "packaging/leakscan-allow.txt only names and addresses that are public and not the user's.", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
