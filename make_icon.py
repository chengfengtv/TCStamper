#!/usr/bin/env python3
"""Generate TCStamper AppIcon.icns (macOS) and AppIcon.ico (Windows)."""
import math, os, subprocess, sys
from PIL import Image, ImageDraw, ImageFont

OUT_DIR = os.path.dirname(os.path.abspath(__file__))
ASSETS = os.path.join(OUT_DIR, "Assets")
os.makedirs(ASSETS, exist_ok=True)


def make_icon(size=1024):
    # Work at 1024x1024 with super-sampled rounded squircle
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    px = img.load()

    pad = int(size * 0.08)
    r = int(size * 0.21)
    x0, y0, x1, y1 = pad, pad, size - pad, size - pad

    # Create rounded rect mask
    mask = Image.new("L", (size, size), 0)
    md = ImageDraw.Draw(mask)
    md.rounded_rectangle([x0, y0, x1, y1], radius=r, fill=255)

    # Gradient background: deep slate-navy -> rich indigo-teal
    bg = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    bg_px = bg.load()
    for y in range(y0, y1 + 1):
        ty = (y - y0) / max(1, y1 - y0)
        for x in range(x0, x1 + 1):
            tx = (x - x0) / max(1, x1 - x0)
            t = 0.65 * ty + 0.35 * tx
            R = int(18 + t * (26 - 18))
            G = int(28 + t * (54 - 28))
            B = int(48 + t * (82 - 48))
            # subtle radial glow near top-left
            dx = (x - (x0 + (x1 - x0) * 0.3)) / (size * 0.6)
            dy = (y - (y0 + (y1 - y0) * 0.25)) / (size * 0.6)
            g = max(0.0, 1.0 - math.hypot(dx, dy))
            R = min(255, int(R + g * 24))
            G = min(255, int(G + g * 62))
            B = min(255, int(B + g * 88))
            bg_px[x, y] = (R, G, B, 255)

    img.paste(bg, (0, 0), mask)
    d = ImageDraw.Draw(img)

    # Subtle inner border highlight
    d.rounded_rectangle([x0 + 4, y0 + 4, x1 - 4, y1 - 4], radius=r - 3,
                        outline=(120, 210, 255, 70), width=6)

    # Film sprocket holes on top & bottom bars
    hole_w, hole_h = int(size * 0.055), int(size * 0.042)
    hole_r = int(size * 0.012)
    for row_y in [y0 + int(size * 0.065), y1 - int(size * 0.065) - hole_h]:
        for i in range(6):
            hx = x0 + int(size * 0.095) + i * int(size * 0.118)
            d.rounded_rectangle([hx, row_y, hx + hole_w, row_y + hole_h],
                                radius=hole_r, fill=(140, 215, 255, 55))

    # Central timecode badge (glassy dark card with cyan accent)
    bx0, by0 = x0 + int(size * 0.085), int(size * 0.265)
    bx1, by1 = x1 - int(size * 0.085), int(size * 0.605)
    d.rounded_rectangle([bx0, by0, bx1, by1], radius=int(size * 0.055),
                        fill=(10, 18, 32, 215), outline=(56, 210, 245, 220), width=8)

    # "TC" crisp geometric letters drawn cleanly (or monospace font)
    font = None
    for fp in [
        "/System/Library/Fonts/SFNSMono.ttf",
        "/System/Library/Fonts/Menlo.ttc",
        "/System/Library/Fonts/Supplemental/Courier New Bold.ttf",
    ]:
        if os.path.exists(fp):
            try:
                font = ImageFont.truetype(fp, int(size * 0.22))
                break
            except Exception:
                pass
    if font is None:
        font = ImageFont.load_default()

    text = "TC"
    bbox = d.textbbox((0, 0), text, font=font)
    tw, th = bbox[2] - bbox[0], bbox[3] - bbox[1]
    tx = (bx0 + bx1 - tw) // 2 - bbox[0]
    ty = (by0 + by1 - th) // 2 - bbox[1] - int(size * 0.01)
    # Glow shadow
    d.text((tx, ty + 4), text, font=font, fill=(0, 180, 230, 90))
    d.text((tx, ty), text, font=font, fill=(235, 250, 255, 255))

    # Small red recording / sync dot in top-right of TC card
    dot_r = int(size * 0.024)
    dcx, dcy = bx1 - int(size * 0.065), by0 + int(size * 0.065)
    d.ellipse([dcx - dot_r, dcy - dot_r, dcx + dot_r, dcy + dot_r], fill=(255, 90, 95, 255))

    # LTC audio waveform bars underneath the badge
    bar_count = 19
    bar_area_x0 = bx0 + int(size * 0.03)
    bar_area_x1 = bx1 - int(size * 0.03)
    bar_cy = int(size * 0.725)
    step = (bar_area_x1 - bar_area_x0) / bar_count
    bar_w = max(8, int(step * 0.56))
    heights = [0.22, 0.45, 0.85, 0.35, 0.95, 0.60, 0.30, 0.88, 0.98, 0.52,
               0.92, 0.75, 0.38, 0.90, 0.42, 0.80, 0.55, 0.32, 0.20]
    max_h = int(size * 0.13)
    for i, h_frac in enumerate(heights):
        cx = int(bar_area_x0 + (i + 0.5) * step)
        hh = max(10, int(max_h * h_frac / 2))
        t = i / (bar_count - 1)
        color = (int(48 + t * 50), int(218 - t * 35), int(240 + t * 15), 240)
        d.rounded_rectangle([cx - bar_w // 2, bar_cy - hh, cx + bar_w // 2, bar_cy + hh],
                            radius=bar_w // 2, fill=color)

    return img


def main():
    icon = make_icon(1024)
    png_path = os.path.join(ASSETS, "AppIcon_1024.png")
    icon.save(png_path)

    # 1. Build macOS .icns via iconutil
    iconset = os.path.join(ASSETS, "AppIcon.iconset")
    os.makedirs(iconset, exist_ok=True)
    sizes = [16, 32, 128, 256, 512]
    for s in sizes:
        icon.resize((s, s), Image.Resampling.LANCZOS).save(os.path.join(iconset, f"icon_{s}x{s}.png"))
        icon.resize((s * 2, s * 2), Image.Resampling.LANCZOS).save(os.path.join(iconset, f"icon_{s}x{s}@2x.png"))
    icns_path = os.path.join(ASSETS, "AppIcon.icns")
    subprocess.run(["iconutil", "-c", "icns", iconset, "-o", icns_path], check=True)

    # 2. Build Windows .ico (multi-resolution)
    ico_path = os.path.join(ASSETS, "AppIcon.ico")
    icon.save(ico_path, format="ICO", sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
    print("Generated:", icns_path, "and", ico_path)


if __name__ == "__main__":
    main()
