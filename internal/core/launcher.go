package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// App は保存場所をまとめたものです。
type App struct {
	Data string // 構成の保存先
	MC   string // .minecraft
	// Running は公式ランチャーが起動中かを返します（テストで差し替え）。
	Running func() bool
}

func NewApp() *App {
	base, _ := os.UserConfigDir() // Windowsでは %APPDATA%
	data := filepath.Join(base, "ModPita")
	// 名前を変える前の構成があれば、場所を動かさずにそのまま使います。
	for _, d := range dataDirs {
		if _, err := os.Stat(filepath.Join(base, d, "instances")); err == nil {
			data = filepath.Join(base, d)
			break
		}
	}
	return &App{Data: data, MC: filepath.Join(base, ".minecraft"), Running: launcherRunning}
}

// 保存フォルダーの名前。2つ目以降は、公開前に使っていた名前です。
var dataDirs = []string{"ModPita", "ModMatch", "ModSoroe"}

// tag は、保存ファイルやランチャーの登録に付ける印です。以前の構成では以前の印を使い続けます。
func (a *App) tag() string {
	if b := filepath.Base(a.Data); slices.Contains(dataDirs, b) {
		return strings.ToLower(b)
	}
	return "modpita"
}

func launcherRunning() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	c := exec.Command("tasklist", "/FO", "CSV", "/NH")
	hide(c)
	b, _ := c.Output()
	s := strings.ToLower(string(b))
	return strings.Contains(s, `"minecraftlauncher.exe"`) || strings.Contains(s, `"minecraft.exe"`)
}

var profileFiles = []string{"launcher_profiles.json", "launcher_profiles_microsoft_store.json"}

// Ready は導入を始められる状態かを調べます。
func (a *App) Ready() error {
	found := false
	for _, f := range profileFiles {
		if _, err := os.Stat(filepath.Join(a.MC, f)); err == nil {
			found = true
		}
	}
	if !found {
		return errors.New("公式ランチャーの設定が見つかりません。公式ランチャーでJava版を一度起動してから、もう一度試してください")
	}
	if a.Running() {
		return errors.New("公式ランチャーが開いています。開いたままだと設定が上書きされるため、ランチャーを閉じてから、もう一度押してください")
	}
	return nil
}

// editProfiles はランチャーの設定を、知らない項目を残したまま書き換えます。
func (a *App) editProfiles(fn func(p map[string]json.RawMessage) error) error {
	n := 0
	for _, f := range profileFiles {
		path := filepath.Join(a.MC, f)
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		var root, ps map[string]json.RawMessage
		if json.Unmarshal(b, &root) != nil || root == nil {
			return fmt.Errorf("ランチャーの設定（%s）を読み取れないため、変更せずに中止しました", f)
		}
		if raw, ok := root["profiles"]; ok && json.Unmarshal(raw, &ps) != nil {
			return fmt.Errorf("ランチャーの設定（%s）を読み取れないため、変更せずに中止しました", f)
		}
		if ps == nil {
			ps = map[string]json.RawMessage{}
		}
		if err := fn(ps); err != nil {
			return err
		}
		root["profiles"], _ = json.Marshal(ps)
		out, _ := json.MarshalIndent(root, "", "  ")
		// 最初の1回だけ、元の設定を控えておきます。
		bak := path + "." + a.tag() + "-backup"
		if _, err := os.Stat(bak); os.IsNotExist(err) {
			if err := writeAtomic(bak, b); err != nil {
				return err
			}
		}
		if err := writeAtomic(path, out); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return errors.New("公式ランチャーの設定が見つかりません")
	}
	return nil
}

func (a *App) saveProfile(in *Instance) error {
	return a.editProfiles(func(ps map[string]json.RawMessage) error {
		key := a.tag() + "-" + in.ID
		p := map[string]any{}
		if old, ok := ps[key]; ok {
			json.Unmarshal(old, &p)
		}
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		if p["created"] == nil {
			p["created"] = now
			p["icon"] = "Crafting_Table"
		}
		p["name"], p["type"], p["lastUsed"] = in.Name, "custom", now
		p["lastVersionId"], p["gameDir"] = in.VersionID, a.gameDir(in.ID)
		p["javaArgs"] = fmt.Sprintf("-Xmx%dG", in.Memory)
		b, err := json.Marshal(p)
		ps[key] = b
		return err
	})
}

// OpenLauncher は公式ランチャーを開きます。起動とログインは公式ランチャーに任せます。
func (a *App) OpenLauncher() error {
	if runtime.GOOS != "windows" {
		return errors.New("この機能はWindowsで使えます")
	}
	for _, p := range []string{`C:\Program Files (x86)\Minecraft Launcher\MinecraftLauncher.exe`, `C:\Program Files\Minecraft Launcher\MinecraftLauncher.exe`} {
		if _, err := os.Stat(p); err == nil {
			return exec.Command(p).Start()
		}
	}
	return exec.Command("explorer.exe", `shell:AppsFolder\Microsoft.4297127D64EC6_8wekyb3d8bbwe!Minecraft`).Start()
}

// OpenURL は配布サイトを、ふだんのブラウザーで開きます。
var OpenURL = func(u string) error {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" {
		return errors.New("開けるのは http または https のURLだけです")
	}
	return openURL(p.String())
}

func OpenFolder(p string) error {
	if runtime.GOOS != "windows" {
		return errors.New("この機能はWindowsで使えます")
	}
	return exec.Command("explorer.exe", p).Start()
}

// ---- MODローダーの導入 ----

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

func versionNums(s string) []int {
	n, _, _ := parseV(s)
	return n
}

// LatestLoader は、そのゲームバージョン向けのおすすめローダー版を返します。
func LatestLoader(ctx context.Context, mc, loader string) (string, error) {
	none := fmt.Errorf("%s は %s にまだ対応していません", LoaderName(loader), mc)
	switch loader {
	case "fabric", "quilt":
		var ls []struct {
			Loader struct {
				Version string `json:"version"`
				Stable  *bool  `json:"stable"`
			} `json:"loader"`
		}
		base := FabricMeta
		if loader == "quilt" {
			base = QuiltMeta
		}
		if err := getJSON(ctx, base+"/versions/loader/"+mc, &ls); err != nil {
			if isNotFound(err) {
				return "", none
			}
			return "", err
		}
		for _, l := range ls {
			if (l.Loader.Stable != nil && *l.Loader.Stable) || (l.Loader.Stable == nil && !strings.Contains(l.Loader.Version, "-")) {
				return l.Loader.Version, nil
			}
		}
		if len(ls) > 0 {
			return ls[0].Loader.Version, nil
		}
		return "", none
	case "neoforge":
		var r struct {
			Versions []string `json:"versions"`
		}
		if err := getJSON(ctx, NeoList, &r); err != nil {
			return "", err
		}
		if v := pickNeo(r.Versions, mc); v != "" {
			return v, nil
		}
		return "", none
	case "forge":
		var r struct {
			Promos map[string]string `json:"promos"`
		}
		if err := getJSON(ctx, ForgePromos, &r); err != nil {
			return "", err
		}
		for _, k := range []string{"-recommended", "-latest"} {
			if v := r.Promos[mc+k]; v != "" {
				return v, nil
			}
		}
		return "", none
	}
	return "", errors.New("知らないローダーです")
}

// NeoForgeの番号は、1.21.1 → 21.1.x、26.1.2 → 26.1.2.x、26.2 → 26.2.0.x の形です。
func pickNeo(vs []string, mc string) string {
	n := versionNums(mc)
	if len(n) < 2 {
		return ""
	}
	prefix := fmt.Sprintf("%d.%d.%d.", n[0], at(n, 1), at(n, 2))
	if n[0] == 1 {
		prefix = fmt.Sprintf("%d.%d.", n[1], at(n, 2))
	}
	var rel, beta []string
	for _, v := range vs {
		rest, ok := strings.CutPrefix(v, prefix)
		if !ok {
			continue
		}
		if _, err := strconv.Atoi(rest); err == nil {
			rel = append(rel, v)
		} else if b, ok := strings.CutSuffix(rest, "-beta"); ok {
			if _, err := strconv.Atoi(b); err == nil {
				beta = append(beta, v)
			}
		}
	}
	for _, l := range [][]string{rel, beta} {
		if len(l) > 0 {
			sort.SliceStable(l, func(i, j int) bool { return cmpV(versionNums(l[i]), false, versionNums(l[j]), false) < 0 })
			return l[len(l)-1]
		}
	}
	return ""
}

// InstallLoader はローダーを入れ、ランチャーで使うバージョンIDを返します。
func (a *App) InstallLoader(ctx context.Context, mc, loader, lv string, say func(string)) (string, error) {
	if !idRe.MatchString(mc) || !idRe.MatchString(lv) {
		return "", errors.New("バージョンの指定が正しくありません")
	}
	switch loader {
	case "fabric", "quilt":
		base := FabricMeta
		if loader == "quilt" {
			base = QuiltMeta
		}
		var raw json.RawMessage
		if err := getJSON(ctx, fmt.Sprintf("%s/versions/loader/%s/%s/profile/json", base, mc, lv), &raw); err != nil {
			return "", err
		}
		var p struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &p) != nil || !idRe.MatchString(p.ID) {
			return "", errors.New("ローダーの情報を読み取れませんでした")
		}
		return p.ID, writeAtomic(a.versionJSON(p.ID), raw)
	case "neoforge":
		return a.runInstaller(ctx, mc, lv, "neoforge-"+lv, fmt.Sprintf("%s/%s/neoforge-%s-installer.jar", NeoMaven, lv, lv), "NeoForge", say)
	case "forge":
		full := mc + "-" + lv
		return a.runInstaller(ctx, mc, lv, mc+"-forge-"+lv, fmt.Sprintf("%s/%s/forge-%s-installer.jar", ForgeMaven, full, full), "Forge", say)
	}
	return "", errors.New("知らないローダーです")
}

func (a *App) versionJSON(id string) string {
	return filepath.Join(a.MC, "versions", id, id+".json")
}

// installed は導入済みのローダーを探します。古いForgeはフォルダー名の付け方が違うため、番号で見分けます。
func (a *App) installed(id, mc, lv, name string) string {
	if _, err := os.Stat(a.versionJSON(id)); err == nil {
		return id
	}
	if name != "Forge" {
		return ""
	}
	es, _ := os.ReadDir(filepath.Join(a.MC, "versions"))
	for _, e := range es {
		n := e.Name()
		if strings.HasPrefix(n, mc+"-") && strings.Contains(strings.ToLower(n), "forge") && strings.Contains(n, lv) {
			if _, err := os.Stat(a.versionJSON(n)); err == nil {
				return n
			}
		}
	}
	return ""
}

func (a *App) runInstaller(ctx context.Context, mc, lv, id, u, name string, say func(string)) (string, error) {
	if v := a.installed(id, mc, lv, name); v != "" {
		return v, nil
	}
	n := versionNums(mc)
	java := findJava(a.MC, n[0] == 1 && at(n, 1) < 13)
	if java == "" {
		return "", fmt.Errorf("%s の導入に使うJavaが見つかりません。公式ランチャーで普通のマイクラを一度起動すると用意されます。起動したあと、ランチャーを閉じてもう一度試してください", name)
	}
	res, err := get(ctx, u+".sha1")
	if isNotFound(err) && name == "Forge" { // 1.7.10 や 1.8.9 は、番号の後ろにもう一度バージョンが付きます
		full := mc + "-" + lv
		u = fmt.Sprintf("%s/%s-%s/forge-%s-%s-installer.jar", ForgeMaven, full, mc, full, mc)
		res, err = get(ctx, u+".sha1")
	}
	if err != nil {
		return "", err
	}
	sum, _ := io.ReadAll(io.LimitReader(res.Body, 200))
	res.Body.Close()
	f := strings.Fields(string(sum))
	if len(f) == 0 {
		return "", errors.New("導入ファイルの照合情報を取得できませんでした")
	}
	dir, err := os.MkdirTemp("", "modpita-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	jar := filepath.Join(dir, "installer.jar")
	if err := Download(ctx, u, jar, map[string]string{"sha1": f[0]}); err != nil {
		return "", err
	}
	say(name + " を導入中。数分かかることがあります")
	run := func(d time.Duration, args ...string) {
		c, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		cmd := exec.CommandContext(c, java, append([]string{"-jar", jar}, args...)...)
		cmd.Dir = dir
		hide(cmd)
		out, _ := cmd.CombinedOutput()
		writeAtomic(filepath.Join(a.Data, "installer.log"), out)
	}
	run(10*time.Minute, "--installClient", a.MC)
	if v := a.installed(id, mc, lv, name); v != "" {
		return v, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// 自動導入に対応していない版は、公式の導入画面を開いて押してもらいます。
	say(name + " の導入画面を開きました。「Install client」を選んで「OK」（または Proceed）を押してください")
	run(30 * time.Minute)
	if v := a.installed(id, mc, lv, name); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%s の導入が完了しませんでした。もう一度試すか、別の組み合わせを選んでください", name)
}

// findJava は公式ランチャーが用意したJavaを優先して、新しいものから探します。
// 古いForgeの導入ファイルは新しいJavaで動かないため、old のときはJava 8を選びます。
func findJava(mc string, old bool) string {
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	roots := []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Packages", "Microsoft.4297127D64EC6_8wekyb3d8bbwe", "LocalCache", "Local", "runtime"),
		`C:\Program Files (x86)\Minecraft Launcher\runtime`,
		filepath.Join(mc, "runtime"),
	}
	type cand struct {
		path  string
		major int
	}
	var cs []cand
	for _, r := range roots {
		m, _ := filepath.Glob(filepath.Join(r, "*", "*", "*", "bin", exe))
		for _, p := range m {
			b, _ := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(p)), "release"))
			cs = append(cs, cand{p, javaMajor(string(b))})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].major > cs[j].major })
	if old {
		for _, c := range cs {
			if c.major == 8 {
				return c.path
			}
		}
	}
	if len(cs) > 0 {
		return cs[0].path
	}
	if h := os.Getenv("JAVA_HOME"); h != "" {
		p := filepath.Join(h, "bin", exe)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	p, _ := exec.LookPath("java")
	return p
}

var javaRe = regexp.MustCompile(`JAVA_VERSION="(\d+)(?:\.(\d+))?`)

func javaMajor(s string) int {
	m := javaRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if n == 1 {
		n, _ = strconv.Atoi(m[2])
	}
	return n
}
