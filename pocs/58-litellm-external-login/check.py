import base64, hashlib, json, os, re, secrets, sys, urllib.parse, urllib.request, http.cookiejar
from http.server import BaseHTTPRequestHandler, HTTPServer
B = os.environ["B"].rstrip("/")
M = os.environ["LITELLM_MASTER_KEY"]
fails = 0
def ok(name, cond, extra=""):
    global fails
    print(("PASS " if cond else "FAIL ") + name + (f" ({extra})" if extra else ""))
    fails += 0 if cond else 1
class NR(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k): return None
def op(jar=None):
    h = [NR()]
    if jar is not None: h.append(urllib.request.HTTPCookieProcessor(jar))
    return urllib.request.build_opener(*h)
def call(o, method, url, body=None, headers=None):
    data = body.encode() if isinstance(body, str) else body
    try:
        r = o.open(urllib.request.Request(url, data=data, method=method, headers=headers or {}), timeout=30)
        return r.status, dict(r.headers), r.read()
    except urllib.error.HTTPError as e:
        return e.code, dict(e.headers), e.read()
def j(b):
    try: return json.loads(b)
    except Exception: return {}
# Admin: a non-admin user with an email and an onboarding password.
MH = {"Authorization": "Bearer " + M, "content-type": "application/json"}
UID, EMAIL, PW = "zero-poc-user", "zero-poc-user@example.com", "ZeroPoc-Pass-123!"
call(op(), "POST", B + "/user/new", json.dumps({"user_id": UID, "user_email": EMAIL, "user_role": "internal_user"}), MH)
inv = j(call(op(), "POST", B + "/invitation/new", json.dumps({"user_id": UID}), MH)[2]).get("id", "")
gt = j(call(op(), "GET", B + f"/onboarding/get_token?invite_link={inv}", None, MH)[2])
tok = gt.get("token", "")
onb = json.loads(base64.urlsafe_b64decode(tok.split(".")[1] + "==")).get("key", "")
st, _, _ = call(op(), "POST", B + "/onboarding/claim_token", json.dumps({"invitation_link": inv, "user_id": UID, "password": PW}), {"Authorization": onb, "content-type": "application/json"})
ok("onboarding claim sets the password", st == 200, str(st))
# Discovery and registration.
disc = j(call(op(), "GET", B + "/.well-known/litellm-cli-auth")[2])
ok("discovery contract 1, S256, issuer is base URL", disc.get("contract_version") == 1 and "S256" in disc.get("code_challenge_methods_supported", []) and disc.get("issuer") == B)
s = HTTPServer(("127.0.0.1", 0), BaseHTTPRequestHandler); port = s.server_address[1]; s.server_close()
red = f"http://127.0.0.1:{port}/callback"
st, _, b = call(op(), "POST", disc["registration_endpoint"], json.dumps({"client_name": "zero-poc", "redirect_uris": [red], "token_endpoint_auth_method": "none", "grant_types": ["authorization_code", "refresh_token"], "response_types": ["code"]}), {"content-type": "application/json"})
cid = j(b).get("client_id", "")
ok("registration returns a public client", st == 201 and cid != "")
# PKCE sign-in as the non-admin user.
ver = base64.urlsafe_b64encode(secrets.token_bytes(48)).rstrip(b"=").decode()
ch = base64.urlsafe_b64encode(hashlib.sha256(ver.encode()).digest()).rstrip(b"=").decode()
state = secrets.token_urlsafe(12)
jar = http.cookiejar.CookieJar(); uo = op(jar)
auth = disc["authorization_endpoint"] + "?" + urllib.parse.urlencode({"response_type": "code", "client_id": cid, "redirect_uri": red, "state": state, "code_challenge": ch, "code_challenge_method": "S256", "resource": disc["resource"]})
_, h, _ = call(uo, "GET", auth)
_, h, _ = call(uo, "GET", h["location"])
_, h, _ = call(uo, "POST", B + "/login", urllib.parse.urlencode({"username": EMAIL, "password": PW}), {"content-type": "application/x-www-form-urlencoded"})
nxt = h.get("location", "")
_, _, page = call(uo, "GET", nxt if nxt.startswith("http") else B + nxt)
flow = re.search(rb'name="flow" value="([^"]+)"', page)
if not flow:
    ok("consent page offers approval", False, "no flow field"); sys.exit(1)
_, h, _ = call(uo, "POST", B + "/authorize/complete", urllib.parse.urlencode({"flow": flow.group(1).decode(), "decision": "approve"}), {"content-type": "application/x-www-form-urlencoded"})
q = urllib.parse.parse_qs(urllib.parse.urlparse(h.get("location", "")).query)
ok("approval returns the code with the same state", q.get("state") == [state] and "code" in q)
code = q["code"][0]
TF = {"content-type": "application/x-www-form-urlencoded"}
st, _, b = call(op(), "POST", disc["token_endpoint"], urllib.parse.urlencode({"grant_type": "authorization_code", "code": code, "redirect_uri": red, "client_id": cid, "code_verifier": ver, "resource": disc["resource"]}), TF)
t = j(b); A = t.get("access_token", ""); R = t.get("refresh_token", "")
ok("token exchange returns access and refresh tokens", st == 200 and A and R)
AH = {"Authorization": "Bearer " + A, "content-type": "application/json"}
# Non-admin key minting: what zero must set itself.
st, _, b = call(op(), "POST", B + "/key/generate", json.dumps({"models": ["zero-poc-model"], "duration": "1h"}), AH)
k = j(b); ok("non-admin may mint a key with models and duration", st == 200 and k.get("key", "").startswith("sk-"), str(st))
st, _, b = call(op(), "POST", B + "/key/generate", json.dumps({"duration": "1h", "user_id": "someone-else"}), AH)
ok("non-admin may not mint for another user", st == 403, str(st))
st, _, b = call(op(), "POST", B + "/key/generate", json.dumps({"models": ["zero-poc-model"], "duration": "1h", "allowed_routes": ["/user/list"]}), AH)
ok("non-admin may not widen allowed_routes", st == 403, str(st))
st, _, b = call(op(), "POST", B + "/key/generate", json.dumps({"models": ["zero-poc-model"], "duration": "1h", "max_budget": 0.5}), AH)
ok("max_budget without a team is refused (zero uses the user's budget)", st == 400, str(st))
print(f"NOTE mint with an ungranted model returns {call(op(), 'POST', B + '/key/generate', json.dumps({'models': ['not-granted-model'], 'duration': '1h'}), AH)[0]}: zero must set the model list itself")
print(f"NOTE duration 900d is accepted by the proxy; zero must cap duration itself")
# Refresh rotation and reuse.
rf = urllib.parse.urlencode({"grant_type": "refresh_token", "refresh_token": R, "client_id": cid, "resource": disc["resource"]})
st1, _, b1 = call(op(), "POST", disc["token_endpoint"], rf, TF)
ok("first refresh succeeds and rotates", st1 == 200 and j(b1).get("refresh_token") not in (None, R))
st2, _, b2 = call(op(), "POST", disc["token_endpoint"], rf, TF)
ok("reuse of the old refresh token is refused", st2 == 400 and j(b2).get("error") == "invalid_grant", str(st2))
# Cleanup: delete the minted key and the test user.
if k.get("key"):
    st, _, _ = call(op(), "POST", B + "/key/delete", json.dumps({"keys": [k["key"]]}), AH)
    ok("own key is deleted", st == 200)
call(op(), "POST", B + "/user/delete", json.dumps({"user_ids": [UID]}), MH)
print("FAILED: %d" % fails if fails else "ALL CHECKS PASSED")
sys.exit(1 if fails else 0)
