#!/usr/bin/env python3
"""App Store media: headlines around the raw screenshots.

    apps/mac/store/raw/*.png          -> apps/mac/store/*.png
    apps/ios/store/raw/<set>/         -> apps/ios/store/<set>/
    the same shots                    -> apps/ios/store/creative/ (search result and page header, iPhone and iPad only)

The raw shots come from the debug builds in demo mode (docs/dev/APP-STORE.md, "Store media").

Output has the same pixel size as the Apple slot and no alpha. Needs Google Chrome and ffmpeg.
Run it again after new screenshots or a change of wording. (Watch screenshots stay unframed.)"""
import base64, pathlib, subprocess, tempfile
from concurrent.futures import ThreadPoolExecutor

root = pathlib.Path(__file__).resolve().parent.parent
chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
font = base64.b64encode((root / "apps/site/public/fonts/instrument-sans-latin-wght-normal.woff2").read_bytes()).decode()

MAC = [
    ("store-1-inbox.png", "All your mailboxes. One login.", "Work, personal and family mail in one Mac app"),
    ("store-2-reply.png", "Reply as the right you", "Your answer leaves from the address the mail was sent to"),
    ("store-3-news.png", "Newsletters, minus the spying", "Trackers blocked, links cleaned, one click to unsubscribe"),
    ("store-4-invite.png", "Say yes without leaving your mail", "Answer invitations and add them to your calendar"),
    ("store-5-dark.png", "Right at home on your Mac", "A native app that keeps working offline"),
]
IOS = [
    ("01-inbox.jpg", "All your mailboxes.<br>One login.", "Work, personal and family mail in one app"),
    ("02-reply.jpg", "Reply as the<br>right you", "Your answer leaves from the right address"),
    ("03-mailboxes.jpg", "Work and life,<br>side by side", "One inbox, or one Space at a time"),
    ("04-newsletter.jpg", "Newsletters,<br>minus the spying", "Trackers blocked, links cleaned"),
    ("05-search.jpg", "Find it<br>in seconds", "Search every mailbox at once"),
]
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


def mac_window(shot, left, top, w, h, dark=False, radius=26 / 1280):
    edge = "rgba(255, 255, 255, 0.14)" if dark else "rgba(4, 10, 40, 0.14)"
    return (f'<img src="{shot}" style="position:absolute;left:{left}px;top:{top}px;width:{w}px;height:{h}px;border-radius:{round(w * radius)}px;'
            f'box-shadow:0 0 0 1px {edge},0 50px 100px -30px rgba(4,10,40,.6),0 16px 40px -16px rgba(4,10,40,.45)">')


def mac_page(shot, title, subtitle, dark, raw_size):
    h = 1600 - 318 - 66
    w = round(h * raw_size[0] / raw_size[1])
    return BASE.format(font=font, w=2560, h=1600, al=130, at=268, aw=2300, ar=1150, ht=66, hs=108, pt=202, ps=46,
                       title=title, subtitle=subtitle, **colors(dark)) + mac_window(shot, (2560 - w) // 2, 318, w, h, dark, 26 * 2 / raw_size[0])


def ios_page(shot, title, subtitle, w, h, kind):
    pad, duo, wide = kind == "ipad", kind.startswith("duo"), w > h
    one_line = pad or wide
    sw = round(w * (0.74 if wide else 0.80 if pad else 0.72 if duo else 0.765))   # screen width
    sh = round(sw * h / w)
    bezel = round(w * (0.010 if wide else 0.016 if pad else 0.018))
    radius = round(sw * (0.030 if pad and wide else 0.060 if wide else 0.040 if pad else 0.080 if duo else 0.135))
    left = (w - sw) // 2 - bezel
    top = h - sh - 2 * bezel - round(h * 0.016)
    hs = round(w * (0.045 if wide else 0.060 if pad else 0.098))
    ht = round(h * (0.045 if wide else 0.030 if pad else 0.036))
    pt = ht + round(hs * (1.06 if one_line else 2.12)) + round(h * 0.010)
    ps = round(w * (0.020 if wide else 0.027 if pad else 0.040))
    html = BASE.format(font=font, w=w, h=h, al=-round(w * 0.12), at=round(h * 0.185), aw=round(w * 1.24), ar=round(w * 0.62),
                       ht=ht, hs=hs, pt=pt, ps=ps, title=title, subtitle=subtitle, **colors(False))
    return html + device(shot, left, top, sw, sh, bezel, radius, kind)


def device(shot, left, top, sw, sh, bezel, radius, kind):
    pad, duo = kind == "ipad", kind.startswith("duo")
    html = ""
    corners = (radius,) * 4  # top left, top right, bottom right, bottom left
    if kind == "duo-outer":  # closed, the hinge side is nearly square (measured on the simulator's screen mask)
        tight, wide_corner = (round(sw * v / 1398) for v in (32, 205))
        corners = (tight, wide_corner, wide_corner, tight)
    inner, outer = (" ".join(f"{r + extra}px" for r in corners) for extra in (0, bezel))
    html += (f'<div style="position:absolute;left:{left}px;top:{top}px;width:{sw}px;height:{sh}px;border:{bezel}px solid #0b0d12;'
             f'border-radius:{outer};box-shadow:0 0 0 2px rgba(255,255,255,.22),0 60px 120px -40px rgba(4,10,40,.65)">'
             f'<div style="position:relative;width:{sw}px;height:{sh}px;border-radius:{inner};overflow:hidden">'
             f'<img src="{shot}" style="display:block;width:100%;height:100%">')
    if not pad and not duo:  # the simulator's screenshot has no Dynamic Island
        iw = round(sw * 0.285)
        html += (f'<div style="position:absolute;left:{(sw - iw) // 2}px;top:{round(sw * 0.027)}px;width:{iw}px;'
                 f'height:{round(sw * 0.084)}px;border-radius:99px;background:#000"></div>')
    if kind == "duo-outer":  # nor the outer screen's camera, where the simulator shows it
        d, x, y = (round(sw * v / 1398) for v in (111, 1199, 88))
        html += f'<div style="position:absolute;left:{x}px;top:{y}px;width:{d}px;height:{d}px;border-radius:50%;background:#000"></div>'
    return html + "</div></div>"


def search_page(phone):
    """Search result, 3:2. Seen before the page: it says what the app is. Apple's safe area: 2168 x 1030 at 836, 765."""
    chips = "".join(f'<span style="display:inline-block;margin-right:26px;padding:0 46px;height:118px;line-height:114px;border-radius:59px;'
                    f'font-size:62px;font-weight:600;background:#fff;color:#1b2340"><i style="display:inline-block;width:30px;height:30px;'
                    f'border-radius:50%;background:{c};margin-right:22px"></i>{n}</span>' for n, c in (("Work", "#4b63e6"), ("Home", "#e0623f"), ("Family", "#169873")))
    html = BASE.format(font=font, w=3840, h=2560, al=1500, at=330, aw=2060, ar=1030, ht=0, hs=0, pt=0, ps=0, title="", subtitle="", **colors(False))
    html += ('<div style="position:absolute;left:836px;top:800px;text-align:left;font-size:226px;line-height:1.05;font-weight:600;'
             f'letter-spacing:-0.028em">All your<br>mailboxes.<br>One login.</div><div style="position:absolute;left:844px;top:1590px;white-space:nowrap">{chips}</div>')
    sw = 1000
    return html + device(phone, 2030, 560, sw, round(sw * 2868 / 1320), 24, round(sw * 0.135), "iphone")


def header_page(mac, ipad, phone):
    """Product page header, 21:9. Apple's safe area: 1646 x 661 at 1097, 493."""
    html = BASE.format(font=font, w=3840, h=1646, al=820, at=220, aw=2200, ar=1100, ht=488, hs=134, pt=0, ps=0,
                       title="Add your mail once.<br>Open it anywhere.", subtitle="", **colors(False))
    html += device(ipad, 560, 1010, 1040, 780, 24, 32, "ipad")
    html += mac_window(mac, 1180, 822, 1330, round(1330 * 1654 / 2560))
    return html + device(phone, 2330, 900, 400, round(400 * 2868 / 1320), 12, 54, "iphone")


def render(tmp, html, size, out):
    page, shot = tmp / "page.html", tmp / "shot.png"
    page.write_text(html)
    subprocess.run([chrome, "--headless=new", f"--user-data-dir={tmp}/profile", "--disable-background-networking",
                    "--hide-scrollbars", "--force-device-scale-factor=1", f"--window-size={size[0]},{size[1]}",
                    f"--screenshot={shot}", page.as_uri()], check=True, capture_output=True, timeout=90)
    jpg = ["-q:v", "2", "-pix_fmt", "yuvj444p"] if out.suffix == ".jpg" else ["-pix_fmt", "rgb24"]
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", str(shot), *jpg, "-frames:v", "1", str(out)], check=True)
    print(out.relative_to(root))


def size_of(path):
    out = subprocess.run(["sips", "-g", "pixelWidth", "-g", "pixelHeight", str(path)], check=True, capture_output=True, text=True).stdout
    return tuple(int(line.split()[-1]) for line in out.splitlines()[1:3])


jobs = []
mac = root / "apps/mac/store"
for name, title, subtitle in MAC:
    raw = mac / "raw" / name
    jobs.append((mac_page(raw.as_uri(), title, subtitle, "dark" in name, size_of(raw)), (2560, 1600), mac / name))
ios = root / "apps/ios/store"
for kind, w, h in (("iphone", 1320, 2868), ("iphone-6.3", 1206, 2622), ("ipad", 2752, 2064),
                   ("duo-outer", 1398, 2034), ("duo-inner", 2853, 2007)):
    for name, title, subtitle in IOS:
        raw = ios / "raw" / kind / name
        if raw.exists():
            title = title.replace("<br>", " ") if kind in ("ipad", "duo-inner") else title
            jobs.append((ios_page(raw.as_uri(), title, subtitle, w, h, kind), (w, h), ios / kind / name))
phone, pad = ((ios / "raw" / kind / "01-inbox.jpg").as_uri() for kind in ("iphone", "ipad"))
jobs.append((search_page(phone), (3840, 2560), ios / "creative/search-result.png"))
jobs.append((header_page((mac / "raw/store-1-inbox.png").as_uri(), pad, phone), (3840, 1646), ios / "creative/header.png"))


def run(job):
    html, size, out = job
    out.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as d:
        render(pathlib.Path(d), html, size, out)


with ThreadPoolExecutor(4) as pool:
    list(pool.map(run, jobs))
