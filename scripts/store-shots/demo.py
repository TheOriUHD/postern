#!/usr/bin/env python3
"""demo.py <out>: the built-in demo as if it were 9:41 this morning, tidied for App Store pictures."""
import datetime as d
import json
import pathlib
import sys

root = pathlib.Path(__file__).resolve().parents[2]
demo = json.loads((root / "apps/ios/Resources/demo.json").read_text())
captured = d.datetime.fromisoformat(demo["capturedAt"].replace("Z", "+00:00"))
now = d.datetime.now().astimezone()
nine = now.replace(hour=9, minute=41, second=0, microsecond=0)
# The app moves the mail by the time since capturedAt; this makes "now" 9:41 today.
demo["capturedAt"] = (captured.replace(hour=9, minute=41, second=0) + (now - nine)).strftime("%Y-%m-%dT%H:%M:%SZ")
for f in demo["bootstrap"]["folderPrefs"] + demo["bootstrap"]["folders"]:
    f["favorite"] = False
for b in demo["bodies"].values():  # no real companies in the pictures
    if b.get("trackersBlocked"):
        b["trackers"] = ["MailPixel", "OpenTrack"][: max(1, b["trackersBlocked"] - 1)]
pathlib.Path(sys.argv[1]).write_text(json.dumps(demo))
