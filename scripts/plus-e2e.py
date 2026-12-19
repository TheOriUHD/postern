#!/usr/bin/env python3
"""End-to-end check of Postern+ against the real local stack.

Starts scripts/plus-dev.sh on its own port and data folder (the built binaries and portal,
real Hub processes), then drives it over HTTP like the portal does: portal pages, sign-up with
the emailed code (from the log mailer), a Hub, the Hub's own API, checkout with a test card,
a renewal through the dev clock, the invoice PDF, and account deletion (the Hub's folder must
go away). Stops everything it started at the end.

The encryption password, unlock, OIDC and app sign-in need the browser-side crypto; they're
covered by `go test ./internal/plus/` (TestPlusFlow), which runs the same binaries.

Usage: scripts/plus-e2e.py [--keep]   (--keep leaves the temporary data folder)
Needs only Python 3's standard library.
"""

import http.cookiejar
import json
import os
import re
import secrets
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PORT = int(os.environ.get("PLUS_E2E_PORT", "8795"))
BASE = f"http://localhost:{PORT}"
HUB_PORTS = os.environ.get("PLUS_E2E_HUB_PORTS", "8900-8949")
PASSWORD = "correct horse battery"

step_no = 0


def step(msg):
    global step_no
    step_no += 1
    print(f"[{step_no:2}] {msg}", flush=True)


def fail(msg):
    print(f"FAIL: {msg}", file=sys.stderr, flush=True)
    raise SystemExit(1)


class Client:
    def __init__(self):
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))

    def call(self, method, url, body=None, headers=None, raw=False):
        if not url.startswith("http"):
            url = BASE + url
        data = None
        h = {"Accept-Language": "en"}
        if method not in ("GET", "HEAD") and url.startswith(BASE):
            h["X-Postern-Plus"] = "1"
        if body is not None:
            data = json.dumps(body).encode()
            h["Content-Type"] = "application/json"
        h.update(headers or {})
        req = urllib.request.Request(url, data=data, method=method, headers=h)
        try:
            with self.opener.open(req, timeout=60) as res:
                payload = res.read()
                status = res.status
                ctype = res.headers.get("Content-Type", "")
        except urllib.error.HTTPError as e:
            payload = e.read()
            status = e.code
            ctype = e.headers.get("Content-Type", "")
        if raw:
            return status, payload, ctype
        try:
            return status, json.loads(payload) if payload else None
        except ValueError:
            return status, payload.decode(errors="replace")

    def want(self, code, method, url, body=None, what=""):
        status, data = self.call(method, url, body)
        if status != code:
            fail(f"{what or method + ' ' + url}: {status} {data} (want {code})")
        return data


def wait_for(what, fn, timeout=60.0, every=0.2):
    end = time.time() + timeout
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(every)
    fail(f"timed out waiting for {what}")


def mail_code(log_path, to, kind):
    """The 6-digit code in the last logged email of that kind to that address."""

    def find():
        with open(log_path, encoding="utf-8", errors="replace") as f:
            lines = [l for l in f if "email (not sent" in l and f"kind={kind}" in l and to in l]
        if not lines:
            return None
        m = re.search(r"\b(\d{6})\b", lines[-1].split("text=", 1)[-1])
        return m.group(1) if m else None

    return wait_for(f"the {kind} email to {to}", find, timeout=20)


def main():
    keep = "--keep" in sys.argv
    data = tempfile.mkdtemp(prefix="plus-e2e-")
    log_path = os.path.join(data, "service.log")
    env = dict(os.environ, PLUS_DEV_PORT=str(PORT), PLUS_DEV_DATA=os.path.join(data, "plus"),
               POSTERN_PLUS_LOCAL_PORTS=HUB_PORTS, POSTERN_PLUS_LOG_LEVEL="info",
               POSTERN_PLUS_BILLING="fake", POSTERN_PLUS_BETA_CODES="E2E-ACCESS")
    step(f"starting the stack on {BASE} (data {data})")
    log = open(log_path, "w")
    proc = subprocess.Popen(["bash", os.path.join(ROOT, "scripts", "plus-dev.sh")], cwd=ROOT, env=env,
                            stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
    ok = False
    hub_dir = None
    try:
        def healthy():
            if proc.poll() is not None:
                fail(f"the service exited ({proc.returncode}); log: {log_path}")
            try:
                with urllib.request.urlopen(BASE + "/healthz", timeout=2) as r:
                    return r.status == 200
            except Exception:
                return False

        wait_for("the service", healthy, timeout=300, every=0.5)
        c = Client()

        step("portal pages are served (SPA fallback, security headers)")
        status, body, ctype = c.call("GET", "/", raw=True)
        if status != 200 or b'id="root"' not in body or "text/html" not in ctype:
            fail(f"portal index: {status} {ctype}")
        status, body, _ = c.call("GET", "/signup", raw=True)
        if status != 200 or b'id="root"' not in body:
            fail(f"portal /signup: {status}")
        cfg = c.want(200, "GET", "/api/config")
        if not cfg.get("plans"):
            fail(f"config without plans: {cfg}")
        c.want(401, "GET", "/api/session")

        email = f"e2e-{secrets.token_hex(4)}@example.com"
        step(f"sign-up as {email}")
        start = c.want(200, "POST", "/api/signup/start", {"email": email, "lang": "en", "betaCode": "E2E-ACCESS"})
        code = mail_code(log_path, email, "signup_code")
        tok = c.want(200, "POST", "/api/signup/verify", {"signupId": start["signupId"], "code": code})
        sess = c.want(200, "POST", "/api/signup/complete",
                      {"signupToken": tok["signupToken"], "name": "E2E", "password": PASSWORD})
        if sess.get("needs") != ["plan"]:
            fail(f"after sign-up: {sess}")

        step("pick Postern+ (monthly): trial and a new Hub")
        c.want(202, "POST", "/api/hub", {"plan": "plus", "period": "month"})

        def running():
            s = c.want(200, "GET", "/api/session")
            h = s.get("hub") or {}
            if h.get("status") == "failed":
                fail(f"provisioning failed; log: {log_path}")
            return s if h.get("status") == "running" and h.get("hubUserId") else None

        sess = wait_for("the Hub", running, timeout=90)
        hub = sess["hub"]
        hub_dir = os.path.join(data, "plus", "hubs", hub["id"])
        if not os.path.isdir(hub_dir):
            fail(f"no Hub folder at {hub_dir}")
        if sess["subscription"]["status"] != "trial":
            fail(f"subscription: {sess['subscription']}")

        step(f"the Hub answers at {hub['url']} in hosted mode")
        status, info = c.call("GET", hub["url"] + "/api/v1/info")
        if status != 200 or not info.get("hosted") or info.get("auth", {}).get("password"):
            fail(f"hub info: {status} {info}")
        status, _ = c.call("GET", hub["url"] + "/hosted/v1/status")
        if status != 401:
            fail(f"/hosted/v1/status without the secret: {status}")

        step("checkout with a declined card, then 4242")
        co = c.want(200, "POST", "/api/subscription/checkout", {"plan": "plus", "period": "month"})
        cid = co["url"].rsplit("/", 1)[-1]
        chk = c.want(200, "GET", f"/api/checkout/{cid}")
        if not chk.get("testCards"):
            fail(f"checkout: {chk}")
        card = {"expMonth": 12, "expYear": time.gmtime().tm_year + 2, "cvc": "123", "name": "E2E"}
        status, err = c.call("POST", f"/api/checkout/{cid}/pay", dict(card, cardNumber="4000000000000002"))
        if status != 402 or err["error"]["code"] != "card_declined":
            fail(f"declined card: {status} {err}")
        c.want(200, "POST", f"/api/checkout/{cid}/pay", dict(card, cardNumber="4242424242424242"))
        sub = c.want(200, "GET", "/api/subscription")
        if sub["status"] != "active" or (sub.get("paymentMethod") or {}).get("last4") != "4242":
            fail(f"after checkout: {sub}")

        step("operator flag through the CLI; renewal through the dev clock")
        cli_env = dict(os.environ, POSTERN_PLUS_ENV="development", POSTERN_PLUS_BILLING="fake", POSTERN_PLUS_DATA_DIR=os.path.join(data, "plus"))
        out = subprocess.run([os.path.join(ROOT, "hub", "bin", "postern-plus"), "operator", "add", email],
                             env=cli_env, capture_output=True, text=True)
        if out.returncode != 0:
            fail(f"operator add: {out.stderr}")
        c.want(200, "POST", "/api/ops/dev/clock", {"subscriptionId": sub["id"], "event": "renewal"})
        invoices = c.want(200, "GET", "/api/billing/invoices")
        if len(invoices) != 1 or invoices[0]["status"] != "paid" or invoices[0]["total"] != 400:
            fail(f"invoices: {invoices}")
        status, pdf, ctype = c.call("GET", invoices[0]["pdfUrl"], raw=True)
        if status != 200 or not pdf.startswith(b"%PDF-") or "application/pdf" not in ctype:
            fail(f"invoice pdf: {status} {ctype}")
        ops = c.want(200, "GET", "/api/ops/customers?q=" + email.split("@")[0])
        if len(ops["items"]) != 1:
            fail(f"ops customers: {ops}")

        step("delete the account: the Hub stops and its folder goes away")
        c.want(202, "POST", "/api/account/delete", {"password": PASSWORD, "confirm": email})
        c.want(401, "GET", "/api/session")
        wait_for("the Hub folder to be removed", lambda: not os.path.exists(hub_dir), timeout=30)
        status, _ = Client().call("POST", "/api/signin", {"email": email, "password": PASSWORD})
        if status != 401:
            fail(f"sign-in after deletion: {status}")
        ok = True
    finally:
        step("stopping the stack")
        try:
            os.killpg(proc.pid, signal.SIGTERM)
            proc.wait(timeout=30)
        except (ProcessLookupError, subprocess.TimeoutExpired):
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
        log.close()
        if ok and not keep:
            shutil.rmtree(data, ignore_errors=True)
        else:
            print(f"data and log kept in {data}")
    print("PASS: Postern+ end-to-end")


if __name__ == "__main__":
    main()
