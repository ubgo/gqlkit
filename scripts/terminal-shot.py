#!/usr/bin/env python3
"""Render a terminal transcript as a PNG window, for the docs screenshots.

Usage: terminal-shot.py TITLE TRANSCRIPT OUT.png

TRANSCRIPT is plain text captured from real runs; a line starting with
"$ " is a command (drawn bold with a green prompt). Needs Pillow and a
monospace font (Menlo on macOS, DejaVu Sans Mono elsewhere).
"""
import sys
from PIL import Image, ImageDraw, ImageFilter, ImageFont

MONO = ["/System/Library/Fonts/Menlo.ttc", "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"]
SANS = ["/System/Library/Fonts/Helvetica.ttc", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"]


def font(paths, size, index=0):
    for p in paths:
        for i in (index, 0):  # a .ttf holds one face; a .ttc has the bold one too
            try:
                return ImageFont.truetype(p, size, index=i)
            except OSError:
                continue
    sys.exit("no font found: install DejaVu Sans Mono")


def main():
    title, src, out = sys.argv[1], sys.argv[2], sys.argv[3]
    lines = open(src, encoding="utf-8").read().rstrip("\n").split("\n")
    size, lh = 28, 40
    regular, bold = font(MONO, size, 0), font(MONO, size, 1)
    head = font(SANS, 26)
    cw = regular.getlength("M")
    width = int(max(900, max(len(l) for l in lines) * cw + 80))
    height = 66 + 40 + len(lines) * lh + 40
    pad = 72
    img = Image.new("RGB", (width + 2 * pad, height + 2 * pad), (232, 236, 240))
    shadow = Image.new("L", img.size, 0)
    ImageDraw.Draw(shadow).rounded_rectangle((pad, pad + 8, pad + width, pad + height + 8), 22, fill=90)
    img.paste((190, 196, 204), mask=shadow.filter(ImageFilter.GaussianBlur(18)))
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((pad, pad, pad + width, pad + height), 22, fill=(31, 34, 41))
    d.rounded_rectangle((pad, pad, pad + width, pad + 66), 22, fill=(43, 47, 56))
    d.rectangle((pad, pad + 44, pad + width, pad + 66), fill=(43, 47, 56))
    for i, c in enumerate([(255, 95, 87), (254, 188, 46), (40, 200, 64)]):
        x = pad + 40 + i * 36
        d.ellipse((x - 12, pad + 21, x + 12, pad + 45), fill=c)
    tw = d.textlength(title, font=head)
    d.text((pad + (width - tw) / 2, pad + 19), title, font=head, fill=(200, 204, 212))
    y = pad + 66 + 36
    for l in lines:
        x = pad + 40
        if l.startswith("$ "):
            d.text((x, y), "$", font=regular, fill=(120, 200, 140))
            d.text((x + 2 * cw, y), l[2:], font=bold, fill=(246, 246, 246))
        else:
            d.text((x, y), l, font=regular, fill=(222, 224, 228))
        y += lh
    img.save(out, optimize=True)


if __name__ == "__main__":
    main()
