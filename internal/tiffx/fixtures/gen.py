#!/usr/bin/env python3
"""Generates the small synthetic TIFFs of internal/tiffx tests and expected.json.
Run: python3 -I gen.py   (needs Pillow for the LZW + predictor file)."""
import json, struct, os
from PIL import Image

here = os.path.dirname(os.path.abspath(__file__))
W, H = 37, 23

def px(x, y):
    return ((x * 7 + y) % 256, (y * 11 + x * 3) % 256, (x * y) % 256)

def make_image():
    im = Image.new("RGB", (W, H))
    for y in range(H):
        for x in range(W):
            im.putpixel((x, y), px(x, y))
    return im

def packbits(b):
    out = bytearray(); i = 0
    while i < len(b):
        j = i
        while j + 1 < len(b) and b[j + 1] == b[i] and j - i < 127:
            j += 1
        if j > i:
            out += bytes([257 - (j - i + 1) & 0xFF, b[i]]); i = j + 1
        else:
            k = i
            while k + 1 < len(b) and k - i < 127 and not (k + 2 < len(b) and b[k + 1] == b[k + 2]):
                k += 1
            n = k - i + 1
            out += bytes([n - 1]) + b[i:i + n]; i += n
    return bytes(out)

def write_tiff(path, bo, entries, blobs):
    """entries: list of (tag, type, [values]); strip data are appended after IFD."""
    e = "<" if bo == "II" else ">"
    tsz = {1: 1, 3: 2, 4: 4}
    tfmt = {1: "B", 3: "H", 4: "I"}
    entries = sorted(entries)
    ifd_off = 8
    ifd_size = 2 + 12 * len(entries) + 4
    data = bytearray(); extra_base = ifd_off + ifd_size
    # blobs placed first, then overflow values
    blob_offs = []
    pos = extra_base
    for b in blobs:
        blob_offs.append(pos); data += b; pos += len(b)
    ents = bytearray()
    for tag, typ, vals in entries:
        if vals == "OFFS":
            vals = blob_offs
        elif vals == "COUNTS":
            vals = [len(b) for b in blobs]
        raw = b"".join(struct.pack(e + tfmt[typ], v) for v in vals)
        if len(raw) <= 4:
            ents += struct.pack(e + "HHI", tag, typ, len(vals)) + raw.ljust(4, b"\0")
        else:
            if pos % 2: data += b"\0"; pos += 1
            ents += struct.pack(e + "HHII", tag, typ, len(vals), pos)
            data += raw; pos += len(raw)
    out = bo.encode() + struct.pack(e + "HI", 42, ifd_off)
    out += struct.pack(e + "H", len(entries)) + bytes(ents) + struct.pack(e + "I", 0) + bytes(data)
    open(path, "wb").write(out)

def pixels_rgb():
    return [[px(x, y) for x in range(W)] for y in range(H)]

expected = {}
def expect(name, rows):  # rows of (r,g,b,a)
    expected[name] = {"w": W, "h": H, "rgba": "".join("%02x%02x%02x%02x" % p for r in rows for p in r)}

# 1. Pillow: little endian, LZW, predictor 2, one strip per row
im = make_image()
im.save(os.path.join(here, "lzw_pred_le.tif"), compression="tiff_lzw", tiffinfo={317: 2, 278: 1})
chk = Image.open(os.path.join(here, "lzw_pred_le.tif"))
assert chk.tag_v2.get(317) == 2 and chk.tag_v2.get(259) == 5, dict(chk.tag_v2)
expect("lzw_pred_le.tif", [[px(x, y) + (255,) for x in range(W)] for y in range(H)])

# 2. big endian, uncompressed, strips of 5 rows
rows = pixels_rgb()
def strips(rows, rps, spp=3, f=lambda r: r):
    out = []
    for y0 in range(0, H, rps):
        out.append(b"".join(bytes(v for p in rows[y] for v in p[:spp]) for y in range(y0, min(H, y0 + rps))))
    return out
common = lambda bo, comp, rps, spp, extra=(): [
    (256, 3, [W]), (257, 3, [H]), (258, 3, [8] * spp), (259, 3, [comp]), (262, 3, [2]),
    (273, 4, "OFFS"), (277, 3, [spp]), (278, 3, [rps]), (279, 4, "COUNTS")] + list(extra)
write_tiff(os.path.join(here, "raw_be.tif"), "MM", common("MM", 1, 5, 3), strips(rows, 5))
expect("raw_be.tif", [[p + (255,) for p in r] for r in rows])

# 3. little endian, PackBits, RGBA (extra sample ignored), 4 rows per strip, SHORT offsets not possible -> LONG
rows4 = [[px(x, y) + ((x + y) % 256,) for x in range(W)] for y in range(H)]
bl = [packbits(b) for b in strips(rows4, 4, 4)]
write_tiff(os.path.join(here, "packbits_rgba_le.tif"), "II", common("II", 32773, 4, 4, [(338, 3, [2])]), bl)
expect("packbits_rgba_le.tif", [[p[:3] + (255,) for p in r] for r in rows4])

# 4. big endian, 8-bit grey, tiles 16x16, uncompressed, WhiteIsZero
TW = TH = 16
g = lambda x, y: (x * 5 + y * 9) % 256
tiles = []
for ty in range(0, H, TH):
    for tx in range(0, W, TW):
        tiles.append(bytes(g(x, y) if x < W and y < H else 0 for y in range(ty, ty + TH) for x in range(tx, tx + TW)))
ent = [(256, 3, [W]), (257, 3, [H]), (258, 3, [8]), (259, 3, [1]), (262, 3, [0]),
       (277, 3, [1]), (322, 3, [TW]), (323, 3, [TH]), (324, 4, "OFFS"), (325, 4, "COUNTS")]
write_tiff(os.path.join(here, "grey_tiles_be.tif"), "MM", ent, tiles)
expect("grey_tiles_be.tif", [[(255 - g(x, y),) * 3 + (255,) for x in range(W)] for y in range(H)])

# 5. little endian, palette, uncompressed, one strip
pal = lambda x, y: (x + y * 2) % 256
cmap = [((i * 257) if k == 0 else (((255 - i) * 257) if k == 1 else ((i * 3 % 256) * 257))) for k in range(3) for i in range(256)]
data = bytes(pal(x, y) for y in range(H) for x in range(W))
ent = [(256, 3, [W]), (257, 3, [H]), (258, 3, [8]), (259, 3, [1]), (262, 3, [3]),
       (273, 4, "OFFS"), (277, 3, [1]), (278, 3, [H]), (279, 4, "COUNTS"), (320, 3, cmap)]
write_tiff(os.path.join(here, "palette_le.tif"), "II", ent, [data])
expect("palette_le.tif", [[(cmap[pal(x, y)] >> 8, cmap[256 + pal(x, y)] >> 8, cmap[512 + pal(x, y)] >> 8, 255) for x in range(W)] for y in range(H)])

# sanity: Pillow reads our handmade ones identically
for name in expected:
    im2 = Image.open(os.path.join(here, name))
    if im2.mode == "RGBA" and name.startswith("packbits"):
        im2 = im2.convert("RGB").convert("RGBA")  # Forge ignores the extra sample (opaque)
    im2 = im2.convert("RGBA")
    got = "".join("%02x%02x%02x%02x" % im2.getpixel((x, y)) for y in range(H) for x in range(W))
    if got != expected[name]["rgba"]:
        print("MISMATCH vs Pillow:", name)

json.dump(expected, open(os.path.join(here, "expected.json"), "w"))
print("ok", sorted(expected))
