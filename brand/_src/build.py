#!/usr/bin/env python3
"""Regenerates the whole Deployzy brand kit in brand/.

    python3 brand/_src/build.py          (from the repo root; macOS + Google Chrome)

Logos are pure geometry + Geist 600 outlines (fontTools), so they need no font
installed. PNGs and social images are rendered by headless Chrome, then
resized with Pillow. Edit the constants below and re-run to restyle everything.
"""
import os, re, shutil, subprocess, sys, tempfile
from pathlib import Path
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.boundsPen import BoundsPen
from PIL import Image

ROOT = Path(__file__).resolve().parent.parent          # brand/
SRC = ROOT / "_src"
CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

BLUE = "#2B59FF"; BLUE_DEEP = "#1E44D8"; BLUE_LIGHT = "#6E8EFF"
INK = "#0B0C0F"; PAPER = "#F6F6F3"; WHITE = "#FFFFFF"; CYAN = "#22D3EE"
RACK = "M6 5H16A11 11 0 0 1 25.8 11H6Z M6 13H26.58A11 11 0 0 1 26.58 19H6Z M6 21H25.8A11 11 0 0 1 16 27H6Z"
HEADLINE = ("Push code.", "It’s live.")
TAGLINE = "One platform for your code, databases, tunnels, and custom servers."
PILLARS = "APPS · DATABASES · TUNNELS"
URL = "deployzy.com"

# ── Wordmark outlines ────────────────────────────────────────────────────────
_f = instancer.instantiateVariableFont(TTFont(SRC / "fonts/Geist-Variable-latin.woff2"), {"wght": 600})
_gs = _f.getGlyphSet(); _cmap = _f.getBestCmap(); _upem = _f["head"].unitsPerEm; _hmtx = _f["hmtx"]
_bd = BoundsPen(_gs); _gs[_cmap[ord("d")]].draw(_bd); ASC_D = _bd.bounds[3] / _upem

def outline(text, size, tracking=-0.05):
    s = size / _upem; pen = SVGPathPen(_gs); b = BoundsPen(_gs); x = 0.0
    for i, ch in enumerate(text):
        g = _cmap[ord(ch)]
        _gs[g].draw(TransformPen(pen, (s, 0, 0, -s, x, 0))); _gs[g].draw(TransformPen(b, (s, 0, 0, -s, x, 0)))
        x += _hmtx[g][0] * s + (tracking * size if i < len(text) - 1 else 0)
    return pen.getCommands(), b.bounds

def svg_mark(color):
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="5 4 22.58 24"><path fill="{color}" d="{RACK}"/></svg>\n'

def svg_tile(bg, fg, rounded):
    r = ' rx="7.4"' if rounded else ""
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32"{r} fill="{bg}"/>'
            f'<path fill="{fg}" transform="translate(16 16) scale(0.62) translate(-16.29 -16)" d="{RACK}"/></svg>\n')

def svg_lockup(mark_color, text_color, size=40):
    path, (x0, _, x1, y1) = outline("deployzy", size)
    H = ASC_D * size; k = H / 22.0; mw = 20.58 * k; gap = 0.34 * size; tx = mw + gap - x0
    vb = f"0 {-H:.2f} {tx + x1:.2f} {y1 + H:.2f}"
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{vb}">'
            f'<path fill="{mark_color}" transform="translate({-6*k:.3f} {-H - 5*k:.3f}) scale({k:.5f})" d="{RACK}"/>'
            f'<path fill="{text_color}" transform="translate({tx:.2f} 0)" d="{path}"/></svg>\n')

def svg_wordmark(color, size=40):
    path, (x0, y0, x1, y1) = outline("deployzy", size)
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{x0:.2f} {y0:.2f} {x1 - x0:.2f} {y1 - y0:.2f}">'
            f'<path fill="{color}" d="{path}"/></svg>\n')

# ── Rendering ────────────────────────────────────────────────────────────────
TMP = Path(tempfile.mkdtemp(prefix="dzbrand-"))

def chrome_shot(html, w, h, out, transparent=False):
    page = TMP / "p.html"; page.write_text(html)
    args = [CHROME, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
            "--virtual-time-budget=2500", f"--user-data-dir={TMP/'prof'}", f"--window-size={w},{h}", f"--screenshot={out}"]
    if transparent: args.append("--default-background-color=00000000")
    subprocess.run(["perl", "-e", "alarm 90; exec @ARGV", *args, page.as_uri()], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    if not Path(out).exists(): sys.exit(f"render failed: {out}")

def png_from_svg(svg_path, w, h, out, transparent=True):
    html = f'<html><body style="margin:0;background:transparent"><img src="{Path(svg_path).as_uri()}" style="display:block;width:{w}px;height:{h}px"></body></html>'
    chrome_shot(html, w, h, out, transparent)

def resize(src, out, w, h=None, rgb=False):
    Path(out).parent.mkdir(parents=True, exist_ok=True)
    im = Image.open(src).convert("RGBA").resize((w, h or w), Image.LANCZOS)
    (im.convert("RGB") if rgb else im).save(out)

FONT_CSS = f"""@font-face{{font-family:G;src:url("{(SRC/'fonts/Geist-Variable-latin.woff2').as_uri()}");font-weight:100 900}}
@font-face{{font-family:GM;src:url("{(SRC/'fonts/GeistMono-Variable-latin.woff2').as_uri()}");font-weight:100 900}}"""

def scene(w, h, body, theme="dark", glow=(50, 45)):
    bg = INK if theme == "dark" else PAPER
    line = "rgba(255,255,255,.05)" if theme == "dark" else "rgba(0,0,0,.05)"
    glow_css = (f"background:radial-gradient(closest-side,rgba(43,89,255,{.30 if theme=='dark' else .14}),transparent);")
    return f"""<html><head><style>{FONT_CSS}
*{{box-sizing:border-box}}body{{margin:0;width:{w}px;height:{h}px;overflow:hidden;position:relative;background:{bg};font-family:G,sans-serif;color:{WHITE if theme=='dark' else INK}}}
.grid{{position:absolute;inset:0;background-image:linear-gradient({line} 1px,transparent 1px),linear-gradient(90deg,{line} 1px,transparent 1px);background-size:{max(32,round(h/12))}px {max(32,round(h/12))}px;-webkit-mask-image:radial-gradient(ellipse at {glow[0]}% {glow[1]}%,#000 25%,transparent 78%)}}
.glow{{position:absolute;left:{glow[0]}%;top:{glow[1]}%;width:{round(w*.62)}px;height:{round(h*.8)}px;transform:translate(-50%,-50%);{glow_css}filter:blur(8px)}}
.mono{{font-family:GM,monospace;letter-spacing:.16em;text-transform:uppercase}}
.grad{{background:linear-gradient(100deg,{BLUE_LIGHT} 0%,{BLUE} 40%,{CYAN} 100%);-webkit-background-clip:text;color:transparent}}
</style></head><body><div class="grid"></div><div class="glow"></div>{body}</body></html>"""

def write(path, text):
    path.parent.mkdir(parents=True, exist_ok=True); path.write_text(text)

# ── 1. Logo SVGs ─────────────────────────────────────────────────────────────
def build_logos():
    L = ROOT / "logo"
    if L.exists(): shutil.rmtree(L)
    svgs = {
        "svg/mark-blue.svg": svg_mark(BLUE), "svg/mark-ink.svg": svg_mark(INK), "svg/mark-white.svg": svg_mark(WHITE),
        "svg/tile-blue-rounded.svg": svg_tile(BLUE, WHITE, True), "svg/tile-blue-square.svg": svg_tile(BLUE, WHITE, False),
        "svg/tile-ink-rounded.svg": svg_tile(INK, WHITE, True), "svg/tile-white-rounded.svg": svg_tile(WHITE, BLUE, True),
        "svg/lockup-ink.svg": svg_lockup(INK, INK), "svg/lockup-white.svg": svg_lockup(WHITE, WHITE),
        "svg/lockup-blue-ink.svg": svg_lockup(BLUE, INK), "svg/lockup-blue-white.svg": svg_lockup(BLUE_LIGHT, WHITE),
        "svg/wordmark-ink.svg": svg_wordmark(INK), "svg/wordmark-white.svg": svg_wordmark(WHITE),
    }
    for p, t in svgs.items(): write(L / p, t)
    # PNG exports
    big = TMP / "big.png"
    for name in ("tile-blue-rounded", "tile-blue-square", "tile-ink-rounded", "tile-white-rounded"):
        png_from_svg(L / f"svg/{name}.svg", 1024, 1024, big)
        for n in (16, 32, 48, 64, 128, 180, 192, 256, 512, 1024):
            resize(big, L / f"png/{name}/{name}-{n}.png", n)
    for name in ("mark-blue", "mark-ink", "mark-white"):
        png_from_svg(L / f"svg/{name}.svg", 963, 1024, big)   # viewBox 22.58×24
        for hgt in (64, 256, 1024):
            resize(big, L / f"png/marks/{name}-{hgt}h.png", round(hgt * 22.58 / 24), hgt)
    for name in ("lockup-ink", "lockup-white", "lockup-blue-ink", "lockup-blue-white", "wordmark-ink", "wordmark-white"):
        vb = [float(v) for v in re.search(r'viewBox="([^"]+)"', (L / f"svg/{name}.svg").read_text()).group(1).split()]
        for hgt in (64, 128, 256):
            w = round(hgt * vb[2] / vb[3]); out = L / f"png/lockups/{name}-{hgt}h.png"; out.parent.mkdir(parents=True, exist_ok=True)
            png_from_svg(L / f"svg/{name}.svg", w * 2, hgt * 2, big); resize(big, out, w, hgt)
    # favicon set
    png_from_svg(L / "svg/tile-blue-rounded.svg", 1024, 1024, big)
    (L / "favicon").mkdir(parents=True, exist_ok=True)
    Image.open(big).convert("RGBA").resize((256, 256), Image.LANCZOS).save(L / "favicon/favicon.ico", sizes=[(16, 16), (32, 32), (48, 48)])
    shutil.copy(L / "svg/tile-blue-rounded.svg", L / "favicon/favicon.svg")
    png_from_svg(L / "svg/tile-blue-square.svg", 1024, 1024, big)
    resize(big, L / "favicon/apple-touch-icon-180.png", 180, rgb=True)

# ── 2. Social images ─────────────────────────────────────────────────────────
def lockup_img(height, color="white"):
    return f'<img src="{(ROOT/"logo/svg"/("lockup-blue-white.svg" if color=="white" else "lockup-blue-ink.svg")).as_uri()}" style="height:{height}px;display:block">'

def tile_img(size):
    return f'<img src="{(ROOT/"logo/svg/tile-blue-rounded.svg").as_uri()}" style="width:{size}px;height:{size}px;display:block">'

def headline(px, theme="dark"):
    return (f'<div style="font-weight:600;font-size:{px}px;line-height:.98;letter-spacing:-.045em">'
            f'{HEADLINE[0]}<br>It’s <span class="grad">live.</span></div>')

def banner(w, h, safe_w, safe_h, align="center", theme="dark", pad_left=0, scale=1.0):
    """Lockup + headline + tagline inside the platform's safe area."""
    s = scale
    items = {"center": "center", "left": "flex-start", "right": "flex-end"}[align]
    inner = (f'<div style="display:flex;flex-direction:column;gap:{round(26*s)}px;align-items:{items};'
             f'text-align:{align}">'
             f'{lockup_img(round(54*s), "white" if theme=="dark" else "ink")}'
             f'{headline(round(92*s), theme)}'
             f'<div class="mono" style="font-size:{round(17*s)}px;color:{"#9A9AA2" if theme=="dark" else "#5B5B60"}">{PILLARS} · {URL}</div></div>')
    box = (f'<div style="position:absolute;left:50%;top:50%;width:{safe_w}px;height:{safe_h}px;transform:translate(-50%,-50%);'
           f'display:flex;align-items:center;justify-content:{items};padding-left:{pad_left}px">{inner}</div>')
    return scene(w, h, box, theme, glow={"center": (50, 50), "left": (35, 50), "right": (68, 50)}[align])

def strip(w, h, theme="dark", left_reserve=0):
    """Thin cover (LinkedIn company): one row, lockup · line · tagline."""
    hh = round(h * 0.30)
    row = (f'<div style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;gap:{round(h*.18)}px;padding-left:{left_reserve}px">'
           f'{lockup_img(hh)}<div style="width:1px;height:{round(h*.38)}px;background:rgba(255,255,255,.2)"></div>'
           f'<div style="font-size:{round(h*.13)}px;color:#C8C8CE;letter-spacing:-.01em">Push code. It’s <span class="grad" style="font-weight:600">live.</span></div></div>')
    return scene(w, h, row, theme, glow=(55, 50))

def square_post(size, theme="dark"):
    body = (f'<div style="position:absolute;inset:{round(size*.09)}px;display:flex;flex-direction:column;justify-content:space-between;align-items:flex-start">'
            f'{lockup_img(round(size*.05), "white" if theme=="dark" else "ink")}'
            f'{headline(round(size*.135), theme)}'
            f'<div style="display:flex;justify-content:space-between;align-items:flex-end;align-self:stretch"><div class="mono" style="font-size:{round(size*.018)}px;color:#9A9AA2">{PILLARS}</div>'
            f'<div style="font-size:{round(size*.024)}px;color:#C8C8CE">{URL}</div></div></div>')
    return scene(size, size, body, theme, glow=(30, 55))

def story(w, h):
    body = (f'<div style="position:absolute;left:96px;right:96px;top:250px;bottom:330px;display:flex;flex-direction:column;justify-content:space-between">'
            f'{tile_img(150)}<div>{headline(150)}<div style="margin-top:44px;font-size:40px;line-height:1.35;color:#B4B4BC;max-width:820px">{TAGLINE}</div></div>'
            f'<div class="mono" style="font-size:28px;color:#9A9AA2">{URL}</div></div>')
    return scene(w, h, body, glow=(40, 45))

def avatar_html(size, bg=BLUE, fg="white"):
    mark = (ROOT / "logo/svg" / ("mark-white.svg" if fg == "white" else "mark-blue.svg")).as_uri()
    g = round(size * 0.44)   # mark height; stays inside the circular crop
    return (f'<html><body style="margin:0;width:{size}px;height:{size}px;background:{bg};display:flex;align-items:center;justify-content:center">'
            f'<img src="{mark}" style="height:{g}px;margin-left:{round(size*0.012)}px"></body></html>')

def build_social():
    S = ROOT / "social"
    if S.exists(): shutil.rmtree(S)
    S.mkdir(parents=True)
    # Profile pictures — one square master, platforms crop to circles. Mark sits
    # inside the inner 62% so nothing is clipped by a circle.
    for name, bg, fg in (("avatar-blue", BLUE, "white"), ("avatar-ink", INK, "white"), ("avatar-white", WHITE, "blue")):
        big = S / "profile" / f"{name}-1024.png"; big.parent.mkdir(parents=True, exist_ok=True)
        chrome_shot(avatar_html(1024, bg, fg), 1024, 1024, big)
        for n in (800, 400, 320, 170):
            resize(big, S / "profile" / f"{name}-{n}.png", n, rgb=True)
    specs = [
        # path, w, h, html
        ("x-twitter/x-header-1500x500.png", 1500, 500, banner(1500, 500, 1100, 400, scale=0.78)),
        ("youtube/youtube-banner-2560x1440.png", 2560, 1440, banner(2560, 1440, 1546, 423, scale=1.22)),
        ("youtube/youtube-watermark-150.png", None, None, None),
        ("linkedin/linkedin-company-cover-1128x191.png", 1128, 191, strip(1128, 191, left_reserve=0)),
        ("linkedin/linkedin-personal-banner-1584x396.png", 1584, 396, banner(1584, 396, 1380, 340, align="right", scale=0.62)),
        ("facebook/facebook-cover-1640x624.png", 1640, 624, banner(1640, 624, 1200, 460, scale=0.7)),
        ("instagram/instagram-post-1080.png", 1080, 1080, square_post(1080)),
        ("instagram/instagram-post-light-1080.png", 1080, 1080, square_post(1080, "light")),
        ("instagram/instagram-story-1080x1920.png", 1080, 1920, story(1080, 1920)),
        ("github/github-social-preview-1280x640.png", 1280, 640, banner(1280, 640, 1100, 520, scale=0.8)),
        ("discord/discord-banner-960x540.png", 960, 540, banner(960, 540, 820, 440, scale=0.62)),
        ("web/og-image-1200x630.png", 1200, 630, banner(1200, 630, 1040, 520, scale=0.78)),
        ("web/og-image-light-1200x630.png", 1200, 630, banner(1200, 630, 1040, 520, theme="light", scale=0.78)),
    ]
    for rel, w, h, html in specs:
        out = S / rel; out.parent.mkdir(parents=True, exist_ok=True)
        if html is None:   # YouTube video watermark: transparent white tile mark
            png_from_svg(ROOT / "logo/svg/tile-blue-rounded.svg", 600, 600, TMP / "wm.png"); resize(TMP / "wm.png", out, 150)
            continue
        chrome_shot(html, w, h, out)
        Image.open(out).convert("RGB").save(out)   # opaque, smaller

if __name__ == "__main__":
    build_logos(); build_social(); shutil.rmtree(TMP, ignore_errors=True)
    n = sum(1 for _ in ROOT.rglob("*.png")) + sum(1 for _ in ROOT.rglob("*.svg")) - 0
    print(f"brand kit built: {n} image files in {ROOT}")
