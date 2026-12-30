#!/usr/bin/env python3
"""基于 SIL OFL 1.1 授权开源中文字体生成改名衍生变体。

OFL 允许修改与再分发，但要求衍生字体不得沿用原作者 Reserved Font Name。
本脚本为每个变体重新设置独立的族名/完整名/PostScript 名，并保留原始版权、
许可证与 OFL 声明；变体同样按 SIL OFL 1.1 分发。

用法：
  python3 scripts/fonts/generate_ofl_derivatives.py
依赖：pip install fontTools brotli
"""
from __future__ import annotations

from pathlib import Path
from fontTools.ttLib import TTFont
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.pens.transformPen import TransformPen

ROOT = Path(__file__).resolve().parents[2]
FONT_DIR = ROOT / "web" / "public" / "fonts" / "cjk"
OUT_DIR = ROOT / "web" / "public" / "fonts" / "derived"

DERIVATIVES = [
    {
        "id": "cp-zcool-kuaile-wide",
        "family": "CP ZCOOL KuaiLe Wide",
        "source": "zcool-kuaile-chinese-simplified-400.woff2",
        "transform": (1.12, 0, 0, 1, 0, 0),
    },
    {
        "id": "cp-zcool-kuaile-narrow",
        "family": "CP ZCOOL KuaiLe Narrow",
        "source": "zcool-kuaile-chinese-simplified-400.woff2",
        "transform": (0.82, 0, 0, 1, 0, 0),
    },
    {
        "id": "cp-zcool-xiaowei-italic",
        "family": "CP ZCOOL XiaoWei Italic",
        "source": "zcool-xiaowei-chinese-simplified-400.woff2",
        "transform": (1.0, 0, 0.16, 1, 0, 0),
    },
    {
        "id": "cp-ma-shan-zheng-italic",
        "family": "CP Ma Shan Zheng Italic",
        "source": "ma-shan-zheng-chinese-simplified-400.woff2",
        "transform": (1.03, 0, 0.12, 1, 0, 0),
    },
    {
        "id": "cp-zcool-qingke-wide",
        "family": "CP ZCOOL QingKe Wide",
        "source": "zcool-qingke-huangyou-chinese-simplified-400.woff2",
        "transform": (1.1, 0, 0, 1, 0, 0),
    },
]


def set_name(font, name_id, value):
    name = font["name"]
    # 移除原有 Windows/Mac 记录并写入英文 Unicode 记录
    for rec in list(name.names):
        if rec.nameID == name_id:
            name.names.remove(rec)
    name.setName(value, name_id, 3, 1, 0x409)
    name.setName(value, name_id, 1, 0, 0)


def transform_font(spec):
    src = FONT_DIR / spec["source"]
    if not src.exists():
        raise FileNotFoundError(src)
    font = TTFont(src)
    xx, xy, yx, yy, dx, dy = spec["transform"]
    glyf = font["glyf"]
    hmtx = font["hmtx"]
    glyph_order = font.getGlyphOrder()
    # 以基线和原点为基准做斜切/缩放
    for gname in glyph_order:
        glyph = glyf[gname]
        if glyph.isComposite():
            # 复合字形使用组件偏移；直接保留原形，仅对简单字形做变换，
            # 对复合字形用 TTGlyphPen 重新绘制以保持轮廓一致。
            pass
        pen = TTGlyphPen(glyf)
        tpen = TransformPen(pen, spec["transform"])
        glyph.draw(tpen, glyf)
        new_glyph = pen.glyph()
        glyf[gname] = new_glyph
        adv, lsb = hmtx[gname]
        if xx != 1.0:
            new_adv = max(1, round(adv * xx))
            hmtx[gname] = (new_adv, round(lsb * xx))
        elif yx:
            # 斜切不需要修改宽度，但复合字形的 lsb 可能变化
            hmtx[gname] = (adv, lsb)

    base = spec["family"]
    ps = spec["id"].replace("-", "") + "-Regular"
    for nid, val in {
        1: base,
        2: "Regular",
        3: f"CloudPanDerivative:{spec['id']}:1.0",
        4: f"{base} Regular",
        6: ps,
        16: base,
        17: "Regular",
        18: f"{base} Regular",
    }.items():
        if nid in (16, 17, 18) and not any(r.nameID == nid for r in font["name"].names):
            # 仍写入，方便系统识别完整族名
            pass
        set_name(font, nid, val)

    # 如果字体有 CFF 不适用，这里都是 TrueType glyf 字体
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    font.flavor = "woff2"
    out = OUT_DIR / f"{spec['id']}.woff2"
    font.save(out)
    font.close()
    return out


def main():
    for spec in DERIVATIVES:
        out = transform_font(spec)
        print(f"generated {out.name} ({out.stat().st_size} bytes)")


if __name__ == "__main__":
    main()