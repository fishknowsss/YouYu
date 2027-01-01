# SPDX-License-Identifier: GPL-3.0-only
"""Regenerate the native fonts after changing the desktop WOFF2 sources.

Run with fonttools[woff]==4.69.1. Keep the original variable axes, names and
OpenType tables. MyGo takes raw sfnt bytes for CoreText and DirectWrite.
"""
from pathlib import Path
from fontTools.ttLib import TTFont

native = Path(__file__).resolve().parents[1]
for name in ("InterVariable", "YouYuSansSC"):
    src = native.parents[1] / "src" / "renderer" / "assets" / "fonts" / (name + ".woff2")
    with TTFont(src, recalcTimestamp=False) as font:
        assert font.flavor == "woff2" and "fvar" in font
        font.flavor = None
        font.save(native / "assets" / (name + ".ttf"))
