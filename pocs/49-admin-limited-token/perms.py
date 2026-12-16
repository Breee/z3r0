#!/usr/bin/env python3
"""PoC 49 helper: which fine-grained permission names GitLab accepts.

Mints one throwaway token per candidate for the signed-in user's own account
(expires tomorrow), revokes it at once after an owner and exact-name check.
Prints only the permission name and accepted/refused. Needs: glab, HOST.
"""
import json, os, secrets, subprocess, datetime

HOST = os.environ.get("HOST", "gitlab.com")
TOMORROW = (datetime.date.today() + datetime.timedelta(days=1)).isoformat()


def glab(*args, body=None):
    p = subprocess.run(["glab", "api", "--hostname", HOST, *args], input=body,
                       capture_output=True, text=True)
    return p.returncode, p.stdout


me = json.loads(glab("/user")[1])["id"]
CANDIDATES = [
    ("user", "read_user"),
    ("user", "create_personal_access_token"),
    ("user", "read_personal_access_token"),
    ("user", "revoke_personal_access_token"),
    ("user", "rotate_personal_access_token"),
    ("all_memberships", "read_project"),
    ("all_memberships", "read_protected_branch"),
    ("all_memberships", "read_ci_variable"),
    ("all_memberships", "read_variable"),
    ("all_memberships", "read_project_variable"),
]
for access, perm in CANDIDATES:
    name = "poc49-" + secrets.token_hex(16)
    body = json.dumps({"name": name, "expires_at": TOMORROW,
                       "granular_scopes": [{"access": access, "permissions": [perm]}]})
    rc, out = glab("-X", "POST", "/user/personal_access_tokens",
                   "-H", "Content-Type: application/json", "--input", "-", body=body)
    ok = False
    if rc == 0:
        t = json.loads(out)
        tid = t.get("id")
        rc2, got = glab(f"/personal_access_tokens/{tid}")
        g = json.loads(got) if rc2 == 0 else {}
        if g.get("user_id") == me and g.get("name") == name:
            glab("-X", "DELETE", f"/personal_access_tokens/{tid}")
            ok = True
        else:
            print("STOP: minted token failed the owner/name check; not revoked by this script")
            raise SystemExit(1)
    print(f"{access:16} {perm:32} {'accepted' if ok else 'refused'}")
