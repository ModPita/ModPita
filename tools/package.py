"""Windows用のZIPを作ります。  使い方: python3 tools/package.py [--release]
--release を付けると、連絡先や公開ページが空のときは作らずに止まります。"""
import hashlib, os, re, subprocess, sys, zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
os.chdir(ROOT)
api = Path("internal/core/api.go").read_text(encoding="utf-8")
about = Path("internal/core/about.go").read_text(encoding="utf-8")
version = re.search(r'const Version = "([\d.]+)"', api)[1]
info = dict(re.findall(r'^\s*(Author|Contact|Repo)\s*=\s*"([^"]*)"', about, re.M))
if "--release" in sys.argv:
    empty = [k for k, v in info.items() if not v]
    if empty:
        sys.exit("internal/core/about.go の " + "、".join(empty) + " を入れてから作ってください")
    for doc in Path(".").glob("*.md"):
        if "【" in doc.read_text(encoding="utf-8"):
            sys.exit(f"{doc} に、まだ埋めていない【 】があります")
    if version.encode("utf-16le") not in Path("rsrc_windows_amd64.syso").read_bytes():
        sys.exit("python3 tools/winres.py を実行して、exeの製品情報を新しくしてください")
out = ROOT / "out"
out.mkdir(exist_ok=True)
env = dict(os.environ, GOOS="windows", GOARCH="amd64", CGO_ENABLED="0")
subprocess.run(["go", "build", "-trimpath", "-ldflags", "-s -w -H windowsgui", "-o", str(out / "ModPita.exe"), "."], check=True, env=env)
target = out / "ModPita-windows.zip"
contact = info["Contact"] or "（準備中）"
with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as z:
    z.write(out / "ModPita.exe", "ModPita.exe")
    z.write("LICENSE", "LICENSE.txt")
    for f in sorted(Path("dist").glob("*.txt")):
        t = f.read_text(encoding="utf-8").replace("{version}", version).replace("{author}", info["Author"]).replace("{contact}", contact)
        z.writestr(f.name, "\ufeff" + t.replace("\n", "\r\n"))
print(target.name, version, "sha256:", hashlib.sha256(target.read_bytes()).hexdigest())
