package core

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Finding struct {
	Level string   `json:"level"` // stop=起動できない warn=注意
	Title string   `json:"title"`
	Fix   string   `json:"fix"`
	Files []string `json:"files"` // 関係するMODのファイル名
	Find  string   `json:"find"`  // 検索して入れると直る前提MOD
}

func (a *App) jar(in *Instance, m Mod) *JarInfo {
	b, err := os.ReadFile(a.modPath(in, m))
	if err != nil {
		return nil
	}
	j, err := ReadJar(b)
	if err != nil {
		return nil
	}
	return j
}

var builtin = map[string]bool{"minecraft": true, "java": true, "fabricloader": true, "fabric-loader": true, "quilt_loader": true, "forge": true, "neoforge": true, "mixinextras": true, "fml": true, "lowcodefml": true, "javafml": true}

// Check は起動する前に、MODの中身どうしを突き合わせます。
func (a *App) Check(id string) ([]Finding, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	out := []Finding{}
	type ent struct {
		m Mod
		j *JarInfo
	}
	var es []ent
	byID, have := map[string][]Mod{}, map[string]string{}
	for _, m := range in.Mods {
		if !m.Enabled {
			continue
		}
		j := a.jar(in, m)
		if j == nil {
			out = append(out, Finding{"stop", fmt.Sprintf("「%s」のファイルが壊れています", m.Title), "このMODを外して、もう一度入れ直してください。", []string{m.File}, ""})
			continue
		}
		es = append(es, ent{m, j})
		if j.ID != "" {
			byID[j.ID] = append(byID[j.ID], m)
		}
		for k, v := range j.Provides {
			have[k] = v
		}
	}
	if _, ok := have["fabric-api"]; ok {
		have["fabric"] = have["fabric-api"]
	}
	needs := map[string][]Mod{}
	if len(in.Shaders) > 0 && have["iris"] == "" && have["oculus"] == "" && have["optifine"] == "" {
		if _, ok := have["optifine"]; !ok {
			out = append(out, Finding{"warn", "影パックを動かすMODがありません", "影パックだけでは見た目は変わりません。" + map[string]string{"iris": "Iris Shaders", "oculus": "Oculus"}[engineSlug(in.Loader)] + " を入れてください。", []string{}, engineSlug(in.Loader)})
		}
	}
	for _, e := range es {
		if len(e.j.Loaders) > 0 && !e.j.Runs(in.Loader) {
			out = append(out, Finding{"stop", fmt.Sprintf("「%s」は %s 用のMODです", e.m.Title, LoaderName(e.j.Loaders[0])), fmt.Sprintf("この構成は %s なので動きません。外すか、%s 版に入れ替えてください。", LoaderName(in.Loader), LoaderName(in.Loader)), []string{e.m.File}, ""})
			continue
		}
		if !e.j.FitsMC(in.MC, in.Loader) {
			out = append(out, Finding{"stop", fmt.Sprintf("「%s」は %s に対応していません", e.m.Title, in.MC), fmt.Sprintf("このファイルの対応バージョンは %s です。%s 対応の版に入れ替えてください。", strings.Join(e.j.MCRange[e.j.key(in.Loader)], " または "), in.MC), []string{e.m.File}, ""})
		}
		for _, n := range e.j.Needs[e.j.key(in.Loader)] {
			if _, ok := have[n.ID]; !ok && !builtin[n.ID] {
				needs[n.ID] = append(needs[n.ID], e.m)
			}
		}
		for _, br := range e.j.Breaks {
			if v, ok := have[br.ID]; ok && !builtin[br.ID] {
				if m, known := fabricMatch(v, br.Range); m && known {
					fs := []string{e.m.File}
					other := br.ID
					if o := byID[br.ID]; len(o) > 0 {
						other = o[0].Title
						fs = append(fs, o[0].File)
					}
					out = append(out, Finding{"stop", fmt.Sprintf("「%s」と「%s」は一緒に使えません", e.m.Title, other), "制作者が、この版の組み合わせは動かないと指定しています。どちらかをオフにしてください。", fs, ""})
				}
			}
		}
	}
	for id, ms := range needs {
		f := Finding{Level: "stop", Title: fmt.Sprintf("前提MOD「%s」が足りません", id), Find: searchName(id)}
		ts := []string{}
		for _, m := range ms {
			ts = append(ts, "「"+m.Title+"」")
			f.Files = append(f.Files, m.File)
		}
		f.Fix = strings.Join(ts, "") + "を動かすのに必要です。"
		out = append(out, f)
	}
	for id, ms := range byID {
		if len(ms) > 1 {
			f := Finding{Level: "stop", Title: fmt.Sprintf("同じMOD（%s）が%d個入っています", id, len(ms)), Fix: "1つだけ残して、ほかを外してください。"}
			for _, m := range ms {
				f.Files = append(f.Files, m.File)
			}
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func tail(p string, n int64) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > n {
		f.Seek(-n, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, n))
	return string(b)
}

// LogText は最新のログと、それより新しい（またはほぼ同時の）クラッシュレポートを読みます。
func (a *App) LogText(id string) (string, bool, error) {
	if _, err := a.Load(id); err != nil {
		return "", false, err
	}
	g := a.gameDir(id)
	logp := filepath.Join(g, "logs", "latest.log")
	text := tail(logp, 8<<20)
	var logTime int64
	if st, err := os.Stat(logp); err == nil {
		logTime = st.ModTime().Unix()
	}
	crashes, _ := filepath.Glob(filepath.Join(g, "crash-reports", "*.txt"))
	jvm, _ := filepath.Glob(filepath.Join(g, "hs_err_pid*.log"))
	newest, nt := "", int64(0)
	for _, c := range append(crashes, jvm...) {
		if st, err := os.Stat(c); err == nil && st.ModTime().Unix() > nt {
			newest, nt = c, st.ModTime().Unix()
		}
	}
	if newest != "" && nt >= logTime-120 {
		text += "\n" + tail(newest, 4<<20)
	}
	return text, text != "", nil
}

var (
	reFabMiss  = regexp.MustCompile(`(?m)Mod '([^'\n]+)' \(([^)\n]+)\) \S+ requires ([^\n]*?) of (?:mod )?'?([^',\n(]+?)'?(?: \(([^)\n]+)\))?, (which is missing|but only the wrong version is present)[^\n]*`)
	reFabBreak = regexp.MustCompile(`(?m)Mod '([^'\n]+)' \(([^)\n]+)\) \S+ (?:is incompatible with|breaks|conflicts with) ([^\n]*)`)
	reForgeDep = regexp.MustCompile(`Mod ID: '([^']+)', Requested by: '([^']+)', Expected range: '([^']+)', Actual version: '([^']+)'`)
	reClassVer = regexp.MustCompile(`class file version (\d+)`)
	reMixin    = regexp.MustCompile(`(?i)(?:mixin apply (?:for mod \S+ )?failed|mixin transformation of|critical injection failure|InvalidInjectionException)[^\n]*`)
	reFromMod  = regexp.MustCompile(`from mod ([a-z][a-z0-9_-]+)`)
	reFrame    = regexp.MustCompile(`(?m)^\s*at (?:[\w.@-]+/{1,2}(?:[\w.@-]*/)?)?([a-z_][\w$]*(?:\.[\w$]+)+)\.[\w$<>]+\(`)
	reNoClass  = regexp.MustCompile(`(?:NoClassDefFoundError|ClassNotFoundException|NoSuchMethodError|NoSuchFieldError|AbstractMethodError)[^\n]*`)
	reWrongMod = regexp.MustCompile(`(?i)(?:File |Mod file )?(\S+\.jar) (?:is not a valid mod file|is for (?:Minecraft )?(?:Fabric|Forge|Quilt|an older)[^\n]*)`)
	reGPU      = regexp.MustCompile(`(?i)(nvoglv64|atio6axx|atig6pxx|ig\w*icd64)\.dll`)
	reDup      = regexp.MustCompile(`(?i)DuplicateModsFoundException|Found a duplicate mod|duplicate mods? (?:were )?found|Found duplicate mods`)
)

// Diagnose はログを読み、原因と直し方を日本語で返します。
func (a *App) Diagnose(id, text string) ([]Finding, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	out, seen := []Finding{}, map[string]bool{}
	add := func(f Finding) {
		if !seen[f.Title] {
			seen[f.Title] = true
			if f.Files == nil {
				f.Files = []string{}
			}
			out = append(out, f)
		}
	}
	idFile, pkg := map[string]Mod{}, map[string]Mod{}
	for _, m := range in.Mods {
		if j := a.jar(in, m); j != nil {
			for k := range j.Provides {
				if _, ok := idFile[k]; !ok || k == j.ID {
					idFile[k] = m
				}
			}
			for p := range j.Packages {
				pkg[p] = m
			}
		}
	}
	files := func(ids ...string) []string {
		r := []string{}
		for _, i := range ids {
			if m, ok := idFile[i]; ok {
				r = append(r, m.File)
			}
		}
		return r
	}
	name := func(i string) string {
		if m, ok := idFile[i]; ok {
			return m.Title
		}
		return i
	}

	for _, m := range reFabMiss.FindAllStringSubmatch(text, -1) {
		dep := m[5]
		if dep == "" {
			dep = strings.TrimSpace(m[4])
		}
		if strings.Contains(m[6], "missing") {
			add(Finding{"stop", fmt.Sprintf("前提MOD「%s」が足りません", dep), fmt.Sprintf("「%s」を動かすのに必要です。", m[1]), files(m[2]), searchName(dep)})
		} else {
			add(Finding{"stop", fmt.Sprintf("「%s」のバージョンが「%s」に合っていません", name(dep), m[1]), fmt.Sprintf("「%s」は %s を求めています。「%s」を外して入れ直すか、「%s」をオフにしてください。", m[1], m[3], name(dep), m[1]), files(m[2], dep), ""})
		}
	}
	for _, m := range reFabBreak.FindAllStringSubmatch(text, -1) {
		add(Finding{"stop", fmt.Sprintf("「%s」が、ほかのMODと一緒に使えません", m[1]), "ログの指摘: " + clip(m[3], 160) + "。どちらかをオフにしてください。", files(m[2]), ""})
	}
	for _, m := range reForgeDep.FindAllStringSubmatch(text, -1) {
		if m[1] == "minecraft" {
			add(Finding{"stop", fmt.Sprintf("「%s」はこのゲームバージョンに対応していません", name(m[2])), "この構成のバージョンに対応した版へ入れ替えてください。", files(m[2]), ""})
		} else if strings.Contains(m[4], "MISSING") {
			add(Finding{"stop", fmt.Sprintf("前提MOD「%s」が足りません", m[1]), fmt.Sprintf("「%s」を動かすのに必要です。", name(m[2])), files(m[2]), searchName(m[1])})
		} else {
			add(Finding{"stop", fmt.Sprintf("「%s」のバージョンが「%s」に合っていません", name(m[1]), name(m[2])), fmt.Sprintf("必要な範囲は %s ですが、今は %s です。入れ直すか、片方をオフにしてください。", m[3], m[4]), files(m[1], m[2]), ""})
		}
	}
	for _, m := range reWrongMod.FindAllStringSubmatch(text, -1) {
		f := filepath.Base(m[1])
		add(Finding{"stop", fmt.Sprintf("「%s」はこのローダーでは使えません", f), fmt.Sprintf("%s 用の版に入れ替えるか、外してください。", LoaderName(in.Loader)), []string{f}, ""})
	}
	if reDup.MatchString(text) {
		add(Finding{Level: "stop", Title: "同じMODが2つ以上入っています", Fix: "MOD一覧で重複しているものを探し、1つだけ残してください。"})
	}
	if strings.Contains(text, "UnsupportedClassVersionError") {
		j := ""
		if m := reClassVer.FindStringSubmatch(text); m != nil {
			n, _ := strconv.Atoi(m[1])
			j = fmt.Sprintf("Java %d が必要です。", n-44)
		}
		add(Finding{Level: "stop", Title: "Javaのバージョンが古いです", Fix: j + "公式ランチャーの起動構成で「Javaの実行ファイル」を空にすると、合ったJavaが自動で使われます。"})
	}
	if strings.Contains(text, "OutOfMemoryError") {
		add(Finding{Level: "stop", Title: "メモリが足りなくなりました", Fix: fmt.Sprintf("今の割り当ては %dGB です。「設定」で2GBほど増やしてください。パソコンのメモリの半分までが目安です。", in.Memory)})
	}
	if strings.Contains(text, "zip END header not found") || strings.Contains(text, "ZipException") {
		add(Finding{Level: "stop", Title: "壊れたMODファイルがあります", Fix: "起動前チェックで「壊れています」と出たMODを、外して入れ直してください。"})
	}
	if reGPU.MatchString(text) || strings.Contains(text, "Pixel format not accelerated") || strings.Contains(text, "GLFW error 65542") {
		add(Finding{Level: "stop", Title: "グラフィックドライバーで止まっています", Fix: "NVIDIA・AMD・Intelの公式サイトからドライバーを更新してください。直らないときは、影MODや描画系のMODをオフにして試してください。"})
	}
	mixin := false
	for _, line := range reMixin.FindAllString(text, 20) {
		for _, m := range reFromMod.FindAllStringSubmatch(line, -1) {
			if _, ok := idFile[m[1]]; ok {
				mixin = true
				add(Finding{"stop", fmt.Sprintf("「%s」がゲームの書き換えに失敗しています", name(m[1])), "ゲームのバージョンに合っていないか、ほかのMODとぶつかっています。オフにして起動できるか試してください。", files(m[1]), ""})
			}
		}
	}
	if m := reNoClass.FindString(text); m != "" && len(out) == 0 {
		add(Finding{Level: "warn", Title: "MODどうしのバージョンがずれている可能性があります", Fix: "必要な部品が見つかっていません。下で疑わしいと出たMODと、その前提MODを入れ直してください。"})
	}
	// エラーの行に出てくるプログラム名を、入っているMODの中身と照らし合わせます。
	if !mixin && (len(out) == 0 || out[0].Level == "warn") {
		count := map[string]int{}
		if i := strings.LastIndex(text, "---- Minecraft Crash Report ----"); i >= 0 {
			text = text[i:]
			if e := strings.Index(text, "A detailed walkthrough of the error"); e > 0 {
				text = text[:e]
			}
			for _, m := range reFrame.FindAllStringSubmatch(text, 400) {
				c := m[1]
				if k := strings.LastIndex(c, "."); k > 0 {
					if mod, ok := pkg[c[:k]]; ok {
						count[mod.File]++
					}
				}
			}
		}
		fs := []string{}
		for f := range count {
			fs = append(fs, f)
		}
		sort.Slice(fs, func(i, j int) bool {
			if count[fs[i]] != count[fs[j]] {
				return count[fs[i]] > count[fs[j]]
			}
			return fs[i] < fs[j]
		})
		if len(fs) > 0 {
			fs = fs[:min(3, len(fs))]
			t := fs[0]
			for _, m := range in.Mods {
				if m.File == t {
					t = m.Title
				}
			}
			add(Finding{"warn", fmt.Sprintf("「%s」が原因の可能性があります", t), "エラーの記録にこのMODの名前が一番多く出ています。上から順にオフにして、起動できるか試してください。確定ではありません。", fs, ""})
		}
	}
	return out, nil
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}
