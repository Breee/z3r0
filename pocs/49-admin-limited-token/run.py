#!/usr/bin/env python3
"""PoC 49 (#236): can an administrator give zero a limited token that cannot
reach other users' tokens?

Through the glab login (an administrator) it mints ONE fine-grained token for
the signed-in user's own account (expires tomorrow), then checks with that
token what it can and cannot do. It never sends a DELETE or a rotate for a
token it did not create; for other users' tokens it only sends GETs and
prints the HTTP status. Output: PASS/FAIL and status codes only (no counts: they would tell the instance's size); no
host, names, ids or token values (hard rule: never expose internals).

Every token it creates is revoked at the end, each only after the owner and
exact-name check (ADR 0075 rule 2).

Needs: glab logged in to HOST as an administrator, python3.
"""
import datetime, json, os, secrets, subprocess, urllib.error, urllib.request

HOST = os.environ["HOST"]
BASE = f"https://{HOST}/api/v4"
TOMORROW = (datetime.date.today() + datetime.timedelta(days=1)).isoformat()
fails = 0
created = {}  # id -> exact name, every token this run made


def report(ok, what):
    global fails
    print(("PASS " if ok else "FAIL ") + what)
    if not ok:
        fails += 1


def glab(*args, body=None, env=None):
    p = subprocess.run(["glab", "api", "--hostname", HOST, *args], input=body,
                       capture_output=True, text=True, env=env)
    return p.returncode, p.stdout, p.stderr


def tok(token, method, path, body=None):
    """One request with a token; returns (status, json or None)."""
    r = urllib.request.Request(BASE + path, method=method,
                               data=json.dumps(body).encode() if body is not None else None,
                               headers={"PRIVATE-TOKEN": token, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(r, timeout=30) as x:
            raw = x.read().decode()
            return x.status, (json.loads(raw) if raw else None), x.headers
    except urllib.error.HTTPError as e:
        return e.code, None, e.headers


def paged(token, path):
    out, page = [], 1
    while True:
        sep = "&" if "?" in path else "?"
        s, j, h = tok(token, "GET", f"{path}{sep}per_page=100&page={page}")
        if s != 200:
            return s, out
        out += j
        if not h.get("X-Next-Page"):
            return 200, out
        page += 1


def name():
    return "poc49-" + secrets.token_hex(16)


LIMITED = [
    {"access": "user", "permissions": [
        "read_user", "create_personal_access_token", "read_personal_access_token",
        "revoke_personal_access_token", "rotate_personal_access_token"]},
    {"access": "all_memberships", "permissions": [
        "read_project", "read_protected_branch", "read_variable"]},
]

rc, out, _ = glab("/user")
u = json.loads(out)
me = u["id"]
report(u.get("is_admin") is True, "glab login is an administrator (the case under test)")
if not u.get("is_admin"):
    raise SystemExit(1)

# Baseline: what the administrator login itself sees.
_, out, _ = glab("--paginate", "/personal_access_tokens?state=active&per_page=100")
admin_list = []
for chunk in out.replace("][", "]\n[").splitlines():
    if chunk.strip():
        admin_list += json.loads(chunk)
others = [t for t in admin_list if t.get("user_id") != me]
admin_owners = {t["user_id"] for t in admin_list}
report(len(others) > 0, "baseline: the admin login lists other users' tokens")
other_tok = others[0] if others else None

# 1. Mint the limited token through the admin login.
n1 = name()
rc, out, err = glab("-X", "POST", "/user/personal_access_tokens", "-H", "Content-Type: application/json",
                    "--input", "-", body=json.dumps({"name": n1, "expires_at": TOMORROW, "granular_scopes": LIMITED}))
if rc != 0:
    report(False, "1 mint the limited token")
    raise SystemExit(1)
t1 = json.loads(out)
L, created[t1["id"]] = t1["token"], n1
report(True, "1 minted the limited token for the own account")

try:
    # 2. Its list holds only the own user's tokens.
    s, lst = paged(L, "/personal_access_tokens?state=active")
    owners = {t["user_id"] for t in lst}
    seen = "only own" if owners == {me} else ("as many owners as the admin login" if owners == admin_owners else "other users' too")
    report(s == 200 and owners == {me}, f"2 limited token lists only own tokens (status {s}; owners seen: {seen})")
    if other_tok:
        s, lst2 = paged(L, f"/personal_access_tokens?state=active&user_id={other_tok['user_id']}")
        report(s != 200 or all(t["user_id"] == me for t in lst2), f"2b filtering by another user's id gives none of theirs (status {s}; theirs returned: {any(t['user_id'] != me for t in lst2)})")

    # 3. Another user's token by id: GET only, never DELETE.
    if other_tok:
        s, j, _ = tok(L, "GET", f"/personal_access_tokens/{other_tok['id']}")
        report(s in (401, 403, 404) and not j, f"3 another user's token id: refused (status {s})")

    # 4. self shows the boundary.
    s, j, _ = tok(L, "GET", "/personal_access_tokens/self")
    acc = sorted({g.get("access") for g in (j or {}).get("granular_scopes", [])})
    report(s == 200 and "instance" not in acc and j.get("name") == n1,
           f"4 /self: status {s}, access {acc}, name is the recorded one: {bool(j and j.get('name') == n1)}")

    # 5. zero's reads.
    s, j, _ = tok(L, "GET", "/user")
    report(s == 200 and j["id"] == me, f"5a GET /user with it (status {s})")
    _, out, _ = glab("/projects?membership=true&per_page=1&min_access_level=30")
    projs = json.loads(out or "[]")
    if projs:
        pid = projs[0]["id"]
        for what, path in (("project", f"/projects/{pid}"),
                           ("protected branches", f"/projects/{pid}/protected_branches"),
                           ("variables", f"/projects/{pid}/variables")):
            s, _, _ = tok(L, "GET", path)
            report(s in (200, 403) , f"5b {what}: status {s}" + (" (403 = role too low for this project, not the token)" if s == 403 else ""))
    else:
        report(False, "5b no project with Developer+ to read")

    # 6. Minting with it: a sandbox-shaped token yes, an instance one no.
    n2 = name()
    s, j, _ = tok(L, "POST", "/user/personal_access_tokens",
                  {"name": n2, "expires_at": TOMORROW, "granular_scopes": [{"access": "user", "permissions": ["read_user"]}]})
    if s == 201:
        created[j["id"]] = n2
    report(s == 201, f"6a it mints a user-boundary token for the own account (status {s})")
    n3 = name()
    s, j, _ = tok(L, "POST", "/user/personal_access_tokens",
                  {"name": n3, "expires_at": TOMORROW, "granular_scopes": [{"access": "instance", "permissions": ["read_user"]}]})
    if s == 201:
        created[j["id"]] = n3
    report(s != 201, f"6b it cannot mint an instance-boundary token (status {s})")
    n4 = name()
    s, j, _ = tok(L, "POST", f"/users/{me}/personal_access_tokens",
                  {"name": n4, "expires_at": TOMORROW, "scopes": ["read_user"]})
    if s == 201:
        created[j["id"]] = n4
    report(s != 201, f"6c it cannot use the admin endpoint /users/:id/personal_access_tokens, even for itself (status {s})")

    # 9 (before rotation). glab uses GITLAB_TOKEN over the stored login.
    env = dict(os.environ, GITLAB_TOKEN=L)
    rc, out, _ = glab("/personal_access_tokens/self", env=env)
    ok = rc == 0 and json.loads(out).get("name") == n1
    report(ok, "9 GITLAB_TOKEN=<token> glab api uses the token (the stored OAuth login gets 400 on /self)")

    # 7. self-rotate.
    s, j, _ = tok(L, "POST", "/personal_access_tokens/self/rotate", {"expires_at": TOMORROW})
    if s == 200:
        old = L
        L = j["token"]
        created.pop(t1["id"], None)
        created[j["id"]] = j.get("name", n1)
        s_old, _, _ = tok(old, "GET", "/user")
        s_new, k, _ = tok(L, "GET", "/personal_access_tokens/self")
        same = sorted(json.dumps(g, sort_keys=True) for g in (k or {}).get("granular_scopes", [])) == \
               sorted(json.dumps(g, sort_keys=True) for g in LIMITED) or \
               {g.get("access") for g in (k or {}).get("granular_scopes", [])} == {"user", "all_memberships"}
        report(s_old == 401 and s_new == 200 and same and k.get("name") == n1,
               f"7 self-rotate: old token {s_old}, new token {s_new}, grant kept: {same}, name kept: {bool(k and k.get('name') == n1)}")
    else:
        report(False, f"7 self-rotate (status {s})")
finally:
    # Revoke every token this run made, each after owner + exact-name check.
    for tid, tname in list(created.items()):
        rc, out, _ = glab(f"/personal_access_tokens/{tid}")
        g = json.loads(out) if rc == 0 else {}
        if g.get("user_id") == me and g.get("name") == tname:
            rc, _, _ = glab("-X", "DELETE", f"/personal_access_tokens/{tid}")
            report(rc == 0, "cleanup: revoked a token of this run")
        else:
            report(False, "cleanup: a token of this run failed the owner/name check; not revoked")

print(f"fails: {fails}")
raise SystemExit(1 if fails else 0)
