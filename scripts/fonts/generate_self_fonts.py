#!/usr/bin/env python3
"""CloudPan 自研拉丁/数字/符号展示字体生成器。

版权说明：本脚本使用公有领域的 Hershey 单线字形数据（A. V. Hershey 美国
政府项目，已进入公有领域）作为骨架，由本项目自有的参数化轮廓引擎生成
新的 TrueType / WOFF2 字体文件。字形轮廓与风格设计由 CloudPan 创建，
按项目自有免费商用许可随软件分发，无第三方字体版权限制。

用法：
  python3 scripts/fonts/generate_self_fonts.py

依赖：pip install fontTools brotli Hershey-Fonts
"""
from __future__ import annotations

import math
import os
import random
import string
import tempfile
from pathlib import Path

from HersheyFonts import HersheyFonts
from fontTools.fontBuilder import FontBuilder
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont

ROOT = Path(__file__).resolve().parents[2]
OUT_DIR = ROOT / "web" / "public" / "fonts" / "self"
ASCII = [chr(c) for c in range(0x20, 0x7F)]
UPSCALE = 35.714285714285715  # Hershey 21 网格单位归一化到 1000 UPM 的默认系数


def _area(poly):
    s = 0.0
    for i in range(len(poly)):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % len(poly)]
        s += x1 * y2 - x2 * y1
    return s / 2.0


def _clockwise(poly):
    # TrueType 外轮廓采用顺时针方向（y 轴向上坐标系下面积为负）
    return poly if _area(poly) < 0 else list(reversed(poly))


def _capsule(p1, p2, width, round_cap=False):
    x1, y1 = p1
    x2, y2 = p2
    dx, dy = x2 - x1, y2 - y1
    length = math.hypot(dx, dy)
    if length < 1e-6:
        return None
    ux, uy = dx / length, dy / length
    nx, ny = -uy, ux
    half = width / 2.0
    if not round_cap:
        return _clockwise([
            (x1 + nx * half, y1 + ny * half),
            (x2 + nx * half, y2 + ny * half),
            (x2 - nx * half, y2 - ny * half),
            (x1 - nx * half, y1 - ny * half),
        ])
    # 胶囊：两端半圆的近似多边形
    pts = []
    steps = 5
    for i in range(steps + 1):
        ang = math.atan2(ny, nx) + math.pi * i / steps
        pts.append((x2 + math.cos(ang) * half, y2 + math.sin(ang) * half))
    for i in range(steps + 1):
        ang = math.atan2(-ny, -nx) + math.pi * i / steps
        pts.append((x1 + math.cos(ang) * half, y1 + math.sin(ang) * half))
    return _clockwise(pts)


def _circle(cx, cy, radius):
    pts = []
    steps = 10
    for i in range(steps):
        ang = 2 * math.pi * i / steps
        pts.append((cx + math.cos(ang) * radius, cy + math.sin(ang) * radius))
    return _clockwise(pts)


def _sample_segment(p1, p2, step):
    x1, y1 = p1
    x2, y2 = p2
    dist = math.hypot(x2 - x1, y2 - y1)
    if dist < 1e-6:
        return [(x1, y1)]
    n = max(1, int(dist / step))
    return [
        (x1 + (x2 - x1) * i / n, y1 + (y2 - y1) * i / n)
        for i in range(n + 1)
    ]


def _glyph_polys(lines, style, seed):
    """把单线笔画转成指定风格的填充轮廓。"""
    stroke = style["stroke"]
    polys = []
    jitter = style.get("jitter", 0.0)
    rng = random.Random(seed)
    for (x1, y1), (x2, y2) in lines:
        if jitter:
            x1 += rng.uniform(-jitter, jitter)
            y1 += rng.uniform(-jitter, jitter)
            x2 += rng.uniform(-jitter, jitter)
            y2 += rng.uniform(-jitter, jitter)
        mode = style.get("mode", "stroke")
        if mode == "stroke":
            poly = _capsule((x1, y1), (x2, y2), stroke, style.get("round", False))
            if poly:
                polys.append(poly)
        elif mode == "dash":
            x1, y1 = style.get("pre", (lambda a: a))((x1, y1))
            x2, y2 = style.get("pre", (lambda a: a))((x2, y2))
            dx, dy = x2 - x1, y2 - y1
            dist = math.hypot(dx, dy)
            if dist < 1e-6:
                continue
            dash_len = max(6.0, stroke * 2.8)
            gap_len = max(4.0, stroke * 1.5)
            pos = 0.0
            while pos < dist:
                end = min(dist, pos + dash_len)
                a = (x1 + dx * pos / dist, y1 + dy * pos / dist)
                b = (x1 + dx * end / dist, y1 + dy * end / dist)
                poly = _capsule(a, b, stroke, False)
                if poly:
                    polys.append(poly)
                pos = end + gap_len
        elif mode == "dots":
            spacing = style.get("spacing", stroke * 1.6)
            radius = style.get("radius", stroke * 0.55)
            for px, py in _sample_segment((x1, y1), (x2, y2), spacing):
                polys.append(_circle(px, py, radius))
        elif mode == "blocks":
            spacing = style.get("spacing", stroke * 1.5)
            block = style.get("block", stroke)
            for px, py in _sample_segment((x1, y1), (x2, y2), spacing):
                half = block / 2.0
                polys.append(_clockwise([
                    (px - half, py - half), (px + half, py - half),
                    (px + half, py + half), (px - half, py + half),
                ]))
    return polys


def _build_glyph_lines(hf, char):
    """返回某个字符的归一化单线笔画和前进宽度。"""
    try:
        lines = list(hf.lines_for_text(char))
    except Exception:
        lines = []
    try:
        g = next(hf.glyphs_for_text(char))
        advance = float(g.char_width) * UPSCALE
    except Exception:
        advance = 571.0
    if char == " ":
        return [], 571.0
    if not lines:
        return [], max(advance, 300.0)
    return lines, max(advance, 300.0)


def make_font(spec, out_dir=OUT_DIR):
    hf = HersheyFonts()
    hf.load_default_font(spec["base"])
    hf.normalize_rendering(1000)
    family = spec["family"]
    style_cfg = spec["style"]
    xscale = style_cfg.get("xscale", 1.0)
    skew = style_cfg.get("skew", 0.0)
    yscale = style_cfg.get("yscale", 1.0)

    def transform_point(pt):
        x, y = pt
        # Hershey 归一化后基线约在 250，保持基线对齐并缩放到字体坐标
        x = x * xscale + (y - 250.0) * skew
        y = 250.0 + (y - 250.0) * yscale
        return (x, y)

    def transform_lines(lines):
        return [
            (transform_point(p1), transform_point(p2))
            for p1, p2 in lines
        ]

    glyphs = {}
    cmap = {}
    metrics = {}
    glyph_order = [".notdef", "space"]

    # .notdef 简单方框
    notdef_pen = TTGlyphPen(None)
    for poly in [
        _clockwise([(60, 0), (500, 0), (500, 760), (60, 760)]),
        _clockwise([(120, 60), (120, 700), (440, 700), (440, 60)]),
    ]:
        notdef_pen.moveTo(poly[0]); [notdef_pen.lineTo(p) for p in poly[1:]]; notdef_pen.closePath()
    glyphs[".notdef"] = notdef_pen.glyph()
    metrics[".notdef"] = (600, 60)

    space_pen = TTGlyphPen(None)
    glyphs["space"] = space_pen.glyph()
    metrics["space"] = (571, 0)
    cmap[0x20] = "space"

    for idx, ch in enumerate(ASCII):
        if ch == " ":
            continue
        gname = "uni%04X" % ord(ch)
        glyph_order.append(gname)
        cmap[ord(ch)] = gname
        lines, advance = _build_glyph_lines(hf, ch)
        lines = transform_lines(lines)
        stroke = style_cfg.get("stroke", 50)
        # 宽字符横向缩放时同步收窄笔画，避免圆体糊成一团
        local_style = dict(style_cfg)
        if xscale != 1.0 and style_cfg.get("mode", "stroke") == "stroke":
            local_style["stroke"] = stroke / max(0.6, min(1.4, xscale))
        polys = _glyph_polys(lines, local_style, seed=ord(ch) * 131 + len(family))
        pen = TTGlyphPen(None)
        minx = 10**9
        maxx = -10**9
        for poly in polys:
            poly = [(round(x), round(y)) for x, y in poly]
            for x, _ in poly:
                minx = min(minx, x)
                maxx = max(maxx, x)
            pen.moveTo(poly[0])
            for p in poly[1:]:
                pen.lineTo(p)
            pen.closePath()
        if not polys:
            # 没有轮廓的符号仍然给它一个空白字形，但保持宽度
            glyphs[gname] = pen.glyph()
            metrics[gname] = (max(250, round(advance * xscale)), 0)
            continue
        glyph = pen.glyph()
        glyphs[gname] = glyph
        adv = round(advance * xscale + max(0, stroke * 0.15))
        # 给右侧留一点余量，避免字距过挤
        metrics[gname] = (max(adv, 120), round(minx))

    fb = FontBuilder(1000, isTTF=True)
    fb.setupGlyphOrder(glyph_order)
    fb.setupCharacterMap(cmap)
    fb.setupGlyf(glyphs)
    fb.setupHorizontalMetrics(metrics)
    fb.setupHorizontalHeader(ascent=1150, descent=-250)
    fb.setupNameTable({
        "familyName": family,
        "styleName": "Regular",
        "uniqueFontIdentifier": f"CloudPan:{spec['id']}:1.0",
        "fullName": f"{family} Regular",
        "psName": spec["id"].replace("-", "") + "-Regular",
        "version": "Version 1.000;CloudPan self-developed",
        "manufacturer": "CloudPan",
        "designer": "CloudPan Font Engine",
        "description": "CloudPan self-developed display font generated from public-domain Hershey vector strokes and CloudPan's own style engine.",
        "licenseDescription": "CloudPan Self-Owned Font License 1.0: free for personal and commercial use, redistribution with software permitted.",
    })
    fb.setupOS2(
        sTypoAscender=1000, sTypoDescender=-250,
        usWinAscent=1160, usWinDescent=260,
        sxHeight=500, sCapHeight=700,
        achVendID="CPFN", fsType=0,
    )
    fb.setupPost()
    font = fb.font
    if "head" in font:
        font["head"].created = 1700000000
        font["head"].modified = 1700000000
    out_dir.mkdir(parents=True, exist_ok=True)
    ttf_path = out_dir / f"{spec['id']}.ttf"
    woff2_path = out_dir / f"{spec['id']}.woff2"
    font.save(ttf_path)
    wf = TTFont(ttf_path)
    wf.flavor = "woff2"
    wf.save(woff2_path)
    wf.close()
    try:
        ttf_path.unlink()
    except OSError:
        pass
    return woff2_path


SELF_FONT_SPECS = [
    {"id": "cp-tech-line", "family": "CP Tech Line", "base": "futural",
     "style": {"mode": "stroke", "stroke": 46, "round": True}},
    {"id": "cp-tech-bold", "family": "CP Tech Bold", "base": "futuram",
     "style": {"mode": "stroke", "stroke": 92}},
    {"id": "cp-block-heavy", "family": "CP Block Heavy", "base": "futuram",
     "style": {"mode": "stroke", "stroke": 152}},
    {"id": "cp-hairline", "family": "CP Tech Hairline", "base": "futural",
     "style": {"mode": "stroke", "stroke": 22}},
    {"id": "cp-condensed-tech", "family": "CP Condensed Tech", "base": "futural",
     "style": {"mode": "stroke", "stroke": 58, "xscale": 0.72}},
    {"id": "cp-wide-display", "family": "CP Wide Display", "base": "futural",
     "style": {"mode": "stroke", "stroke": 58, "xscale": 1.24}},
    {"id": "cp-speed-italic", "family": "CP Speed Italic", "base": "futural",
     "style": {"mode": "stroke", "stroke": 64, "skew": 0.16}},
    {"id": "cp-stencil-cut", "family": "CP Stencil Cut", "base": "futural",
     "style": {"mode": "dash", "stroke": 72}},
    {"id": "cp-pixel-block", "family": "CP Pixel Block", "base": "futuram",
     "style": {"mode": "blocks", "stroke": 64, "block": 64, "spacing": 72}},
    {"id": "cp-dot-matrix", "family": "CP Dot Matrix", "base": "futural",
     "style": {"mode": "dots", "stroke": 48, "radius": 25, "spacing": 66}},
    {"id": "cp-marker-hand", "family": "CP Marker Hand", "base": "futural",
     "style": {"mode": "stroke", "stroke": 78, "round": True, "jitter": 8}},
    {"id": "cp-retro-slab", "family": "CP Retro Slab", "base": "rowmans",
     "style": {"mode": "stroke", "stroke": 56}},
    {"id": "cp-script-flow", "family": "CP Script Flow", "base": "scripts",
     "style": {"mode": "stroke", "stroke": 42, "round": True}},
    {"id": "cp-script-bold", "family": "CP Script Bold", "base": "scripts",
     "style": {"mode": "stroke", "stroke": 82, "round": True}},
    {"id": "cp-serif-classic", "family": "CP Serif Classic", "base": "timesr",
     "style": {"mode": "stroke", "stroke": 46}},
    {"id": "cp-serif-condensed", "family": "CP Serif Condensed", "base": "timesrb",
     "style": {"mode": "stroke", "stroke": 58, "xscale": 0.78}},
]


def main():
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    for spec in SELF_FONT_SPECS:
        path = make_font(spec)
        print(f"generated {path.name} ({path.stat().st_size} bytes)")
    print(f"done: {len(SELF_FONT_SPECS)} self-developed fonts -> {OUT_DIR}")


if __name__ == "__main__":
    main()