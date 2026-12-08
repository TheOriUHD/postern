# Security policy

A Postern Hub holds the keys to every mailbox of its users. We take reports seriously
and appreciate your help.

## Reporting a vulnerability

**Please do not open a public issue for security problems.**

Use **GitHub private vulnerability reporting**: on the
[repository](https://github.com/TheOriUHD/postern), go to
**Security → Advisories → Report a vulnerability**.

Please include:

- what is affected (Hub, push relay, web, desktop or mobile app) and the version
  (`postern-hub version`, or the app's About screen);
- steps to reproduce, or a proof of concept;
- the impact as you understand it;
- whether you'd like to be credited, and how.

Remove any real mail content, passwords or tokens from logs before you send them.

## What to expect

- We acknowledge your report within **3 working days**.
- We confirm the issue and agree on a timeline with you, normally within **14 days**.
- We fix it in a security release and publish an advisory. We credit you unless you prefer
  not to be named.
- Please give us reasonable time to release a fix before you disclose publicly. We aim for
  90 days or less.

These are goals for a small volunteer project, not a contractual SLA.

## Supported versions

Security fixes go into the **latest minor release**. Self-hosted Hubs should stay on the
latest release; the Hub admin panel shows when an update is available. Older minor releases
get fixes only for critical issues, at the maintainers' discretion, until 1.0.

## Scope

In scope:

- the Hub (`hub/`), including its API, web app, CLI and packaging;
- the push relay (`relay/`);
- the web, desktop and mobile apps;
- release artifacts (binaries, packages, Docker images) and the install script.

Out of scope:

- vulnerabilities in your own reverse proxy, VPN, operating system or mail provider;
- attacks that need an already compromised Hub host or admin account;
- missing hardening on a Hub that was deliberately configured insecurely
  (for example `POSTERN_DEV=1` in production);
- social engineering of maintainers or users.

## Verifying releases

Release files have an Ed25519 signature (`.sig`) made with Postern's update key; the apps, the
Hub and the installer check it. What is signed and what is not:
[docs/security.md](docs/security.md#verifying-releases).

More about the security design: [docs/security.md](docs/security.md).
