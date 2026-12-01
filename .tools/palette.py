"""从种子色生成一套 Material 3 的明暗色板。

tone 用 CIELAB 的 L*（M3 用 Cam16 J，取值几乎一致），搜索对应的 HSL 明度，
色相全程不变；饱和度按色角色递减。生成后逐个核对 WCAG 对比度——
可读性由校验保证，而不是靠取色手气。
"""
import colorsys
import sys

KEYS = ["primary", "on-primary", "primary-container", "on-primary-container",
        "secondary-container", "on-secondary-container",
        "tertiary", "tertiary-container", "on-tertiary-container"]


def hsl(h, s, l):
    r, g, b = colorsys.hls_to_rgb((h % 360) / 360.0, max(0, min(100, l)) / 100.0, max(0, min(100, s)) / 100.0)
    return (round(r * 255), round(g * 255), round(b * 255))


def lin(c):
    c /= 255.0
    return c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4


def lum(rgb):
    r, g, b = (lin(v) for v in rgb)
    return 0.2126 * r + 0.7152 * g + 0.0722 * b


def lab_l(rgb):
    y = lum(rgb)
    f = y ** (1 / 3) if y > 216 / 24389 else (841 / 108) * y + 4 / 29
    return 116 * f - 16


def tone(h, s, target):
    """固定色相与饱和度，取感知亮度为 target 的那一点。"""
    if target <= 0:
        return (0, 0, 0)
    if target >= 100:
        return (255, 255, 255)
    lo, hi = 0.0, 100.0
    for _ in range(26):
        mid = (lo + hi) / 2
        if lab_l(hsl(h, s, mid)) < target:
            lo = mid
        else:
            hi = mid
    return hsl(h, s, (lo + hi) / 2)


def hexof(rgb):
    return "#%02X%02X%02X" % rgb


def seed_hsl(hexs):
    hexs = hexs.lstrip("#")
    r, g, b = (int(hexs[i:i + 2], 16) / 255 for i in (0, 2, 4))
    h, l, s = colorsys.rgb_to_hls(r, g, b)
    return h * 360, s * 100


def light_scheme(seed):
    h, s = seed_hsl(seed)
    p = min(s, 72)
    t = (h + 42) % 360
    return {
        "primary": tone(h, p, 40),
        "on-primary": (255, 255, 255),
        "primary-container": tone(h, p * 0.95, 90),
        "on-primary-container": tone(h, p, 10),
        "secondary-container": tone(h, p * 0.45, 90),
        "on-secondary-container": tone(h, p * 0.5, 10),
        "tertiary": tone(t, p * 0.9, 40),
        "tertiary-container": tone(t, p * 0.8, 90),
        "on-tertiary-container": tone(t, p * 0.8, 10),
    }


def dark_scheme(seed):
    h, s = seed_hsl(seed)
    p = min(s, 72)
    t = (h + 42) % 360
    return {
        "primary": tone(h, p * 0.82, 80),
        "on-primary": tone(h, p * 0.82, 20),
        "primary-container": tone(h, p * 0.62, 30),
        "on-primary-container": tone(h, p * 0.55, 90),
        "secondary-container": tone(h, p * 0.22, 30),
        "on-secondary-container": tone(h, p * 0.30, 90),
        "tertiary": tone(t, p * 0.75, 80),
        "tertiary-container": tone(t, p * 0.55, 30),
        "on-tertiary-container": tone(t, p * 0.45, 90),
    }


SEEDS = [
    ("violet", "#6750A4"),
    ("blue", "#0B57D0"),
    ("teal", "#006A6E"),
    ("green", "#3C6B1E"),
    ("rose", "#A4305C"),
    ("amber", "#8A5200"),
    ("graphite", "#57565C"),
]

LIGHT_SURF = (254, 247, 255)
DARK_SURF = (20, 18, 24)
LIGHT_S = (243, 237, 247)
DARK_S = (33, 31, 38)


def contrast(a, b):
    la, lb = lum(a), lum(b)
    hi, lo = max(la, lb), min(la, lb)
    return (hi + 0.05) / (lo + 0.05)


fail = 0
for name, seed in SEEDS:
    for theme, fn, surf, card in (("light", light_scheme, LIGHT_SURF, LIGHT_S),
                                  ("dark", dark_scheme, DARK_SURF, DARK_S)):
        pal = fn(seed)
        sel = f'html[data-theme="dark"][data-accent="{name}"]' if theme == "dark" else f'html[data-accent="{name}"]'
        print(sel + " {")
        for k in KEYS:
            print(f"  --{k}: {hexof(pal[k])};")
        print("}")
        checks = [
            ("primary 作正文(surface)", pal["primary"], surf, 4.5),
            ("primary 作正文(卡片)", pal["primary"], card, 4.5),
            ("filled 按钮文字", pal["on-primary"], pal["primary"], 4.5),
            ("容器上的文字", pal["on-primary-container"], pal["primary-container"], 7.0),
            ("chip 底 vs surface", pal["primary-container"], surf, 1.08),
            ("次容器上的文字", pal["on-secondary-container"], pal["secondary-container"], 6.0),
        ]
        bad = [(n, round(contrast(c1, c2), 2), need) for n, c1, c2, need in checks if contrast(c1, c2) < need]
        if bad:
            fail += 1
            print(f"/* !! {name}/{theme}: {bad} */")
    print()

sys.exit(1 if fail else 0)
