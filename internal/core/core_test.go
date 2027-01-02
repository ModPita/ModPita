package core_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"modpita/internal/core"
	"modpita/internal/fake"
)

var ctx = context.Background()

func nop(string, int, int) {}

func setup(t *testing.T) *core.App {
	d := t.TempDir()
	mc := filepath.Join(d, "日本語 フォルダー", ".minecraft")
	os.MkdirAll(mc, 0o755)
	os.WriteFile(filepath.Join(mc, "launcher_profiles.json"), []byte(`{"profiles":{"mine":{"name":"大事","x":1}},"settings":{"a":true},"version":3}`), 0o644)
	os.WriteFile(filepath.Join(mc, "options.txt"), []byte("key"), 0o644)
	return &core.App{Data: filepath.Join(d, "data"), MC: mc, Running: func() bool { return false }}
}
func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestMatrixAndPlan(t *testing.T) {
	defer fake.Start(nil).Close()
	c := must[[]core.Combo](t)(core.Matrix(ctx, []string{"P1", "P3", "P4"}))
	if c[0].MC != "1.21.1" || c[0].Loader != "neoforge" || len(c[0].OK) != 3 {
		t.Fatalf("一番良い組み合わせが違う: %+v", c[0])
	}
	p := must[*core.Plan](t)(core.MakePlan(ctx, "1.21.1", "neoforge", []string{"P3"}, nil))
	if len(p.Items) != 2 || p.Items[1].Title != "Ponder" || p.Items[1].NeededBy != "Create" {
		t.Fatalf("前提MODが入らない: %+v", p.Items)
	}
	p = must[*core.Plan](t)(core.MakePlan(ctx, "26.2", "fabric", []string{"P3"}, nil))
	if len(p.Missing) != 1 {
		t.Fatal("対応版なしを検出できない")
	}
}

func TestCreateShareImport(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	in := must[*core.Instance](t)(a.Create(ctx, "テスト", "1.21.1", "fabric", []string{"P2", "P5"}, nop))
	if len(in.Mods) != 4 {
		t.Fatalf("MOD数 %d", len(in.Mods))
	}
	var lp struct {
		Profiles map[string]map[string]any
		Settings map[string]any
	}
	b, _ := os.ReadFile(filepath.Join(a.MC, "launcher_profiles.json"))
	json.Unmarshal(b, &lp)
	pr := lp.Profiles["modpita-"+in.ID]
	if lp.Profiles["mine"]["x"] != 1.0 || lp.Settings["a"] != true || pr["lastVersionId"] != "fabric-loader-0.20.1-1.21.1" {
		t.Fatalf("ランチャー設定: %s", b)
	}
	if _, err := os.Stat(filepath.Join(a.MC, "launcher_profiles.json.modpita-backup")); err != nil {
		t.Fatal("控えがない")
	}
	g, _ := a.GameDir(in.ID)
	if x, _ := os.ReadFile(filepath.Join(g, "options.txt")); string(x) != "key" {
		t.Fatal("操作設定が引き継がれない")
	}
	if f := must[[]core.Finding](t)(a.Check(in.ID)); len(f) != 0 {
		t.Fatalf("正常なのに警告: %+v", f)
	}
	// 前提を止めると、起動前チェックが気づく
	for _, m := range a.List()[0].Mods {
		if m.Title == "Fabric API" {
			must[*core.Instance](t)(a.Toggle(in.ID, m.File, false))
		}
	}
	f := must[[]core.Finding](t)(a.Check(in.ID))
	if len(f) != 1 || f[0].Find != "fabric-api" {
		t.Fatalf("不足を検出できない: %+v", f)
	}
	pack, _, left, err := a.Export(in.ID, true)
	if err != nil || len(left) != 0 {
		t.Fatal(err, left)
	}
	in2 := must[*core.Instance](t)(a.Import(ctx, pack, nop))
	if len(in2.Mods) != 3 || in2.Mods[0].Title != "Iris Shaders" {
		t.Fatalf("読み込み: %+v", in2.Mods)
	}
	p := must[string](t)(a.Trash(in2.ID))
	if _, err := os.Stat(filepath.Join(p, "game")); err != nil || len(a.List()) != 1 {
		t.Fatal("片付け")
	}
}

func addJar(a *core.App, id, n string, b []byte, force bool) ([]string, error) {
	s, err := core.Stage(ctx, n, b, "")
	if err != nil {
		return nil, err
	}
	return a.AddStaged(ctx, id, s[0].Key, force)
}

func TestOutside(t *testing.T) {
	s := fake.Start(nil)
	defer s.Close()
	a := setup(t)
	old := fake.Jar(map[string]string{"mcmod.info": `[{"modid":"ic","name":"Industrial","version":"2","mcversion":"1.12.2"}]`, "a/B.class": "x"})
	guess := fake.Jar(map[string]string{"mcmod.info": `[{"modid":"q","name":"Q","version":"2","mcversion":"${mc}"}]`})
	zipped := fake.Jar(map[string]string{"readme.txt": "x", "日本語/foo-1.12.2-3.4.jar": string(guess)})
	st := must[[]*core.Staged](t)(core.Stage(ctx, "ic2.zip", old, "")) // zipのまま使うMOD
	if st[0].File != "ic2.jar" || st[0].MC != "[1.12.2]" || st[0].Guess {
		t.Fatalf("%+v", st[0])
	}
	st2 := must[[]*core.Staged](t)(core.Stage(ctx, "pack.zip", zipped, ""))
	if st2[0].Title != "Q" || !st2[0].Guess || st2[0].MC != "[1.12.2]" {
		t.Fatalf("%+v", st2[0])
	}
	c := must[[]core.Combo](t)(core.Matrix(ctx, []string{st[0].Key, st2[0].Key}))
	if c[0].MC != "1.12.2" || c[0].Loader != "forge" || len(c[0].OK) != 2 || len(c[0].Unsure) != 1 {
		t.Fatalf("%+v", c[0])
	}
	// GitHub: 照合値あり・なし・不一致
	page := "https://github.com/someone/minimap/releases/tag/x"
	as := must[[]core.Asset](t)(core.GitHubFiles(ctx, page))
	if len(as) != 3 {
		t.Fatalf("%+v", as)
	}
	url := func(n string) string {
		for _, x := range as {
			if x.Name == n {
				return x.URL
			}
		}
		t.Fatal(n)
		return ""
	}
	if _, err := core.GitHubGet(ctx, page, url("minimap-bad.jar")); err == nil {
		t.Fatal("照合値の違うファイルを通した")
	}
	if _, err := core.GitHubGet(ctx, page, "https://evil.example/x.jar"); err == nil {
		t.Fatal("一覧にないファイルを通した")
	}
	g := must[[]*core.Staged](t)(core.GitHubGet(ctx, page, url("minimap-fabric-3.1.jar")))[0]
	// 手持ち＋検索のMODを混ぜて作ると、前提のFabric APIも入る
	p := must[*core.Plan](t)(core.MakePlan(ctx, "1.21.1", "fabric", []string{"P1", g.Key}, nil))
	if len(p.Items) != 3 || len(p.Problems) != 0 {
		t.Fatalf("%+v", p)
	}
	in := must[*core.Instance](t)(a.Create(ctx, "混在", "1.21.1", "fabric", []string{"P1", g.Key}, nop))
	if len(in.Mods) != 3 {
		t.Fatalf("%+v", in.Mods)
	}
	if f := must[[]core.Finding](t)(a.Check(in.ID)); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
	_, _, left, err := a.Export(in.ID, false)
	if err != nil || len(left) != 0 {
		t.Fatal("GitHubのMODは共有できるはず", left, err)
	}
	of := must[[]*core.Staged](t)(core.Stage(ctx, "OptiFine_1.21.1_HD_U_J1.jar", fake.Jar(map[string]string{"optifine/Installer.class": "x"}), ""))[0]
	if w := a.Warnings(in.ID, of.Key); of.MC != "[1.21.1]" || len(w) != 1 || !strings.Contains(w[0], "OptiFine") {
		t.Fatalf("%+v %v", of, w)
	}
	for n, b := range map[string][]byte{"x.rar": old, "x.zip": []byte("PK"), "n.zip": fake.Jar(map[string]string{"a.txt": ""})} {
		if _, err := core.Stage(ctx, n, b, ""); err == nil {
			t.Error(n)
		}
	}
}

func TestWatcher(t *testing.T) {
	defer fake.Start(nil).Close()
	d := t.TempDir()
	put := func(n string, b []byte) { os.WriteFile(filepath.Join(d, n), b, 0o644) }
	j := fake.Jar(map[string]string{"fabric.mod.json": `{"id":"n","name":"New","version":"1"}`})
	put("before.jar", j)
	var w core.Watcher
	if err := w.Start(d); err != nil {
		t.Fatal(err)
	}
	put("new.jar.crdownload", j)
	put("photos.zip", fake.Jar(map[string]string{"a.jpg": "x"}))
	put("new.jar", j[:20]) // 途中
	w.Poll(ctx)
	put("new.jar", j)
	if f := w.Poll(ctx); len(f) != 0 {
		t.Fatalf("途中で読んだ %+v", f)
	}
	w.Poll(ctx)
	if f := w.Poll(ctx); len(f) != 1 || f[0].Name != "new.jar" || f[0].Items[0].Title != "New" {
		t.Fatalf("%+v", f)
	}
}

func TestOldForge(t *testing.T) {
	f := fake.Start([]byte("x"))
	defer f.Close()
	a := setup(t)
	d := filepath.Join(a.MC, "versions", "1.7.10-Forge10.13.4.1614-1.7.10")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, filepath.Base(d)+".json"), []byte("{}"), 0o644)
	in := must[*core.Instance](t)(a.Create(ctx, "x", "1.7.10", "forge", nil, nop))
	if in.VersionID != "1.7.10-Forge10.13.4.1614-1.7.10" {
		t.Fatal(in.VersionID)
	}
}

func TestLocalJar(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	in := must[*core.Instance](t)(a.Create(ctx, "x", "1.21.1", "fabric", nil, nop))
	forge := fake.Jar(map[string]string{"META-INF/mods.toml": "[[mods]]\nmodId='a'\ndescription='''\n[[mods]]\nmodId='z'\n'''\n[[dependencies.a]]\nmodId=\"minecraft\"\nmandatory=true\nversionRange=\"[1.20,1.21)\"\n"})
	if w := must[[]string](t)(addJar(a, in.ID, "a.jar", forge, false)); len(w) != 1 || !strings.Contains(w[0], "Forge") {
		t.Fatalf("%v", w)
	}
	old := fake.Jar(map[string]string{"fabric.mod.json": "{\"id\":\"b\",\"name\":\"B\",\"version\":\"1\",\"description\":\"a\nb\",\"depends\":{\"minecraft\":\"~1.20.1\"}}"})
	if w := must[[]string](t)(addJar(a, in.ID, "b.jar", old, false)); len(w) != 1 || !strings.Contains(w[0], "~1.20.1") {
		t.Fatalf("%v", w)
	}
	if len(a.List()[0].Mods) != 0 {
		t.Fatal("警告だけで入れてしまった")
	}
	for _, n := range []string{"../../evil.jar", "..\\evil.jar", "x/../../evil.jar"} {
		addJar(a, in.ID, n, old, true) // 断っても、mods内に収めてもよい
	}
	g, _ := a.GameDir(in.ID)
	es, _ := os.ReadDir(filepath.Join(g, "mods"))
	if len(es) > 2 {
		t.Fatal(es)
	}
	if _, err := os.Stat(filepath.Join(a.Data, "instances", "evil.jar")); err == nil {
		t.Fatal("外に書いた")
	}
	if _, err := addJar(a, in.ID, "c.jar", []byte("こわれ"), true); err == nil {
		t.Fatal("壊れたjarを受け入れた")
	}
}

func TestBadPacksAndHashes(t *testing.T) {
	s := fake.Start(nil)
	defer s.Close()
	mk := func(path, url string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, _ := z.Create("modrinth.index.json")
		json.NewEncoder(w).Encode(map[string]any{"formatVersion": 1, "game": "minecraft", "name": "x", "dependencies": map[string]string{"minecraft": "1.21.1", "fabric-loader": "0.20.1"},
			"files": []any{map[string]any{"path": path, "downloads": []string{url}, "hashes": map[string]string{"sha512": "00"}}}})
		z.Close()
		return b.Bytes()
	}
	good := s.URL + "/cdn/sodium-fabric-1.21.1.jar"
	for _, p := range []string{"../x.jar", "mods/../../x", "/x", "C:/x", "mods\\..\\x", "mods/x.jar:ads", "mods/.. /x"} {
		if _, err := core.ReadPack(mk(p, good)); err == nil {
			t.Errorf("危険な保存先を通した: %s", p)
		}
	}
	if _, err := core.ReadPack(mk("mods/x.jar", "http://evil.example/x.jar")); err == nil {
		t.Error("許可外の配布元を通した")
	}
	a := setup(t)
	if _, err := a.Import(ctx, mk("mods/x.jar", good), nop); err == nil || !strings.Contains(err.Error(), "一致しません") {
		t.Errorf("ハッシュ違い: %v", err)
	}
	if len(a.List()) != 0 {
		t.Error("失敗した構成が残った")
	}
}

func TestLauncherOpen(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	a.Running = func() bool { return true }
	if _, err := a.Create(ctx, "x", "1.21.1", "fabric", []string{"P1"}, nop); err == nil || !strings.Contains(err.Error(), "閉じて") {
		t.Fatal(err)
	}
}

func TestDiagnose(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	in := must[*core.Instance](t)(a.Create(ctx, "x", "1.21.1", "fabric", []string{"P1", "P2"}, nop))
	for _, c := range []struct{ log, want string }{
		{"\t - Mod 'Iris Shaders' (iris) 1.0.0 requires any version of fabric-api, which is missing!", "前提MOD「fabric-api」が足りません"},
		{"\t - Mod 'Iris Shaders' (iris) 1.0.0 requires version 0.6.0 or later of mod 'Sodium' (sodium), but only the wrong version is present: 0.5.0!", "「Sodium」のバージョンが「Iris Shaders」に合っていません"},
		{"\tMod ID: 'jei', Requested by: 'foo', Expected range: '[15,)', Actual version: '[MISSING]'", "前提MOD「jei」が足りません"},
		{"java.lang.UnsupportedClassVersionError: X has been compiled by a more recent version of the Java Runtime (class file version 65.0)", "Javaのバージョンが古いです"},
		{"java.lang.OutOfMemoryError: Java heap space", "メモリが足りなくなりました"},
		{"# C  [nvoglv64.dll+0x123]", "グラフィックドライバーで止まっています"},
		{"Mixin apply failed sodium.mixins.json:Foo from mod sodium -> net.minecraft.X: InvalidInjectionException", "「Sodium」がゲームの書き換えに失敗しています"},
		{"---- Minecraft Crash Report ----\njava.lang.NullPointerException\n\tat com.example.iris.Main.run(Main.java:1)\n\tat net.minecraft.Foo.bar(Foo.java:2)\nA detailed walkthrough of the error", "「Iris Shaders」が原因の可能性があります"},
	} {
		f := must[[]core.Finding](t)(a.Diagnose(in.ID, c.log))
		if len(f) == 0 || f[0].Title != c.want {
			t.Errorf("%q → %+v", c.want, f)
		}
	}
	if f := must[[]core.Finding](t)(a.Diagnose(in.ID, "[main/INFO]: Loading 4 mods\n[Render thread/INFO]: Stopping!")); len(f) != 0 {
		t.Errorf("正常なログで警告: %+v", f)
	}
}

func TestNeoForgeInstaller(t *testing.T) {
	if _, err := exec.LookPath("javac"); err != nil {
		t.Skip("javacなし")
	}
	d := t.TempDir()
	if b, err := exec.Command("javac", "-d", d, "../../testdata/installer/Main.java").CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	cls, _ := os.ReadFile(filepath.Join(d, "Main.class"))
	defer fake.Start(fake.Jar(map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nMain-Class: Main\n", "Main.class": string(cls)})).Close()
	a := setup(t)
	defer func() {
		if t.Failed() {
			b, _ := os.ReadFile(filepath.Join(a.Data, "installer.log"))
			t.Log(string(b))
		}
	}()
	in := must[*core.Instance](t)(a.Create(ctx, "工業", "1.21.1", "neoforge", []string{"P3"}, nop))
	if in.VersionID != "neoforge-21.1.200" || len(in.Mods) != 2 {
		t.Fatalf("%+v", in)
	}
	if f := must[[]core.Finding](t)(a.Check(in.ID)); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestShaders(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	h, _, err := core.Search(ctx, "", "1.21.1", "forge", "shader:realistic", 0)
	if err != nil || len(h) != 1 || h[0].Kind != "shader" {
		t.Fatal(h, err)
	}
	if h, _, _ := core.Search(ctx, "", "", "", "technology", 0); len(h) != 1 || h[0].Title != "Create" {
		t.Fatal(h)
	}
	if _, _, err := core.Search(ctx, "", "", "", `x"]`, 0); err == nil {
		t.Fatal("変な系統を通した")
	}
	c := must[[]core.Combo](t)(core.Matrix(ctx, []string{"P8"}))
	for _, x := range c {
		if x.Loader == "forge" && x.MC != "1.20.1" || x.Loader == "neoforge" && x.MC == "1.20.1" {
			t.Fatalf("影を動かすMODがない組み合わせ: %+v", x)
		}
	}
	in := must[*core.Instance](t)(a.Create(ctx, "影", "1.21.1", "fabric", []string{"P1", "P8"}, nop))
	if len(in.Mods) != 2 || len(in.Shaders) != 1 {
		t.Fatalf("%+v %+v", in.Mods, in.Shaders)
	}
	for _, m := range in.Mods {
		if m.Title == "Sodium" && !strings.HasPrefix(m.Number, "0.9.0") {
			t.Fatal("Irisが指定するSodiumの版になっていない", m.Number)
		}
	}
	in = must[*core.Instance](t)(a.Load(in.ID))
	g, _ := a.GameDir(in.ID)
	conf := filepath.Join(g, "config", "iris.properties")
	b, _ := os.ReadFile(conf)
	if !in.Shaders[0].Enabled || !strings.Contains(string(b), `nice-light \u00E9 1.21.1.zip`) || !strings.Contains(string(b), "enableShaders=true") {
		t.Fatalf("%s %+v", b, in.Shaders)
	}
	if f := must[[]core.Finding](t)(a.Check(in.ID)); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
	// ほかの設定を残して切り替える
	os.WriteFile(conf, append([]byte("maxShadowRenderDistance=16\r\n"), b...), 0o644)
	in = must[*core.Instance](t)(a.UseShader(in.ID, ""))
	b, _ = os.ReadFile(conf)
	if in.Shaders[0].Enabled || !strings.Contains(string(b), "maxShadowRenderDistance=16") || strings.Count(string(b), "enableShaders") != 1 {
		t.Fatalf("%s", b)
	}
	if _, err := a.UseShader(in.ID, "../x.zip"); err == nil {
		t.Fatal("ない影パックを選べた")
	}
	in = must[*core.Instance](t)(a.Add(ctx, in.ID, []string{"P9"}, nop))
	in = must[*core.Instance](t)(a.Load(in.ID))
	if len(in.Shaders) != 2 || !in.Shaders[1].Enabled || len(in.Mods) != 2 {
		t.Fatalf("%+v", in.Shaders)
	}
	pack, _, left, err := a.Export(in.ID, false)
	if err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	in2 := must[*core.Instance](t)(a.Import(ctx, pack, nop))
	in2 = must[*core.Instance](t)(a.Load(in2.ID))
	if len(in2.Shaders) != 2 || in2.Shaders[0].Title != "Nice Light Shaders" || !in2.Shaders[0].Enabled {
		t.Fatalf("%+v", in2.Shaders)
	}
	in = must[*core.Instance](t)(a.RemoveShader(in.ID, in.Shaders[1].File))
	if len(in.Shaders) != 1 {
		t.Fatal("外せない")
	}
}

func TestShaderFromOutsideAndSwap(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	in := must[*core.Instance](t)(a.Create(ctx, "x", "1.21.1", "fabric", []string{"P1"}, nop))
	s := must[[]*core.Staged](t)(core.Stage(ctx, "BSL_v8.zip", fake.ShaderZip, ""))[0]
	if !s.Shader || s.MC != "" {
		t.Fatalf("%+v", s)
	}
	must[[]string](t)(a.AddStaged(ctx, in.ID, s.Key, false))
	f := must[[]core.Finding](t)(a.Check(in.ID))
	if len(f) != 1 || f[0].Find != "iris" {
		t.Fatalf("%+v", f)
	}
	// 最新のSodiumが入った構成にIrisを足すと、指定の版に入れ替わる
	p := must[*core.Plan](t)(a.PlanAdd(ctx, in.ID, []string{"P2"}))
	if len(p.Items) != 2 || !p.Items[1].Replaces {
		t.Fatalf("%+v", p.Items)
	}
	in = must[*core.Instance](t)(a.Add(ctx, in.ID, []string{"P2"}, nop))
	in = must[*core.Instance](t)(a.Load(in.ID))
	if len(in.Mods) != 2 || len(must[[]core.Finding](t)(a.Check(in.ID))) != 0 {
		t.Fatalf("%+v", in.Mods)
	}
	p = must[*core.Plan](t)(core.MakePlan(ctx, "1.21.1", "neoforge", []string{s.Key}, nil))
	if len(p.Items) != 3 || p.Items[1].Title != "Iris Shaders" {
		t.Fatalf("%+v", p.Items)
	}
}

func TestGitHub(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	h, _, err := core.GitHubSearch(ctx, "farview", 0)
	if err != nil || len(h) != 2 || h[0].ID != "gh:someone/farview" || h[0].Young || !h[1].Young {
		t.Fatalf("%+v %v", h, err)
	}
	if h, _, _ := core.GitHubSearch(ctx, "https://github.com/someone/wallhack/releases", 0); len(h) != 1 || !h[0].Cheat {
		t.Fatalf("%+v", h)
	}
	far, plain := "gh:someone/farview", "gh:someone/plain"
	c := must[[]core.Combo](t)(core.Matrix(ctx, []string{"P1", far, plain}))
	if c[0].MC != "1.21.1" || c[0].Loader != "fabric" || len(c[0].OK) != 3 {
		t.Fatalf("%+v", c[0])
	}
	for _, x := range c {
		if x.MC == "26.2" && x.Loader == "fabric" && len(x.Beta) != 1 {
			t.Fatalf("テスト版の印がない %+v", x)
		}
	}
	// 名前は1.21.1でも中身が違う新しい版は飛ばし、合う版を選ぶ。前提のFabric APIも入る
	in := must[*core.Instance](t)(a.Create(ctx, "gh", "1.21.1", "fabric", []string{far, plain}, nop))
	names := ""
	for _, m := range in.Mods {
		names += m.File + " "
	}
	if len(in.Mods) != 3 || !strings.Contains(names, "farview-fabric-1.21.1-2.1.jar") || in.Mods[len(in.Mods)-1].Repo == "" {
		t.Fatalf("%s %+v", names, in.Mods)
	}
	if f := must[[]core.Finding](t)(a.Check(in.ID)); len(f) != 0 {
		t.Fatalf("%+v", f)
	}
	if _, _, left, err := a.Export(in.ID, false); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	// 後から足す・二重に足そうとする
	in = must[*core.Instance](t)(a.Add(ctx, in.ID, []string{"gh:someone/wallhack"}, nop))
	if len(in.Mods) != 4 {
		t.Fatalf("%+v", in.Mods)
	}
	if p := must[*core.Plan](t)(a.PlanAdd(ctx, in.ID, []string{far})); len(p.Problems) != 1 {
		t.Fatalf("%+v", p.Problems)
	}
	if p := must[*core.Plan](t)(core.MakePlan(ctx, "1.20.1", "forge", []string{far}, nil)); len(p.Missing) != 1 || p.Missing[0] != "farview" {
		t.Fatalf("%+v", p)
	}
	for _, id := range []string{"gh:someone/nofiles", "gh:../x", "gh:a/b?c"} {
		if _, err := core.Versions(ctx, id); err == nil {
			t.Error(id)
		}
	}
}

func TestZips(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	mod := func(id, mc string) string {
		return string(fake.Jar(map[string]string{"fabric.mod.json": `{"id":"` + id + `","name":"` + id + ` mod","version":"1","depends":{"minecraft":"` + mc + `"}}`}))
	}
	kind := func(m map[string]string) *core.PackInfo { return must[*core.PackInfo](t)(core.ReadPack(fake.Jar(m))) }

	// MODの詰め合わせ（1つは壊れている、影パックと中のzipも入っている）
	mods := map[string]string{"友だちの/mods/a.jar": mod("a", "~1.21.1"), "友だちの\\mods\\b.jar": mod("b", ">=1.21"), "友だちの/mods/bad.jar": "x", "友だちの/shaderpacks/s.zip": string(fake.ShaderZip),
		"more.zip": string(fake.Jar(map[string]string{"c.jar": mod("c", "1.21.1")})), "友だちの/config/x.toml": "x"}
	if k := kind(mods); k.Type != "mods" {
		t.Fatal(k.Type)
	}
	st, skip, err := core.StageAll(ctx, "m.zip", fake.Jar(mods), "")
	if err != nil || len(st) != 4 || len(skip) != 1 || skip[0] != "bad.jar" {
		t.Fatalf("%d %v %v", len(st), skip, err)
	}

	// CurseForgeのパック。フォルダーごと圧縮されていても読める
	cf := map[string]string{
		"P/manifest.json":          `{"minecraft":{"version":"1.21.1","modLoaders":[{"id":"fabric-0.20.1","primary":true}]},"manifestType":"minecraftModpack","name":"大冒険","files":[{"projectID":1,"fileID":2,"required":true},{"projectID":3,"fileID":4,"required":true},{"projectID":5,"fileID":6,"required":true}],"overrides":"overrides"}`,
		"P/modlist.html":           `<ul><li><a href="https://www.curseforge.com/minecraft/mc-mods/jei">Just Enough Items (JEI) (by mezz)</a></li><li><a href="https://www.curseforge.com/minecraft/mc-mods/only-cf">Only &amp; CF (by x (y))</a></li><li><a href="https://www.curseforge.com/minecraft/mc-mods/sodium">Fake Name (by z)</a></li></ul>`,
		"P/overrides/config/a.txt": "cfg", "P/overrides/mods/own.jar": mod("own", "1.21.1"), "P/overrides/logs/latest.log": "secret",
	}
	b := fake.Jar(cf)
	k := must[*core.PackInfo](t)(core.ReadPack(b))
	if k.Type != "curse" || k.Name != "大冒険" || k.Loader != "fabric" || len(k.Todo) != 3 || k.Todo[1].Name != "Only & CF" || len(k.Unknown) != 1 {
		t.Fatalf("%+v", k)
	}
	in := must[*core.Instance](t)(a.Import(ctx, b, nop))
	in = must[*core.Instance](t)(a.Load(in.ID))
	g, _ := a.GameDir(in.ID)
	if x, _ := os.ReadFile(filepath.Join(g, "config", "a.txt")); string(x) != "cfg" || len(in.Mods) != 1 || in.Mods[0].Title != "own mod" || len(in.Todo) != 3 {
		t.Fatalf("%+v", in)
	}
	if _, err := os.Stat(filepath.Join(g, "logs")); err == nil {
		t.Fatal("ログを写した")
	}
	m := must[[]core.Match](t)(a.MatchTodo(ctx, in.ID))
	if len(m) != 1 || m[0].ID != "P4" { // 名前の違うSodiumは一致させない
		t.Fatalf("%+v", m)
	}
	must[*core.Instance](t)(a.Add(ctx, in.ID, []string{m[0].ID}, nop))
	s := must[[]*core.Staged](t)(core.Stage(ctx, "o.jar", fake.Jar(map[string]string{"fabric.mod.json": `{"id":"o","name":"Only & CF","version":"1"}`}), ""))
	must[[]string](t)(a.AddStaged(ctx, in.ID, s[0].Key, false))
	in = must[*core.Instance](t)(a.Load(in.ID))
	if len(in.Todo) != 1 || in.Todo[0].Name != "Fake Name" {
		t.Fatalf("%+v", in.Todo)
	}

	// ほかのランチャーの書き出し
	pr := map[string]string{"mmc-pack.json": `{"components":[{"uid":"net.minecraft","version":"1.21.1"},{"uid":"net.fabricmc.fabric-loader","version":"0.20.1"}]}`, "instance.cfg": "[General]\nname=Prismの構成\r\n", ".minecraft/mods/a.jar": mod("a", "1.21.1"), ".minecraft/saves/w/level.dat": "w"}
	in = must[*core.Instance](t)(a.Import(ctx, fake.Jar(pr), nop))
	g, _ = a.GameDir(in.ID)
	if x, _ := os.ReadFile(filepath.Join(g, "saves", "w", "level.dat")); in.Name != "Prismの構成" || string(x) != "w" || len(in.Mods) != 1 {
		t.Fatalf("%+v", in)
	}
	ap := kind(map[string]string{"minecraftinstance.json": `{"name":"App","gameVersion":"1.21.1","baseModLoader":{"name":"fabric-0.20.1-1.21.1","minecraftVersion":"1.21.1"}}`, "mods/a.jar": mod("a", "1")})
	if ap.Type != "folder" || ap.Loader != "fabric" || ap.Count != 1 {
		t.Fatalf("%+v", ap)
	}
	// mrpackをzipに入れたもの、関係のないmanifest.json
	pack, _, _, _ := a.Export(in.ID, false)
	if k := kind(map[string]string{"f/x.mrpack": string(pack)}); k.Type != "mrpack" {
		t.Fatal(k.Type)
	}
	if k := kind(map[string]string{"manifest.json": `{"name":"web"}`, "a.jar": "x"}); k.Type != "mods" {
		t.Fatal(k.Type)
	}
	bad := cf
	bad["P/overrides/../../evil.txt"] = "x"
	n := len(a.List())
	if _, err := a.Import(ctx, fake.Jar(bad), nop); err == nil || len(a.List()) != n {
		t.Fatal("外に書くZIPを通した")
	}
	enc := fake.Jar(map[string]string{"a.jar": "x"})
	i := bytes.Index(enc, []byte("PK\x01\x02"))
	enc[i+8] |= 1
	if _, err := core.ReadPack(enc); err == nil || !strings.Contains(err.Error(), "パスワード") {
		t.Fatal(err)
	}
}

// 名前を変える前の構成が、場所も登録もそのままで使えることを確かめます。
func TestOldNameKeepsWorking(t *testing.T) {
	defer fake.Start(nil).Close()
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	if a := core.NewApp(); filepath.Base(a.Data) != "ModPita" {
		t.Fatal(a.Data)
	}
	old := filepath.Join(base, "ModSoroe")
	os.MkdirAll(filepath.Join(old, "instances", "abcdef123456", "game", "mods"), 0o755)
	os.WriteFile(filepath.Join(old, "instances", "abcdef123456", "modsoroe.json"), []byte(`{"name":"前の構成","mc":"1.21.1","loader":"fabric","loaderVersion":"0.20.1","versionId":"v","memory":4}`), 0o644)
	os.MkdirAll(filepath.Join(base, ".minecraft"), 0o755)
	lp := filepath.Join(base, ".minecraft", "launcher_profiles.json")
	os.WriteFile(lp, []byte(`{"profiles":{"modsoroe-abcdef123456":{"name":"前の構成"}}}`), 0o644)
	os.MkdirAll(filepath.Join(base, "x"), 0o755)
	a := core.NewApp()
	if a.Data != old || len(a.List()) != 1 || a.List()[0].Name != "前の構成" {
		t.Fatalf("%s %+v", a.Data, a.List())
	}
	must[*core.Instance](t)(a.Settings("abcdef123456", "変えた", 6))
	b, _ := os.ReadFile(lp)
	if strings.Count(string(b), "abcdef123456\": {") != 1 || !strings.Contains(string(b), "変えた") {
		t.Fatalf("%s", b)
	}
	must[string](t)(a.Trash("abcdef123456"))
	if b, _ := os.ReadFile(lp); strings.Contains(string(b), "modsoroe-") {
		t.Fatalf("%s", b)
	}
}

func TestReportAndUpdate(t *testing.T) {
	defer fake.Start(nil).Close()
	a := setup(t)
	in := must[*core.Instance](t)(a.Create(ctx, "本名の構成", "1.21.1", "fabric", []string{"P1"}, nop))
	r := must[string](t)(a.Report(in.ID))
	if !strings.Contains(r, "sodium-fabric-1.21.1.jar") || strings.Contains(r, "本名") || strings.Contains(r, a.Data) || strings.Contains(r, in.ID) {
		t.Fatal(r)
	}
	if u := must[*core.Update](t)(core.CheckUpdate(ctx, "someone/updated")); u.Version != "99.10.0" || u.URL != "https://github.com/someone/updated/releases" {
		t.Fatalf("%+v", u)
	}
	if u := must[*core.Update](t)(core.CheckUpdate(ctx, "someone/plainold")); u.Version != "" {
		t.Fatalf("%+v", u)
	}
	if _, err := core.CheckUpdate(ctx, ""); err == nil {
		t.Fatal("公開ページがないのに確認した")
	}
}

// どの名前の時期に作った構成でも、その場所のまま開けることを確かめます。
func TestDataFolderChoice(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	for _, c := range []struct{ add, want string }{{"", "ModPita"}, {"ModPita/window", "ModPita"}, {"ModSoroe/instances", "ModSoroe"}, {"ModMatch/instances", "ModMatch"}, {"ModPita/instances", "ModPita"}} {
		os.MkdirAll(filepath.Join(base, filepath.FromSlash(c.add)), 0o755)
		if got := filepath.Base(core.NewApp().Data); got != c.want {
			t.Errorf("%s を作ったあと: %s", c.add, got)
		}
	}
}

func TestSelfUpdateRefusesBadFiles(t *testing.T) {
	sv := fake.Start(nil)
	defer sv.Close()
	exe := filepath.Join(t.TempDir(), "ModPita.exe")
	os.WriteFile(exe, []byte("前の版"), 0o755)
	never := func() error { t.Error("確かめられないものを起動した"); return nil }
	for _, repo := range []string{"someone/updated", "someone/plainold", "", "someone/tampered", "someone/nosum"} {
		if _, err := core.SelfUpdate(ctx, repo, exe, never, nop); err == nil {
			t.Error("止まらなかった", repo)
		}
		if b, _ := os.ReadFile(exe); string(b) != "前の版" {
			t.Fatal("前の版が変わった", repo)
		}
	}
	if _, err := core.SelfUpdate(ctx, "ModPita/ModPita", filepath.Join(os.TempDir(), "Temp1_ModPita-windows.zip", "ModPita.exe"), never, nop); err == nil || !strings.Contains(err.Error(), "展開") {
		t.Error(err)
	}
}
