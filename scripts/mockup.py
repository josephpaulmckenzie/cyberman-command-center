#!/usr/bin/env python3
"""Render Cyberman Command Center mockup PNG (dark charcoal/silver/teal).

Design-history artifact (pre-v1.6 concept), kept in scripts/ for
reference; not used by the build.
"""
from PIL import Image, ImageDraw, ImageFont

W, H = 980, 880
BG = (11, 15, 20); CARD = (20, 27, 36); EDGE = (44, 58, 72)
TEAL = (44, 232, 213); SILVER = (205, 214, 224); MUTED = (130, 145, 160)
F = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
FB = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
def font(p, s): return ImageFont.truetype(p, s)

img = Image.new("RGB", (W, H), BG); d = ImageDraw.Draw(img)
# menu bar
d.rectangle([0, 0, W, 34], fill=(16, 22, 30))
d.text((18, 8), "  Cyberman Command Center", font=font(FB, 15), fill=SILVER)
d.text((W-190, 8), "Phone 78%   12:58 PM", font=font(F, 14), fill=TEAL)
# dropdown panel
d.rounded_rectangle([560, 40, 962, 210], 14, fill=CARD, outline=EDGE, width=2)
d.text((584, 56), "CYBERMAN", font=font(FB, 17), fill=TEAL)
rows = ["Phone battery        78% charging", "Bridge               running",
        "Lights               on · 100% · warm", "Mac agent            connected"]
y = 88
for r in rows:
    d.text((584, y), r, font=font(F, 15), fill=SILVER); y += 27
# main window cards
d.text((36, 58), "Command Center", font=font(FB, 30), fill=SILVER)
d.text((36, 98), "Phone · Watch · Lights · Mac — one place", font=font(F, 16), fill=MUTED)
cards = [
    ("PHONE", ["Battery 78% · charging", "Bridge running · Mercury linked", "[ Ring ]  [ Photo ]  [ Battery ]"]),
    ("LIGHTS", ["On · 100% · 3000K", "[ On ] [ Off ] [ Movie ] [ Night ]", "[ Focus ] [ Sunrise ] [ Party ]"]),
    ("TEXTS", ["Latest: Mom — on my way", "[ Read texts ]  [ Send text… ]", "Confirmation before every send"]),
    ("MUSIC", ["Pandora — Bob Dylan", "[ Play/Pause ] [ Skip ] [ Vol + ]", "play <artist> from anywhere"]),
    ("CLIPBOARD", ["History synced phone ↔ Mac", "1. https://…  2. tracking #…", "[ Send to phone ] [ Search ]"]),
    ("SPARK", ["Ask Spark anything", "[ Type a message…        ]", "Replies land here + your wrist"]),
]
cw, ch, gap, x0, y0 = 452, 168, 20, 36, 240
for i, (title, lines) in enumerate(cards):
    x = x0 + (i % 2) * (cw + gap); y = y0 + (i // 2) * (ch + gap)
    d.rounded_rectangle([x, y, x+cw, y+ch], 16, fill=CARD, outline=EDGE, width=2)
    d.text((x+22, y+18), title, font=font(FB, 16), fill=TEAL)
    ly = y + 52
    for ln in lines:
        d.text((x+22, ly), ln, font=font(F, 16), fill=SILVER); ly += 34
img.save("/home/hatch/workspace/your_files/cybermanwatch/command-center-mockup.png")
print("saved")
