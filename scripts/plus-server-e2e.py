#!/usr/bin/env python3
# Postern+ on a server installed with deploy/plus/install.sh (run it there as root):
# beta code, sign-up (code from the log mailer in the journal), a Hub through systemd and
# polkit, the Hub through Caddy (on-demand TLS, Unix socket), checkout with 4242, a restart of
# postern-plus, deletion (the Hub stops and its data is cleaned). Needs POSTERN_PLUS_MAILER=log
# (staging). Tested on an Ubuntu 24.04 VM with --plus-host plus.localhost --hub-domain hub.localhost.
#
#   sudo PLUS_URL=https://plus.localhost python3 plus-server-e2e.py    (KEEP=1 keeps the Hub)
import json, os, re, secrets, ssl, subprocess, sys, time, urllib.request, urllib.error, http.cookiejar
BASE = os.environ.get("PLUS_URL", "https://plus.localhost")
PASSWORD = "correct horse battery"
ctx = ssl.create_default_context(); ctx.check_hostname = False; ctx.verify_mode = ssl.CERT_NONE
jar = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx), urllib.request.HTTPCookieProcessor(jar))
def step(m): print("==>", m, flush=True)
def fail(m): print("FAIL:", m, flush=True); sys.exit(1)
def call(method, url, body=None):
    if url.startswith("/"): url = BASE + url
    h = {"Content-Type": "application/json", "Origin": BASE}
    if method not in ("GET", "HEAD") and url.startswith(BASE): h["X-Postern-Plus"] = "1"
    req = urllib.request.Request(url, data=json.dumps(body).encode() if body is not None else None, method=method, headers=h)
    try:
        with op.open(req, timeout=30) as r: raw = r.read(); st = r.status
    except urllib.error.HTTPError as e: raw = e.read(); st = e.code
    try: return st, json.loads(raw or b"null")
    except Exception: return st, raw
def want(code, m, u, b=None):
    st, j = call(m, u, b)
    if st != code: fail(f"{m} {u}: {st} {j}")
    return j
def wait(what, fn, t=90):
    end = time.time() + t
    while time.time() < end:
        v = fn()
        if v: return v
        time.sleep(0.5)
    fail("timed out: " + what)
def sh(c): return subprocess.run(c, shell=True, capture_output=True, text=True)
def code_for(to, kind):
    def f():
        out = sh(f"journalctl -u postern-plus --no-pager -o cat --since '-5min'").stdout.splitlines()
        ls = [l for l in out if "email (not sent" in l and f"kind={kind}" in l and to in l]
        if not ls: return None
        m = re.search(r"\b(\d{6})\b", ls[-1].split("text=", 1)[-1]); return m.group(1) if m else None
    return wait(kind, f, 20)

beta = "VMTEST" + secrets.token_hex(2).upper()
r = sh(f"postern-plus-admin beta-code add --code {beta}")
if r.returncode: fail("beta-code add: " + r.stderr + r.stdout)
step("portal through Caddy")
st, _ = call("GET", "/");  st == 200 or fail(f"portal {st}")
email = f"vm-{secrets.token_hex(3)}@example.com"
step("sign-up " + email)
s = want(200, "POST", "/api/signup/start", {"email": email, "lang": "de", "betaCode": beta})
tok = want(200, "POST", "/api/signup/verify", {"signupId": s["signupId"], "code": code_for(email, "signup_code")})
want(200, "POST", "/api/signup/complete", {"signupToken": tok["signupToken"], "name": "VM", "password": PASSWORD})
step("Hub via systemd + polkit")
want(202, "POST", "/api/hub", {"plan": "plus", "period": "month"})
def running():
    j = want(200, "GET", "/api/session"); h = j.get("hub") or {}
    if h.get("status") == "failed": fail("provisioning failed: " + json.dumps(h))
    return j if h.get("status") == "running" and h.get("hubUserId") else None
sess = wait("hub", running); hub = sess["hub"]; hid = hub["id"]
print("   hub", hid, hub["url"], "sub", sess["subscription"]["status"])
print("  ", sh(f"systemctl is-active postern-hub@{hid}").stdout.strip(), sh(f"systemctl show -p User,MainPID postern-hub@{hid} --value").stdout.split())
print("   socket:", sh(f"ls -l /run/postern-hubs/{hid}/").stdout.strip().splitlines()[-1:])
step("Hub through Caddy (on-demand TLS, unix socket)")
st, info = call("GET", hub["url"] + "/api/v1/info")
if st != 200 or not info.get("hosted"): fail(f"hub info {st} {info}")
print("   hosted:", info.get("hosted"), "plusPortal:", info.get("plusPortal"))
st, _ = call("GET", hub["url"] + "/hosted/v1/status"); st == 404 or fail(f"/hosted via Caddy: {st}")
if want(200, "GET", "/api/config").get("billing"):
    step("checkout 4242")
    co = want(200, "POST", "/api/subscription/checkout", {"plan": "plus", "period": "month"}); cid = co["url"].rsplit("/", 1)[-1]
    card = {"expMonth": 12, "expYear": time.gmtime().tm_year + 2, "cvc": "123", "name": "VM"}
    want(200, "POST", f"/api/checkout/{cid}/pay", dict(card, cardNumber="4242424242424242"))
    print("   sub:", want(200, "GET", "/api/subscription")["status"])
else:
    step("billing is off: nothing to check out")
    want(404, "POST", "/api/subscription/checkout", {"plan": "plus", "period": "month"})
step("restart postern-plus: the Hub keeps running")
sh("systemctl restart postern-plus"); time.sleep(4)
print("  ", sh(f"systemctl is-active postern-hub@{hid} postern-plus").stdout.split())
if os.environ.get("KEEP"): print("KEPT", hid); sys.exit(0)
step("delete: Hub stops, its state is cleaned")
wait("re-login", lambda: call("POST", "/api/signin", {"email": email, "password": PASSWORD})[0] == 200, 30)
want(202, "POST", "/api/account/delete", {"password": PASSWORD, "confirm": email})
wait("hub stopped", lambda: sh(f"systemctl is-active postern-hub@{hid}").stdout.strip() in ("inactive", "failed", "unknown"), 30)
wait("state cleaned", lambda: not os.path.exists(f"/var/lib/private/postern-hubs/{hid}") and not os.path.exists(f"/etc/postern-plus/hubs/{hid}.env"), 30)
print("PASS")
