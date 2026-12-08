#!/usr/bin/env python3
"""App Store media: headlines around the raw screenshots.

    apps/mac/store/raw/*.png          -> apps/mac/store/*.png
    apps/mobile/store/ios/raw/<set>/  -> apps/mobile/store/ios/<set>/

Output has the same pixel size as the Apple slot and no alpha. Needs Google Chrome and ffmpeg.
Run it again after new screenshots or a change of wording. (Watch screenshots stay unframed.)"""
import base64, pathlib, subprocess, tempfile

root = pathlib.Path(__file__).resolve().parent.parent
chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
font = base64.b64encode((root / "apps/site/public/fonts/instrument-sans-latin-wght-normal.woff2").read_bytes()).decode()

MAC = [
    ("store-1-conversation.png", "Every mailbox, already here", "Sign in once. Your accounts come with you."),
    ("store-2-newsletter.png", "Newsletters, minus the spying", "Known tracking pixels are removed from every message"),
    ("store-3-reply.png", "Reply right where you read", "Your answer sits below the conversation"),
    ("store-4-palette.png", "Everything is a keystroke away", "Archive, snooze, search and jump without the mouse"),
    ("store-5-dark.png", "Right at home on your Mac", "A native app that keeps working offline"),
]
IOS = [
    ("01-inbox.jpg", "Every mailbox,<br>already here", "Sign in once. Your accounts come with you."),
    ("02-thread.jpg", "Reply as the<br>right you", "Your answer leaves from the right address"),
    ("03-mailboxes.jpg", "Work and life,<br>side by side", "One inbox, or one Space at a time"),
    ("04-search.jpg", "Find it<br>in seconds", "Search every mailbox at once"),
]
# The demo build's "sample mail" line is painted out: (top, bottom) as a share of the height.
DEMO_LINE = {("iphone", "01-inbox.jpg"): (0.1755, 0.1990), ("iphone-6.3", "01-inbox.jpg"): (0.1755, 0.1990),
             ("ipad", "01-inbox.jpg"): (0.1005, 0.1170), ("ipad", "03-mailboxes.jpg"): (0.9150, 0.9380)}

BASE = """<!doctype html><meta charset="utf-8"><style>
@font-face {{ font-family: I; src: url(data:font/woff2;base64,{font}) format("woff2"); font-weight: 400 700; }}
* {{ margin: 0; padding: 0; box-sizing: content-box; }}
body {{ width: {w}px; height: {h}px; overflow: hidden; position: relative; font-family: I; text-align: center;
       background: {bg}; color: #fff; -webkit-font-smoothing: antialiased; }}
.arch {{ position: absolute; left: {al}px; top: {at}px; width: {aw}px; height: {h}px;
        border-radius: {ar}px {ar}px 0 0; background: {arch}; }}
h1 {{ position: absolute; top: {ht}px; width: 100%; font-size: {hs}px; line-height: 1.06; font-weight: 600; letter-spacing: -0.022em; }}
p {{ position: absolute; top: {pt}px; left: 6%; width: 88%; font-size: {ps}px; line-height: 1.3; color: {sub}; }}
</style><div class="arch"></div><h1>{title}</h1><p>{subtitle}</p>"""


def colors(dark):
    return dict(bg="linear-gradient(180deg, #151a2b, #0b0d12)" if dark else "linear-gradient(180deg, #3563e9, #2241b3)",
                arch="rgba(91, 130, 247, 0.13)" if dark else "rgba(255, 255, 255, 0.09)",
                sub="rgba(241, 242, 245, 0.68)" if dark else "rgba(255, 255, 255, 0.82)")


def mac_page(shot, title, subtitle, dark):
    edge = "rgba(255, 255, 255, 0.14)" if dark else "rgba(4, 10, 40, 0.14)"
    return BASE.format(font=font, w=2560, h=1600, al=130, at=268, aw=2300, ar=1150, ht=66, hs=108, pt=202, ps=46,
                       title=title, subtitle=subtitle, **colors(dark)) + (
        f'<img src="{shot}" style="position:absolute;left:300px;top:318px;width:1960px;height:1225px;border-radius:40px;'
        f'box-shadow:0 0 0 1px {edge},0 50px 100px -30px rgba(4,10,40,.6),0 16px 40px -16px rgba(4,10,40,.45)">')


def ios_page(shot, title, subtitle, w, h, pad, patch):
    sw = round(w * (0.80 if pad else 0.765))           # screen width
    sh = round(sw * h / w)
    bezel = round(w * (0.016 if pad else 0.018))
    radius = round(sw * (0.040 if pad else 0.135))
    left = (w - sw) // 2 - bezel
    top = h - sh - 2 * bezel - round(h * 0.016)
    hs = round(w * (0.060 if pad else 0.098))
    ht = round(h * (0.030 if pad else 0.036))
    pt = ht + round(hs * (1.06 if pad else 2.12)) + round(h * 0.010)
    ps = round(w * (0.027 if pad else 0.040))
    html = BASE.format(font=font, w=w, h=h, al=-round(w * 0.12), at=round(h * 0.185), aw=round(w * 1.24), ar=round(w * 0.62),
                       ht=ht, hs=hs, pt=pt, ps=ps, title=title, subtitle=subtitle, **colors(False))
    html += (f'<div style="position:absolute;left:{left}px;top:{top}px;width:{sw}px;height:{sh}px;border:{bezel}px solid #0b0d12;'
             f'border-radius:{radius + bezel}px;box-shadow:0 0 0 2px rgba(255,255,255,.22),0 60px 120px -40px rgba(4,10,40,.65)">'
             f'<div style="position:relative;width:{sw}px;height:{sh}px;border-radius:{radius}px;overflow:hidden">'
             f'<img src="{shot}" style="display:block;width:100%;height:100%">')
    if patch:
        a, b, color = patch
        html += f'<div style="position:absolute;left:0;width:100%;top:{a * 100}%;height:{(b - a) * 100}%;background:{color}"></div>'
    if not pad:  # the simulator's screenshot has no Dynamic Island
        iw = round(sw * 0.285)
        html += (f'<div style="position:absolute;left:{(sw - iw) // 2}px;top:{round(sw * 0.027)}px;width:{iw}px;'
                 f'height:{round(sw * 0.084)}px;border-radius:99px;background:#000"></div>')
    return html + "</div></div>"


def render(tmp, html, size, out):
    page, shot = tmp / "page.html", tmp / "shot.png"
    page.write_text(html)
    subprocess.run([chrome, "--headless=new", f"--user-data-dir={tmp}/profile", "--disable-background-networking",
                    "--hide-scrollbars", "--force-device-scale-factor=1", f"--window-size={size[0]},{size[1]}",
                    f"--screenshot={shot}", page.as_uri()], check=True, capture_output=True, timeout=90)
    jpg = ["-q:v", "2", "-pix_fmt", "yuvj444p"] if out.suffix == ".jpg" else ["-pix_fmt", "rgb24"]
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", str(shot), *jpg, "-frames:v", "1", str(out)], check=True)
    print(out.relative_to(root))


with tempfile.TemporaryDirectory() as d:
    tmp = pathlib.Path(d)
    mac = root / "apps/mac/store"
    for name, title, subtitle in MAC:
        render(tmp, mac_page((mac / "raw" / name).as_uri(), title, subtitle, "dark" in name), (2560, 1600), mac / name)
    ios = root / "apps/mobile/store/ios"
    for kind, w, h in (("iphone", 1320, 2868), ("iphone-6.3", 1206, 2622), ("ipad", 2064, 2752)):
        for name, title, subtitle in IOS:
            raw = ios / "raw" / kind / name
            if not raw.exists():
                continue
            patch = None
            if (kind, name) in DEMO_LINE:
                bg = "#f2f2f7" if name.startswith("03") else "#ffffff"
                patch = (*DEMO_LINE[(kind, name)], bg)
            if kind == "ipad":
                title = title.replace("<br>", " ")
            render(tmp, ios_page(raw.as_uri(), title, subtitle, w, h, kind == "ipad", patch), (w, h), ios / kind / name)
