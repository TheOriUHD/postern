#!/usr/bin/env python3
"""Puts the captions around the raw window shots: raw/store-*.png -> store-*.png (2560x1600, no alpha).
Needs Google Chrome and ffmpeg. Run it again after new shots or a copy change."""
import base64, pathlib, subprocess, tempfile

here = pathlib.Path(__file__).resolve().parent
chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
font = base64.b64encode((here / "../../site/public/fonts/instrument-sans-latin-wght-normal.woff2").read_bytes()).decode()

SHOTS = [
    ("store-1-conversation", "All your mail in one inbox", "Work and personal together, each marked with its color", False),
    ("store-2-newsletter", "Newsletters, minus the spying", "Known tracking pixels are removed from every message", False),
    ("store-3-reply", "Reply right where you read", "Your answer sits below the conversation", False),
    ("store-4-palette", "Everything is a keystroke away", "Archive, snooze, search and jump without the mouse", False),
    ("store-5-dark", "Your mail stays with you", "Your own Hub, and a copy of your mail on your Mac", True),
]

PAGE = """<!doctype html><meta charset="utf-8"><style>
@font-face {{ font-family: I; src: url(data:font/woff2;base64,{font}) format("woff2"); font-weight: 400 700; }}
* {{ margin: 0; padding: 0; }}
body {{ width: 2560px; height: 1600px; overflow: hidden; position: relative; font-family: I; text-align: center;
       background: {bg}; color: #fff; -webkit-font-smoothing: antialiased; }}
.arch {{ position: absolute; left: 130px; top: 268px; width: 2300px; height: 1400px;
        border-radius: 1150px 1150px 0 0; background: {arch}; }}
h1 {{ position: absolute; top: 66px; width: 100%; font-size: 108px; line-height: 1.1; font-weight: 600; letter-spacing: -0.022em; }}
p {{ position: absolute; top: 202px; width: 100%; font-size: 46px; line-height: 1.3; color: {sub}; }}
img {{ position: absolute; left: 300px; top: 318px; width: 1960px; height: 1225px; border-radius: 40px;
      box-shadow: 0 0 0 1px {edge}, 0 50px 100px -30px rgba(4, 10, 40, 0.6), 0 16px 40px -16px rgba(4, 10, 40, 0.45); }}
</style><div class="arch"></div><h1>{title}</h1><p>{subtitle}</p><img src="{shot}">"""

with tempfile.TemporaryDirectory() as tmp:
    tmp = pathlib.Path(tmp)
    for name, title, subtitle, dark in SHOTS:
        page = tmp / f"{name}.html"
        page.write_text(PAGE.format(
            font=font, title=title, subtitle=subtitle, shot=(here / "raw" / f"{name}.png").as_uri(),
            bg="linear-gradient(180deg, #151a2b, #0b0d12)" if dark else "linear-gradient(180deg, #3563e9, #2241b3)",
            arch="rgba(91, 130, 247, 0.13)" if dark else "rgba(255, 255, 255, 0.09)",
            sub="rgba(241, 242, 245, 0.68)" if dark else "rgba(255, 255, 255, 0.82)",
            edge="rgba(255, 255, 255, 0.14)" if dark else "rgba(4, 10, 40, 0.14)"))
        shot = tmp / f"{name}.png"
        subprocess.run([chrome, "--headless=new", f"--user-data-dir={tmp}/profile", "--disable-background-networking",
                        "--hide-scrollbars", "--force-device-scale-factor=1", "--window-size=2560,1600",
                        f"--screenshot={shot}", page.as_uri()], check=True, capture_output=True, timeout=90)
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", str(shot), "-pix_fmt", "rgb24", str(here / f"{name}.png")], check=True)
        print(name)
