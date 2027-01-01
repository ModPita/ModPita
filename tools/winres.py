"""exe に入れるアイコンと製品情報（rsrc_windows_amd64.syso）を作ります。  使い方: python3 tools/winres.py
必要なもの: pip install pillow。版の番号や作者名は internal/core から読みます。"""
import io, re, struct
from pathlib import Path
from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parent.parent
src = lambda n: (ROOT / "internal/core" / n).read_text(encoding="utf-8")
VERSION = re.search(r'const Version = "([\d.]+)"', src("api.go"))[1]
AUTHOR = re.search(r'Author\s*=\s*"([^"]*)"', src("about.go"))[1]


def icon(n):
    k = 8
    m = Image.new("RGBA", (32 * k, 32 * k), (0, 0, 0, 0))
    d = ImageDraw.Draw(m)
    d.rounded_rectangle((0, 0, 32 * k - 1, 32 * k - 1), 5 * k, fill="#22315c")
    for x, y, c in [(5, 5, 0), (21, 5, 0), (5, 13, 0), (21, 21, 0), (13, 5, 1), (13, 13, 1), (13, 21, 1)]:
        d.rectangle((x * k, y * k, (x + 6) * k - 1, (y + 6) * k - 1), fill=["#7f8fbd", "#ffc83d"][c])
    b = io.BytesIO()
    m.resize((n, n), Image.LANCZOS).save(b, "PNG")
    return b.getvalue()


def pad(b):
    return b + b"\0" * (-len(b) % 4)


def node(key, value=b"", text=False, kids=()):
    """VERSIONINFO の1項目。長さ、値の長さ、種類、名前、値、子の順に並びます。"""
    size = len(value) // 2 if text else len(value)
    body = pad(struct.pack("<HHH", 0, size, int(text)) + key.encode("utf-16le") + b"\0\0") + value
    for k in kids:
        body = pad(body) + k
    return struct.pack("<H", len(body)) + body[2:]


def version_info():
    v = [int(x) for x in VERSION.split(".")] + [0]
    ms, ls = v[0] << 16 | v[1], v[2] << 16 | v[3]
    fixed = struct.pack("<13I", 0xFEEF04BD, 0x10000, ms, ls, ms, ls, 0x3F, 0, 0x40004, 1, 0, 0, 0)
    s = lambda k, t: node(k, (t + "\0").encode("utf-16le"), True)
    strings = [s("CompanyName", AUTHOR), s("FileDescription", "モドピタ（ModPita）"), s("FileVersion", VERSION), s("InternalName", "ModPita"),
               s("LegalCopyright", f"Copyright (C) 2026-2027 {AUTHOR} / GPL-3.0"), s("OriginalFilename", "ModPita.exe"),
               s("ProductName", "ModPita"), s("ProductVersion", VERSION)]
    return node("VS_VERSION_INFO", fixed, kids=[
        node("StringFileInfo", text=True, kids=[node("041104b0", text=True, kids=strings)]),
        node("VarFileInfo", text=True, kids=[node("Translation", struct.pack("<HH", 0x0411, 0x04B0))])])


sizes = [16, 24, 32, 48, 64, 256]
images = [icon(n) for n in sizes]
group = struct.pack("<HHH", 0, 1, len(sizes)) + b"".join(
    struct.pack("<BBBBHHIH", n % 256, n % 256, 0, 0, 1, 32, len(d), i + 1) for i, (n, d) in enumerate(zip(sizes, images)))
leaves = [(3, i + 1, d) for i, d in enumerate(images)] + [(14, 1, group), (16, 1, version_info())]
types = [3, 14, 16]
head = lambda n: struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n)
by = {t: [x for x in leaves if x[0] == t] for t in types}
off, tdir, ldir, entry, data = 16 + 8 * len(types), {}, {}, {}, {}
for t in types:
    tdir[t] = off
    off += 16 + 8 * len(by[t])
for x in leaves:
    ldir[x[:2]] = off
    off += 24
for x in leaves:
    entry[x[:2]] = off
    off += 16
off = (off + 7) & ~7
start = off
for x in leaves:
    data[x[:2]] = off
    off += (len(x[2]) + 7) & ~7
o = head(len(types)) + b"".join(struct.pack("<II", t, 1 << 31 | tdir[t]) for t in types)
for t in types:
    o += head(len(by[t])) + b"".join(struct.pack("<II", x[1], 1 << 31 | ldir[x[:2]]) for x in by[t])
for x in leaves:
    o += head(1) + struct.pack("<II", 0x0411, entry[x[:2]])
reloc = []
for x in leaves:
    reloc.append(len(o))
    o += struct.pack("<IIII", data[x[:2]], len(x[2]), 0, 0)
o += b"\0" * (start - len(o))
for x in leaves:
    o += x[2] + b"\0" * (-len(x[2]) % 8)
rp = 60 + len(o)
f = struct.pack("<HHIIIHH", 0x8664, 1, 0, rp + 10 * len(reloc), 1, 0, 0)
f += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(o), 60, rp, 0, len(reloc), 0, 0x40000040) + o
f += b"".join(struct.pack("<IIH", r, 0, 3) for r in reloc)
f += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0) + struct.pack("<I", 4)
(ROOT / "rsrc_windows_amd64.syso").write_bytes(f)
print("rsrc_windows_amd64.syso", VERSION, AUTHOR)
