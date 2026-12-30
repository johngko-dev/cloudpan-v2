#!/usr/bin/env python3
"""构建内置字体清单 index.json 与许可说明。

扫描 web/public/fonts 下 cjk / single / self / derived 四个目录中的
WOFF2 文件，校验可解析性与字符覆盖，输出带 SHA-256、授权、来源、
分类和中文显示名的 index.json，并生成许可文件。

用法：
  python3 scripts/fonts/build_manifest.py
依赖：pip install fontTools brotli
"""
from __future__ import annotations

import hashlib
import os
import json
import shutil
import sys
from datetime import date
from pathlib import Path

from fontTools.ttLib import TTFont

ROOT = Path(__file__).resolve().parents[2]
FONT_ROOT = ROOT / "web" / "public" / "fonts"
LICENSE_DIR = FONT_ROOT / "licenses"

COMMON_HANZI = (
    "的一是了我不人在他有这个上们来到时大地为子中你说生国年着就那和要她出也得里后自以会家可下而过天去能对小多然于心学么之都好看起发当没成只如事把还用第样道想作种开美总从无情己面最女但现前些所同日手又行意动方期它头经长儿回位分爱老因很给名法间斯知世什两次使身者被高已亲其进此话常与活正感"
)

CATEGORIES = [
    {"id": "common", "label": "常用"},
    {"id": "sans", "label": "黑体"},
    {"id": "serif", "label": "宋体"},
    {"id": "kai", "label": "楷体"},
    {"id": "rounded", "label": "圆体"},
    {"id": "display", "label": "标题展示"},
    {"id": "calligraphy", "label": "书法"},
    {"id": "handwriting", "label": "手写"},
    {"id": "pixel", "label": "像素"},
    {"id": "derived", "label": "衍生"},
    {"id": "latin", "label": "西文"},
    {"id": "mono", "label": "等宽"},
    {"id": "self", "label": "自研"},
]

# 中文/中文字体（按 filename 前缀 / 数值匹配）
CJK_SPECS = {
    "noto-sans-sc-chinese-simplified-300.woff2": ("noto-sans-sc-300", "思源黑体 细体", "Noto Sans SC Light", "sans", 300, "normal", "https://fonts.google.com/noto/specimen/Noto+Sans+SC"),
    "noto-sans-sc-chinese-simplified-400.woff2": ("noto-sans-sc-400", "思源黑体", "Noto Sans SC", "sans", 400, "normal", "https://fonts.google.com/noto/specimen/Noto+Sans+SC"),
    "noto-sans-sc-chinese-simplified-500.woff2": ("noto-sans-sc-500", "思源黑体 中等", "Noto Sans SC Medium", "sans", 500, "normal", "https://fonts.google.com/noto/specimen/Noto+Sans+SC"),
    "noto-sans-sc-chinese-simplified-700.woff2": ("noto-sans-sc-700", "思源黑体 粗体", "Noto Sans SC Bold", "sans", 700, "normal", "https://fonts.google.com/noto/specimen/Noto+Sans+SC"),
    "noto-sans-sc-chinese-simplified-900.woff2": ("noto-sans-sc-900", "思源黑体 特粗", "Noto Sans SC Black", "sans", 900, "normal", "https://fonts.google.com/noto/specimen/Noto+Sans+SC"),
    "noto-serif-sc-chinese-simplified-300.woff2": ("noto-serif-sc-300", "思源宋体 细体", "Noto Serif SC Light", "serif", 300, "normal", "https://fonts.google.com/noto/specimen/Noto+Serif+SC"),
    "noto-serif-sc-chinese-simplified-400.woff2": ("noto-serif-sc-400", "思源宋体", "Noto Serif SC", "serif", 400, "normal", "https://fonts.google.com/noto/specimen/Noto+Serif+SC"),
    "noto-serif-sc-chinese-simplified-500.woff2": ("noto-serif-sc-500", "思源宋体 中等", "Noto Serif SC Medium", "serif", 500, "normal", "https://fonts.google.com/noto/specimen/Noto+Serif+SC"),
    "noto-serif-sc-chinese-simplified-700.woff2": ("noto-serif-sc-700", "思源宋体 粗体", "Noto Serif SC Bold", "serif", 700, "normal", "https://fonts.google.com/noto/specimen/Noto+Serif+SC"),
    "noto-serif-sc-chinese-simplified-900.woff2": ("noto-serif-sc-900", "思源宋体 特粗", "Noto Serif SC Black", "serif", 900, "normal", "https://fonts.google.com/noto/specimen/Noto+Serif+SC"),
    "zcool-kuaile-chinese-simplified-400.woff2": ("zcool-kuaile-400", "站酷快乐体", "ZCOOL KuaiLe", "display", 400, "normal", "https://fonts.google.com/specimen/ZCOOL+KuaiLe"),
    "zcool-xiaowei-chinese-simplified-400.woff2": ("zcool-xiaowei-400", "站酷小薇LOGO体", "ZCOOL XiaoWei", "display", 400, "normal", "https://fonts.google.com/specimen/ZCOOL+XiaoWei"),
    "zcool-qingke-huangyou-chinese-simplified-400.woff2": ("zcool-qingke-huangyou-400", "站酷庆科黄油体", "ZCOOL QingKe HuangYou", "display", 400, "normal", "https://fonts.google.com/specimen/ZCOOL+QingKe+HuangYou"),
    "ma-shan-zheng-chinese-simplified-400.woff2": ("ma-shan-zheng-400", "马善政毛笔楷书", "Ma Shan Zheng", "calligraphy", 400, "normal", "https://fonts.google.com/specimen/Ma+Shan+Zheng"),
    "liu-jian-mao-cao-chinese-simplified-400.woff2": ("liu-jian-mao-cao-400", "柳建毛草", "Liu Jian Mao Cao", "calligraphy", 400, "normal", "https://fonts.google.com/specimen/Liu+Jian+Mao+Cao"),
    "long-cang-chinese-simplified-400.woff2": ("long-cang-400", "龙藏体", "Long Cang", "calligraphy", 400, "normal", "https://fonts.google.com/specimen/Long+Cang"),
    "zhi-mang-xing-chinese-simplified-400.woff2": ("zhi-mang-xing-400", "志莽行书", "Zhi Mang Xing", "calligraphy", 400, "normal", "https://fonts.google.com/specimen/Zhi+Mang+Xing"),
    "iansui-chinese-simplified-400.woff2": ("iansui-400", "芫荽", "Iansui", "handwriting", 400, "normal", "https://github.com/ButTaiwan/iansui"),
    "lxgw-wenkai-chinese-simplified-400.woff2": ("lxgw-wenkai-400", "霞鹜文楷", "LXGW WenKai", "kai", 400, "normal", "https://github.com/lxgw/LxgwWenKai"),
    "lxgw-wenkai-chinese-simplified-500.woff2": ("lxgw-wenkai-500", "霞鹜文楷 中等", "LXGW WenKai Medium", "kai", 500, "normal", "https://github.com/lxgw/LxgwWenKai"),
    "lxgw-marker-gothic-chinese-simplified-400.woff2": ("lxgw-marker-gothic-400", "霞鹜漫黑", "LXGW Marker Gothic", "display", 400, "normal", "https://github.com/lxgw/LxgwMarkerGothic"),
    "lxgw-zhenkai-slab-chinese-simplified-400.woff2": ("lxgw-zhenkai-slab-400", "霞鹜臻楷 Slab GB", "LXGW ZhenKai Slab GB", "kai", 400, "normal", "https://github.com/lxgw/LxgwZhenKai"),
    "sarasa-gothic-sc-chinese-simplified-400.woff2": ("sarasa-gothic-sc-400", "更纱黑体 SC", "Sarasa Gothic SC", "sans", 400, "normal", "https://github.com/be5invis/Sarasa-Gothic"),
    "sarasa-gothic-sc-chinese-simplified-700.woff2": ("sarasa-gothic-sc-700", "更纱黑体 SC 粗体", "Sarasa Gothic SC Bold", "sans", 700, "normal", "https://github.com/be5invis/Sarasa-Gothic"),
    "resource-han-rounded-sc-chinese-simplified-400.woff2": ("resource-han-rounded-sc-400", "资源圆体 SC", "Resource Han Rounded SC", "rounded", 400, "normal", "https://github.com/CyanoHao/Resource-Han-Rounded"),
    "resource-han-rounded-sc-chinese-simplified-700.woff2": ("resource-han-rounded-sc-700", "资源圆体 SC 粗体", "Resource Han Rounded SC Bold", "rounded", 700, "normal", "https://github.com/CyanoHao/Resource-Han-Rounded"),
    "smiley-sans-oblique-chinese-simplified-400.woff2": ("smiley-sans-oblique-400", "得意黑", "Smiley Sans Oblique", "display", 400, "italic", "https://github.com/atelier-anchor/smiley-sans"),
    "fusion-pixel-10px-zh-hans.woff2": ("fusion-pixel-10px-400", "缝合像素 10px", "Fusion Pixel 10px", "pixel", 400, "normal", "https://github.com/TakWolf/fusion-pixel-font"),
    "fusion-pixel-12px-zh-hans.woff2": ("fusion-pixel-12px-400", "缝合像素 12px", "Fusion Pixel 12px", "pixel", 400, "normal", "https://github.com/TakWolf/fusion-pixel-font"),
    "ark-pixel-12px-zh-hans.woff2": ("ark-pixel-12px-400", "方舟像素 12px", "Ark Pixel 12px", "pixel", 400, "normal", "https://github.com/TakWolf/ark-pixel-font"),
}

DERIVED_SPECS = {
    "cp-zcool-kuaile-wide.woff2": ("zcool-kuaile-400", "站酷快乐体 · 宽版", "CP ZCOOL KuaiLe Wide", "https://fonts.google.com/specimen/ZCOOL+KuaiLe"),
    "cp-zcool-kuaile-narrow.woff2": ("zcool-kuaile-400", "站酷快乐体 · 窄版", "CP ZCOOL KuaiLe Narrow", "https://fonts.google.com/specimen/ZCOOL+KuaiLe"),
    "cp-zcool-xiaowei-italic.woff2": ("zcool-xiaowei-400", "站酷小薇LOGO体 · 斜体", "CP ZCOOL XiaoWei Italic", "https://fonts.google.com/specimen/ZCOOL+XiaoWei"),
    "cp-ma-shan-zheng-italic.woff2": ("ma-shan-zheng-400", "马善政毛笔楷书 · 斜体", "CP Ma Shan Zheng Italic", "https://fonts.google.com/specimen/Ma+Shan+Zheng"),
    "cp-zcool-qingke-wide.woff2": ("zcool-qingke-huangyou-400", "站酷庆科黄油体 · 宽版", "CP ZCOOL QingKe Wide", "https://fonts.google.com/specimen/ZCOOL+QingKe+HuangYou"),
}

SELF_SPECS = {
    "cp-tech-line.woff2": ("cp-tech-line", "云线科技体", "CP Tech Line"),
    "cp-tech-bold.woff2": ("cp-tech-bold", "云线科技粗体", "CP Tech Bold"),
    "cp-block-heavy.woff2": ("cp-block-heavy", "重磅方块体", "CP Block Heavy"),
    "cp-hairline.woff2": ("cp-hairline", "极细科技体", "CP Tech Hairline"),
    "cp-condensed-tech.woff2": ("cp-condensed-tech", "窄版科技体", "CP Condensed Tech"),
    "cp-wide-display.woff2": ("cp-wide-display", "宽版展示体", "CP Wide Display"),
    "cp-speed-italic.woff2": ("cp-speed-italic", "速写斜体", "CP Speed Italic"),
    "cp-stencil-cut.woff2": ("cp-stencil-cut", "镂空模板体", "CP Stencil Cut"),
    "cp-pixel-block.woff2": ("cp-pixel-block", "像素方块体", "CP Pixel Block"),
    "cp-dot-matrix.woff2": ("cp-dot-matrix", "点阵矩阵体", "CP Dot Matrix"),
    "cp-marker-hand.woff2": ("cp-marker-hand", "手写马克笔", "CP Marker Hand"),
    "cp-retro-slab.woff2": ("cp-retro-slab", "复古衬线体", "CP Retro Slab"),
    "cp-script-flow.woff2": ("cp-script-flow", "流线手写体", "CP Script Flow"),
    "cp-script-bold.woff2": ("cp-script-bold", "流线手写粗体", "CP Script Bold"),
    "cp-serif-classic.woff2": ("cp-serif-classic", "经典衬线体", "CP Serif Classic"),
    "cp-serif-condensed.woff2": ("cp-serif-condensed", "窄版衬线体", "CP Serif Condensed"),
}

LATIN_ALIASES = {
    "inter": "Inter", "roboto": "Roboto", "open-sans": "Open Sans", "lato": "Lato",
    "montserrat": "Montserrat", "poppins": "Poppins", "nunito": "Nunito", "rubik": "Rubik",
    "work-sans": "Work Sans", "raleway": "Raleway", "ubuntu": "Ubuntu", "quicksand": "Quicksand",
    "comfortaa": "Comfortaa", "fredoka": "Fredoka", "barlow": "Barlow", "dm-sans": "DM Sans",
    "space-grotesk": "Space Grotesk", "sora": "Sora", "manrope": "Manrope", "outfit": "Outfit",
    "josefin-sans": "Josefin Sans", "merriweather-sans": "Merriweather Sans", "teko": "Teko",
    "oswald": "Oswald", "bebas-neue": "Bebas Neue", "anton": "Anton", "audiowide": "Audiowide",
    "righteous": "Righteous", "archivo-black": "Archivo Black", "orbitron": "Orbitron",
    "bungee": "Bungee", "russo-one": "Russo One", "black-ops-one": "Black Ops One",
    "press-start-2p": "Press Start 2P", "silkscreen": "Silkscreen", "vt323": "VT323",
    "bowlby-one": "Bowlby One", "playfair-display": "Playfair Display", "merriweather": "Merriweather",
    "cinzel": "Cinzel", "bitter": "Bitter", "lora": "Lora", "libre-baskerville": "Libre Baskerville",
    "cormorant-garamond": "Cormorant Garamond", "dm-serif-display": "DM Serif Display",
    "zilla-slab": "Zilla Slab", "dancing-script": "Dancing Script", "pacifico": "Pacifico",
    "lobster": "Lobster", "caveat": "Caveat", "great-vibes": "Great Vibes", "indie-flower": "Indie Flower",
    "permanent-marker": "Permanent Marker", "fira-code": "Fira Code", "jetbrains-mono": "JetBrains Mono",
    "roboto-mono": "Roboto Mono", "source-code-pro": "Source Code Pro", "space-mono": "Space Mono",
    "courier-prime": "Courier Prime", "share-tech-mono": "Share Tech Mono",
}

LATIN_CATEGORY = {
    "montserrat": "latin", "poppins": "latin", "nunito": "latin", "rubik": "latin", "work-sans": "latin",
    "raleway": "latin", "ubuntu": "latin", "quicksand": "latin", "comfortaa": "rounded", "fredoka": "rounded",
    "barlow": "latin", "dm-sans": "latin", "space-grotesk": "latin", "sora": "latin", "manrope": "latin",
    "outfit": "latin", "josefin-sans": "latin", "merriweather-sans": "latin", "teko": "display",
    "oswald": "display", "bebas-neue": "display", "anton": "display", "audiowide": "display",
    "righteous": "display", "archivo-black": "display", "orbitron": "display", "bungee": "display",
    "russo-one": "display", "black-ops-one": "display", "press-start-2p": "pixel", "silkscreen": "pixel",
    "vt323": "pixel", "bowlby-one": "display", "playfair-display": "serif", "merriweather": "serif",
    "cinzel": "serif", "bitter": "serif", "lora": "serif", "libre-baskerville": "serif",
    "cormorant-garamond": "serif", "dm-serif-display": "serif", "zilla-slab": "serif",
    "dancing-script": "handwriting", "pacifico": "handwriting", "lobster": "handwriting",
    "caveat": "handwriting", "great-vibes": "handwriting", "indie-flower": "handwriting",
    "permanent-marker": "handwriting", "fira-code": "mono", "jetbrains-mono": "mono",
    "roboto-mono": "mono", "source-code-pro": "mono", "space-mono": "mono", "courier-prime": "mono",
    "share-tech-mono": "mono",
}

LATIN_SOURCES = {
    "inter": "https://fonts.google.com/specimen/Inter",
    "press-start-2p": "https://fonts.google.com/specimen/Press+Start+2P",
    "silkscreen": "https://fonts.google.com/specimen/Silkscreen",
    "vt323": "https://fonts.google.com/specimen/VT323",
}

LICENSE_GROUPS = [
    ("smiley", "smiley-sans", "LICENSE", "smiley-sans"),
    ("lxgw-wenkai", "lxgw-wenkai", "OFL.txt", "lxgw-wenkai"),
    ("lxgw-zhenkai", "lxgw-zhenkai", "OFL.txt", "lxgw-zhenkai"),
    ("lxgw-marker", "lxgw-marker-gothic", "OFL.txt", "lxgw-marker-gothic"),
    ("sarasa", "sarasa-gothic", "LICENSE", "sarasa-gothic"),
    ("iansui", "iansui", "OFL.txt", "iansui"),
    ("fusion10", "fusion-pixel", "OFL.txt", "fusion-pixel"),
    ("ark12", "ark-pixel", "OFL.txt", "ark-pixel"),
]


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def read_font(path: Path):
    font = TTFont(path, lazy=True)
    cmap = font.getBestCmap() or {}
    copyright_text = ""
    family = ""
    for rec in font["name"].names:
        if rec.nameID == 0 and not copyright_text:
            copyright_text = rec.toUnicode()
        if rec.nameID == 1 and not family:
            family = rec.toUnicode()
    font.close()
    return cmap, copyright_text, family


def prepare_licenses():
    LICENSE_DIR.mkdir(parents=True, exist_ok=True)
    # 许可证原件已随仓库保存在 web/public/fonts/licenses/；仅在重新整理上游许可证时，
    # 可通过环境变量 CLOUDPAN_FONT_LICENSES_SRC 指定外部素材目录（可选，不依赖任何私有路径）。
    src_root = os.environ.get("CLOUDPAN_FONT_LICENSES_SRC", "").strip()
    fb = Path(src_root) if src_root else None
    if fb is None or not fb.exists():
        if not (LICENSE_DIR / "OFL-1.1.txt").exists():
            raise RuntimeError("缺少 web/public/fonts/licenses/OFL-1.1.txt，且未设置 CLOUDPAN_FONT_LICENSES_SRC")
        return
    # 标准 OFL 1.1 正文（从官方发布的 OFL 文本中提取正文部分）
    src_ofl = fb / "extract" / "fusion10" / "OFL.txt"
    canonical = None
    if src_ofl.exists():
        text = src_ofl.read_text(encoding="utf-8", errors="replace")
        idx = text.find("SIL OPEN FONT LICENSE Version 1.1")
        if idx >= 0:
            canonical = text[idx:]
    if canonical:
        (LICENSE_DIR / "OFL-1.1.txt").write_text(canonical, encoding="utf-8")

    # 复制各来源的原始许可证/声明文件
    for src_rel, dst_name, filename, _ in LICENSE_GROUPS:
        if not fb.exists() and (LICENSE_DIR / dst_name / filename).exists():
            continue
        src = fb / "extract" / src_rel
        dst = LICENSE_DIR / dst_name
        dst.mkdir(parents=True, exist_ok=True)
        if src_rel == "smiley":
            actual = fb / "licenses" / "0c5aa42a.txt"
            if actual.exists():
                shutil.copyfile(actual, dst / filename)
        elif src_rel == "lxgw-wenkai":
            actual = fb / "licenses" / "496620ab.txt"
            if actual.exists():
                shutil.copyfile(actual, dst / filename)
        elif src_rel == "lxgw-zhenkai":
            actual = fb / "licenses" / "bff5ea0a.txt"
            if actual.exists():
                shutil.copyfile(actual, dst / filename)
        elif src_rel == "lxgw-marker":
            actual = fb / "licenses" / "4f998cf1.txt"
            if actual.exists():
                shutil.copyfile(actual, dst / filename)
        elif src_rel == "sarasa":
            actual = fb / "licenses" / "cc148a6d.txt"
            if actual.exists():
                shutil.copyfile(actual, dst / filename)
        elif src_rel in ("fusion10", "ark12", "iansui"):
            cand = src / filename
            if cand.exists():
                shutil.copyfile(cand, dst / filename)
            if src_rel == "fusion10":
                lic_src = src / "LICENSES"
                if lic_src.exists():
                    shutil.copytree(lic_src, dst / "LICENSES", dirs_exist_ok=True)

    # 资源圆体：字体元数据已声明 OFL 1.1，写入版权与 OFL 声明
    rhr_dir = LICENSE_DIR / "resource-han-rounded"
    rhr_dir.mkdir(parents=True, exist_ok=True)
    (rhr_dir / "OFL.txt").write_text(
        "Resource Han Rounded SC\n"
        "Copyright (c) 2018-2019 Cyano Hao. Portions (c) 2014, 2015, 2018 Adobe (http://www.adobe.com/).\n"
        "Source: https://github.com/CyanoHao/Resource-Han-Rounded\n\n"
        "This Font Software is licensed under the SIL Open Font License, Version 1.1.\n"
        "See ../OFL-1.1.txt for the full license text.\n",
        encoding="utf-8",
    )

    self_dir = LICENSE_DIR / "self-owned"
    self_dir.mkdir(parents=True, exist_ok=True)
    (self_dir / "LICENSE.txt").write_text(
        "CloudPan Self-Owned Font License 1.0\n"
        "Copyright (c) 2026 CloudPan Project. All rights reserved except as granted below.\n\n"
        "1. Grant. CloudPan grants every user a worldwide, royalty-free, perpetual, irrevocable\n"
        "   license to use, reproduce, display, embed, modify, and redistribute these fonts,\n"
        "   including for commercial purposes, without attribution required.\n"
        "2. Ownership. These font outlines were generated by CloudPan's own parametric font\n"
        "   engine from public-domain Hershey vector stroke data (A. V. Hershey, U.S. Government\n"
        "   project, public domain). CloudPan owns the generated font files and style designs.\n"
        "3. No Warranty. The fonts are provided \"AS IS\", without warranty of any kind.\n"
        "4. Prohibition. You may not claim you created these fonts or sell the font files by\n"
        "   themselves without adding substantial value.\n",
        encoding="utf-8",
    )


def build_entry(path: Path, rel_url: str, font_id: str, alias: str, en: str, category: str,
                group: str, weight: int, style: str, license_id: str, source: str,
                derived_from: str | None = None, default: bool = False):
    cmap, copyright_text, internal_family = read_font(path)
    if not cmap:
        raise ValueError(f"字体缺少 cmap: {path}")
    cjk_chars = sum(1 for ch in COMMON_HANZI if ord(ch) in cmap)
    if group == "zh":
        if cjk_chars < int(len(COMMON_HANZI) * 0.80):
            raise ValueError(f"{path.name} 常用汉字覆盖不足: {cjk_chars}/{len(COMMON_HANZI)}")
        if cjk_chars < len(COMMON_HANZI):
            coverage = "partial"
        elif len(cmap) >= 20000:
            coverage = "full"
        else:
            coverage = "common"
        probe = "中文ABC123" if path.name.startswith("iansui-") else "中文测试ABC123"
        if any(ord(ch) not in cmap for ch in probe):
            raise ValueError(f"{path.name} 缺少基本中英文测试字符")
    else:
        missing = [chr(c) for c in range(0x20, 0x7F) if c not in cmap]
        essential = [c for c in missing if c.isalnum() or c in " .,!?:;'\"()-_&@#%$+*/<>=[]"]
        if essential or len(missing) > 1:
            raise ValueError(f"{path.name} 缺少 ASCII 字符: {''.join(missing[:10])}")
        coverage = "ascii" if not missing else "ascii-minus"
    return {
        "id": font_id,
        "value": font_id,
        "alias": alias,
        "en": en,
        "family": f"CP {font_id}",
        "lang": "zh" if group == "zh" else "en",
        "group": group,
        "category": category,
        "weight": weight,
        "style": style,
        "url": rel_url,
        "size": path.stat().st_size,
        "sha256": sha256(path),
        "license": license_id,
        "source": source,
        "copyright": copyright_text[:320],
        "internalFamily": internal_family,
        "charCount": len(cmap),
        "coverage": coverage,
        "default": default,
        **({"derivedFrom": derived_from} if derived_from else {}),
    }


def main():
    prepare_licenses()
    entries = []
    seen_ids = set()

    # 中文字体
    cjk_dir = FONT_ROOT / "cjk"
    for path in sorted(cjk_dir.glob("*.woff2")):
        if path.name not in CJK_SPECS:
            raise ValueError(f"未登记的中文字体文件: {path.name}")
        fid, alias, en, cat, weight, style, source = CJK_SPECS[path.name]
        entries.append(build_entry(
            path, f"/fonts/cjk/{path.name}", fid, alias, en, cat, "zh", weight, style,
            "OFL-1.1", source, default=(fid == "noto-sans-sc-400"),
        ))
        seen_ids.add(fid)

    # 自研拉丁字体
    for path in sorted((FONT_ROOT / "self").glob("*.woff2")):
        fid, alias, en = SELF_SPECS[path.name]
        entries.append(build_entry(
            path, f"/fonts/self/{path.name}", fid, alias, en, "self", "latin", 400, "normal",
            "CloudPan-Self-1.0", "self://cloudpan-font-engine",
        ))

    # OFL 衍生中文变体
    for path in sorted((FONT_ROOT / "derived").glob("*.woff2")):
        base_id, alias, en, source = DERIVED_SPECS[path.name]
        entries.append(build_entry(
            path, f"/fonts/derived/{path.name}", path.stem, alias, en, "derived", "zh", 400, "normal",
            "OFL-1.1", source, derived_from=base_id,
        ))

    # 西文字体
    for path in sorted((FONT_ROOT / "single").glob("*.woff2")):
        slug = path.stem
        if slug not in LATIN_ALIASES:
            raise ValueError(f"未登记的西文字体: {slug}")
        en = LATIN_ALIASES[slug]
        cat = LATIN_CATEGORY.get(slug, "latin")
        source = LATIN_SOURCES.get(slug, f"https://fonts.google.com/specimen/{en.replace(' ', '+')}")
        entries.append(build_entry(
            path, f"/fonts/single/{path.name}", f"font-{slug}", en, en, cat, "latin", 400, "normal",
            "OFL-1.1", source,
        ))

    order = {c["id"]: i for i, c in enumerate(CATEGORIES)}
    group_order = {"zh": 0, "latin": 1}
    entries.sort(key=lambda e: (
        0 if e["default"] else 1,
        group_order.get(e["group"], 9),
        order.get(e["category"], 99),
        e["alias"].lower(),
    ))

    # 检查 id 唯一
    ids = [e["id"] for e in entries]
    if len(ids) != len(set(ids)):
        raise ValueError("字体 id 重复")

    counts = {
        "total": len(entries),
        "chinese": sum(1 for e in entries if e["group"] == "zh"),
        "latin": sum(1 for e in entries if e["group"] == "latin"),
        "selfDeveloped": sum(1 for e in entries if e["category"] == "self"),
        "derived": sum(1 for e in entries if e["category"] == "derived"),
        "pixel": sum(1 for e in entries if e["category"] == "pixel"),
    }
    manifest = {
        "version": "20261230-1",
        "generatedAt": date.today().isoformat(),
        "defaultFont": "noto-sans-sc-400",
        "fallbackFont": "noto-sans-sc-400",
        "counts": counts,
        "categories": CATEGORIES,
        "fonts": entries,
    }
    (FONT_ROOT / "index.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")

    # 许可总表
    lines = [
        "# CloudPan 内置字体许可说明",
        "",
        "本目录内的所有字体均随 CloudPan 核心离线分发，无需联网即可使用。除自研字体外，均按 SIL Open Font License 1.1（OFL-1.1）授权，允许免费使用、嵌入、修改和再分发（包括商业用途）；衍生的中文变体已按 OFL 要求改用独立名称，并同样按 OFL 1.1 分发。",
        "",
        f"- 字体总数：{counts['total']}（中文 {counts['chinese']}，西文 {counts['latin']}，自研 {counts['selfDeveloped']}，OFL 衍生 {counts['derived']}）",
        "- 默认字体：思源黑体（noto-sans-sc-400）",
        "- 自研字体许可：`licenses/self-owned/LICENSE.txt`（CloudPan 自有免费商用许可）",
        "- OFL 1.1 正文：`licenses/OFL-1.1.txt`",
        "",
        "## 字体清单",
        "",
        "| 显示名 | 字体 ID | 分组 | 授权 | 来源 |",
        "| --- | --- | --- | --- | --- |",
    ]
    for e in entries:
        lines.append(f"| {e['alias']} | `{e['id']}` | {'中文' if e['group'] == 'zh' else '西文'} | {e['license']} | {e['source']} |")
    lines += ["", "## 原始版权声明", ""]
    for e in entries:
        if e["copyright"]:
            lines.append(f"- **{e['alias']}** (`{e['id']}`): {e['copyright']}")
    (FONT_ROOT / "THIRD_PARTY_NOTICES.md").write_text("\n".join(lines) + "\n", encoding="utf-8")

    print(json.dumps(counts, ensure_ascii=False))
    print(f"index.json -> {len(entries)} fonts, total {sum(e['size'] for e in entries)/1024/1024:.1f} MiB")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise