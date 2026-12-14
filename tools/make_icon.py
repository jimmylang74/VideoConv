#!/usr/bin/env python3
"""生成 VideoConv 的应用图标（多尺寸 app.ico + 256px app.png）。

用法：python3 tools/make_icon.py
依赖：Pillow、numpy
"""
import math
import os

import numpy as np
from PIL import Image, ImageDraw, ImageFilter

OUT_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
S = 1024
CX = CY = S / 2


def gradient(c1, c2):
    y, x = np.mgrid[0:S, 0:S]
    t = (x + y).astype(np.float32) / (2.0 * (S - 1))
    arr = np.zeros((S, S, 4), dtype=np.uint8)
    for i in range(3):
        arr[..., i] = (c1[i] + (c2[i] - c1[i]) * t).astype(np.uint8)
    arr[..., 3] = 255
    return Image.fromarray(arr, "RGBA")


def rounded_mask(radius):
    m = Image.new("L", (S, S), 0)
    d = ImageDraw.Draw(m)
    d.rounded_rectangle([0, 0, S - 1, S - 1], radius=radius, fill=255)
    return m


def arc_point(angle_deg, radius):
    a = math.radians(angle_deg)
    return CX + radius * math.cos(a), CY + radius * math.sin(a), a


# 圆角方形底：深蓝 -> 青绿 对角渐变
base = gradient((37, 99, 235), (13, 148, 136))
canvas = Image.new("RGBA", (S, S), (0, 0, 0, 0))
canvas.paste(base, (0, 0), rounded_mask(212))

# 内描边，增加一点质感
inset = 10
border = Image.new("RGBA", (S, S), (0, 0, 0, 0))
bd = ImageDraw.Draw(border)
bd.rounded_rectangle(
    [inset, inset, S - 1 - inset, S - 1 - inset],
    radius=204,
    outline=(255, 255, 255, 46),
    width=8,
)
canvas = Image.alpha_composite(canvas, border)

# 白色环 + 箭头 + 播放三角，组成“视频转换”
ring_r = 300
ring_w = 50
start_ang, end_ang = -52, 238

glyph = Image.new("L", (S, S), 0)
gd = ImageDraw.Draw(glyph)

# 阴影
shadow = Image.new("L", (S, S), 0)
sd = ImageDraw.Draw(shadow)
sd.arc(
    [CX - ring_r, CY - ring_r, CX + ring_r, CY + ring_r],
    start=start_ang,
    end=end_ang,
    fill=255,
    width=ring_w,
)
sx, sy, sa = arc_point(start_ang, ring_r)
sd.ellipse(
    [sx - ring_w // 2, sy - ring_w // 2, sx + ring_w // 2, sy + ring_w // 2],
    fill=255,
)
# 播放三角
tri = [(438, 370), (438, 654), (678, 512)]
sd.polygon(tri, fill=255)
shadow = shadow.filter(ImageFilter.GaussianBlur(26))
shadow_alpha = shadow.point(lambda v: int(v * 0.35))
offset_shadow = Image.new("RGBA", (S, S), (0, 0, 0, 0))
offset_shadow.paste((0, 0, 0, 255), (0, 22), shadow_alpha)
canvas = Image.alpha_composite(canvas, offset_shadow)

# 实际图形
gd.arc(
    [CX - ring_r, CY - ring_r, CX + ring_r, CY + ring_r],
    start=start_ang,
    end=end_ang,
    fill=255,
    width=ring_w,
)
gd.ellipse(
    [sx - ring_w // 2, sy - ring_w // 2, sx + ring_w // 2, sy + ring_w // 2],
    fill=255,
)

# 箭头（沿圆弧顺时针方向的切向三角）
tx, ty = -math.sin(sa), math.cos(sa)  # 切向
nx, ny = -math.cos(sa), -math.sin(sa)  # 指向圆心
px, py = sx, sy
tip = (px + tx * 96, py + ty * 96)
b1 = (px - tx * 12 + nx * 72, py - ty * 12 + ny * 72)
b2 = (px - tx * 12 - nx * 72, py - ty * 12 - ny * 72)
gd.polygon([tip, b1, b2], fill=255)

# 播放三角（略圆角效果：先画多边形再轻微模糊边缘）
gd.polygon(tri, fill=255)

white = Image.new("RGBA", (S, S), (255, 255, 255, 255))
white.putalpha(glyph)
canvas = Image.alpha_composite(canvas, white)

sizes = [16, 20, 24, 32, 40, 48, 64, 128, 256]
canvas.resize((256, 256), Image.LANCZOS).save(
    os.path.join(OUT_DIR, "app.png"), "PNG"
)
canvas.save(os.path.join(OUT_DIR, "app.ico"), format="ICO", sizes=[(s, s) for s in sizes])
print("wrote app.ico and app.png")
