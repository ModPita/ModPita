package core

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// ほかのサイトで入手したファイルを、いったん預かって調べるための仕組みです。

const jarPrefix = "jar:"

type Staged struct {
	Key      string   `json:"key"`
	File     string   `json:"file"`
	Title    string   `json:"title"`
	Icon     string   `json:"icon"`
	Number   string   `json:"number"`
	Loaders  []string `json:"loaders"`
	MC       string   `json:"mc"`    // 対応バージョンの説明
	Guess    bool     `json:"guess"` // ファイル名からの推定か
	Known    bool     `json:"known"` // Modrinthに同じファイルがあるか
	Size     int64    `json:"size"`
	Warnings []string `json:"warnings"`
	Shader   bool     `json:"shader"`
	path     string
	url      string
	info     *JarInfo
	ver      *Ver
	repo     string // GitHubの「作者/名前」
}

var (
	stageMu  sync.Mutex
	stages   = map[string]*Staged{}
	stageDir string
)

func staged(key string) *Staged {
	stageMu.Lock()
	defer stageMu.Unlock()
	return stages[key]
}

// CleanStage は預かったファイルを片付けます（終了時に呼ぶ）。
func CleanStage() {
	stageMu.Lock()
	defer stageMu.Unlock()
	if stageDir != "" {
		os.RemoveAll(stageDir)
	}
	stageDir, stages = "", map[string]*Staged{}
	ghMu.Lock()
	ghGot = map[string]string{}
	ghMu.Unlock()
}

var shaderRe = regexp.MustCompile(`^(?:[^/]+/)?shaders/.*\.(?:fsh|vsh|gsh|csh|glsl|properties)$`)

var errNotMod = errors.New("MODが見つかりませんでした")

// Stage は .jar か .zip を調べて預かります。zipの中に .jar があれば、それぞれを取り出します。
func Stage(ctx context.Context, name string, b []byte, src string) ([]*Staged, error) {
	out, _, err := StageAll(ctx, name, b, src)
	return out, err
}

// StageAll は、読めずに飛ばしたファイルの説明も返します。
func StageAll(ctx context.Context, name string, b []byte, src string) ([]*Staged, []string, error) {
	return stageAny(ctx, name, b, src, 0)
}

func stageAny(ctx context.Context, name string, b []byte, src string, depth int) ([]*Staged, []string, error) {
	name = path.Base(slash(name))
	low := strings.ToLower(name)
	one := func(shader bool) ([]*Staged, []string, error) {
		s, err := stageFile(ctx, name, b, src, shader)
		if err != nil {
			return nil, nil, err
		}
		return []*Staged{s}, nil, nil
	}
	if strings.HasSuffix(low, ".jar") {
		return one(false)
	}
	if !strings.HasSuffix(low, ".zip") {
		return nil, nil, fmt.Errorf("「%s」は対応していない形式です。.jar か .zip を選んでください。rarや7zは、展開して中の .jar を選んでください", name)
	}
	z, err := openZip(b)
	if err != nil {
		return nil, nil, fmt.Errorf("「%s」は%w", name, err)
	}
	var inner []*zip.File
	mod, shader := false, false
	for _, f := range z.File {
		switch n := strings.ToLower(slash(f.Name)); {
		case (strings.HasSuffix(n, ".jar") || strings.HasSuffix(n, ".zip")) && f.Mode().IsRegular() && !strings.HasPrefix(path.Base(n), ".") && !strings.HasPrefix(n, "__macosx/"):
			inner = append(inner, f)
		case strings.HasSuffix(n, ".class"), n == "mcmod.info", n == "fabric.mod.json", n == "meta-inf/mods.toml", n == "meta-inf/neoforge.mods.toml":
			mod = true
		case shaderRe.MatchString(n):
			shader = true
		}
	}
	if mod { // 古いMODは、zipのまま使う形で配られていることがあります
		name = name[:len(name)-4] + ".jar"
		return one(false)
	}
	if shader {
		return one(true)
	}
	if len(inner) == 0 || depth > 1 {
		return nil, nil, fmt.Errorf("「%s」: %w", name, errNotMod)
	}
	if len(inner) > 600 {
		return nil, nil, fmt.Errorf("「%s」は中のファイルが多すぎます", name)
	}
	// 配布元への問い合わせを待つ時間が長くなるので、少しずつ並べて調べます。
	type result struct {
		items []*Staged
		skip  []string
	}
	res := make([]result, len(inner))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, f := range inner {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			n := path.Base(slash(f.Name))
			d, err := readZip(f, 256<<20)
			if err == nil {
				res[i].items, res[i].skip, err = stageAny(ctx, n, d, "", depth+1)
			}
			if err != nil && !errors.Is(err, errNotMod) {
				res[i].skip = append(res[i].skip, n)
			}
		}()
	}
	wg.Wait()
	var out []*Staged
	skip, seen := []string{}, map[string]bool{}
	for _, r := range res {
		skip = append(skip, r.skip...)
		for _, s := range r.items {
			if !seen[s.Key] {
				seen[s.Key] = true
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		if len(skip) > 0 {
			return nil, nil, fmt.Errorf("「%s」の中のファイルを読み取れませんでした（%s）", name, strings.Join(skip[:min(len(skip), 5)], "、"))
		}
		return nil, nil, fmt.Errorf("「%s」: %w", name, errNotMod)
	}
	return out, skip, nil
}

func stageJar(ctx context.Context, name string, b []byte, src string) (*Staged, error) {
	return stageFile(ctx, name, b, src, false)
}

func stageFile(ctx context.Context, name string, b []byte, src string, shader bool) (*Staged, error) {
	check := safeJar
	if shader {
		check = safeZip
	}
	name, err := check(name)
	if err != nil {
		return nil, err
	}
	h1 := sha1.Sum(b)
	key := jarPrefix + hex.EncodeToString(h1[:])
	if s := staged(key); s != nil {
		return s, nil
	}
	j, err := ReadJar(b)
	if err != nil {
		return nil, fmt.Errorf("「%s」を読み取れません。%s", name, err)
	}
	s := &Staged{Key: key, File: name, Title: j.Name, Number: j.Version, Loaders: j.Loaders, Size: int64(len(b)), Warnings: []string{}, Shader: shader, url: src, info: j}
	if s.Loaders == nil {
		s.Loaders = []string{}
	}
	if s.Title == "" {
		s.Title = strings.TrimSuffix(name, filepath.Ext(name))
	}
	if strings.Contains(s.Number, "${") {
		s.Number = ""
	}
	if !shader { // 影パックの番号はゲームのバージョンではないことが多い
		s.Guess = j.guessMC(name)
	}
	for _, l := range append(slices.Clone(j.Loaders), "") {
		if r := j.MCRange[j.key(l)]; len(r) > 0 {
			s.MC = strings.Join(r, " または ")
			break
		}
	}
	h5 := sha512.Sum512(b)
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if v, err := ByHash(c, hex.EncodeToString(h5[:])); err == nil && v != nil {
		s.ver, s.Known = v, true
		if ps, err := Projects(c, []string{v.ProjectID}); err == nil && ps[v.ProjectID].Title != "" {
			s.Title, s.Icon = ps[v.ProjectID].Title, ps[v.ProjectID].Icon
		}
	}
	stageMu.Lock()
	defer stageMu.Unlock()
	if stageDir == "" {
		if stageDir, err = os.MkdirTemp("", "modpita-stage-"); err != nil {
			return nil, err
		}
	}
	s.path = filepath.Join(stageDir, hex.EncodeToString(h1[:])+".jar")
	if err := writeAtomic(s.path, b); err != nil {
		return nil, err
	}
	stages[key] = s
	return s, nil
}

// fit は、預かったファイルがその組み合わせで使えるかを返します（unknown は情報不足）。
func (s *Staged) fit(mc, loader string) (ok, unknown bool) {
	if len(s.Loaders) > 0 && !s.info.Runs(loader) {
		return false, false
	}
	if len(s.Loaders) == 0 || len(s.info.MCRange[s.info.key(loader)]) == 0 {
		return true, true
	}
	return s.info.FitsMC(mc, loader), s.Guess
}

var gameToken = regexp.MustCompile(`^(?:[mM][cC])?(1\.\d{1,2}(?:\.\d{1,2})?|2[6-9]\.\d(?:\.\d{1,2})?)$`)

func mcRangeOf(v string) string {
	n, _, ok := parseV(v)
	if !ok || len(n) < 2 {
		return ""
	}
	if len(n) == 2 {
		return fmt.Sprintf("[%s,%d.%d)", v, n[0], n[1]+1)
	}
	return "[" + v + "]"
}

// guessMC は、中に対応バージョンの記載がないとき、ファイル名の「1.12.2」などから推定します。
func (j *JarInfo) guessMC(name string) bool {
	for _, r := range j.MCRange {
		if len(r) > 0 && r[0] != "" {
			return false
		}
	}
	found := map[string]bool{}
	parts := strings.FieldsFunc(strings.TrimSuffix(name, filepath.Ext(name)), func(r rune) bool { return strings.ContainsRune("-_+ []()", r) })
	for _, p := range parts {
		if m := gameToken.FindStringSubmatch(p); m != nil {
			if n := versionNums(m[1]); n[0] > 1 || n[1] >= 5 {
				found[m[1]] = true
			}
		}
	}
	if len(found) != 1 {
		return false
	}
	for v := range found {
		for _, l := range j.Loaders {
			if j.key(l) == "fabric" {
				if n := versionNums(v); len(n) == 2 {
					j.MCRange["fabric"] = []string{"~" + v}
				} else {
					j.MCRange["fabric"] = []string{v}
				}
			} else {
				j.MCRange[l] = []string{mcRangeOf(v)}
			}
		}
		if len(j.Loaders) == 0 {
			j.MCRange[""] = []string{mcRangeOf(v)}
		}
	}
	return true
}

// AddStaged は預かったファイルを構成に入れます。
func (a *App) AddStaged(ctx context.Context, id, key string, force bool) ([]string, error) {
	s := staged(key)
	if s == nil {
		return nil, errors.New("ファイルの預かりが切れました。もう一度選んでください")
	}
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	if warn := a.warnings(in, s); len(warn) > 0 && !force {
		return warn, nil
	}
	if err := a.put(in, s); err != nil {
		return nil, err
	}
	if s.Shader {
		if err := a.useShader(in, s.File); err != nil {
			return nil, err
		}
	}
	return nil, a.save(in)
}

// Warnings は、構成に入れる前に分かる問題を返します。
func (a *App) Warnings(id, key string) []string {
	in, err := a.Load(id)
	s := staged(key)
	if err != nil || s == nil {
		return []string{}
	}
	return append([]string{}, a.warnings(in, s)...)
}

func (a *App) warnings(in *Instance, s *Staged) (warn []string) {
	if s.Shader {
		return nil
	}
	j := s.info
	switch {
	case j.ID == "optifine" && in.Loader != "forge":
		warn = append(warn, fmt.Sprintf("OptiFineは %s では、そのままでは動きません。軽量化と影なら、SodiumとIris Shadersが代わりになります", LoaderName(in.Loader)))
	case len(j.Loaders) == 0:
		warn = append(warn, "MODの情報が見つかりません。MODではないファイルか、とても古いMODの可能性があります")
	case !j.Runs(in.Loader):
		ls := []string{}
		for _, l := range j.Loaders {
			ls = append(ls, LoaderName(l))
		}
		warn = append(warn, fmt.Sprintf("これは %s 用のMODです。この構成は %s なので動きません", strings.Join(ls, "・"), LoaderName(in.Loader)))
	}
	if !j.FitsMC(in.MC, in.Loader) {
		how := "対応するゲームバージョン"
		if s.Guess {
			how = "ファイル名から推定した対応バージョン"
		}
		warn = append(warn, fmt.Sprintf("%s（%s）に %s が含まれていません", how, strings.Join(j.MCRange[j.key(in.Loader)], " または "), in.MC))
	}
	for _, m := range in.Mods {
		if o := a.jar(in, m); o != nil && j.ID != "" && o.ID == j.ID {
			warn = append(warn, fmt.Sprintf("同じMOD（%s）がすでに入っています。2つあると起動できません", m.Title))
		}
	}
	return warn
}

func (a *App) put(in *Instance, s *Staged) error {
	list, folder := &in.Mods, "mods"
	if s.Shader {
		list, folder = &in.Shaders, "shaderpacks"
	}
	for _, m := range *list {
		if strings.EqualFold(m.File, s.File) {
			return fmt.Errorf("「%s」はもう入っています", s.File)
		}
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return errors.New("ファイルの預かりが切れました。もう一度選んでください")
	}
	h5, h1 := sha512.Sum512(b), sha1.Sum(b)
	m := Mod{File: s.File, Title: s.Title, Icon: s.Icon, Number: s.Number, URL: s.url, Repo: s.repo, Size: s.Size, Sha512: hex.EncodeToString(h5[:]), Sha1: hex.EncodeToString(h1[:]), Enabled: true}
	if s.ver != nil {
		m.ProjectID, m.Number = s.ver.ProjectID, s.ver.Number
		for _, f := range s.ver.Files {
			if f.Hashes["sha512"] == m.Sha512 {
				m.URL = f.URL
			}
		}
	}
	if err := writeAtomic(filepath.Join(a.gameDir(in.ID), folder, s.File), b); err != nil {
		return err
	}
	*list = append(*list, m)
	in.doneTodo(m.Title)
	return nil
}

// よく使われる前提MODの、MOD内の名前とModrinth上の名前の対応です。
var slugOf = map[string]string{
	"fabric": "fabric-api", "fabric-api": "fabric-api", "fabric-language-kotlin": "fabric-language-kotlin", "kotlinforforge": "kotlin-for-forge",
	"cloth-config": "cloth-config", "cloth-config2": "cloth-config", "cloth_config": "cloth-config", "architectury": "architectury-api",
	"geckolib": "geckolib", "curios": "curios", "patchouli": "patchouli", "modmenu": "modmenu", "balm": "balm", "puzzleslib": "puzzles-lib",
	"collective": "collective", "create": "create", "jei": "jei", "forgeconfigapiport": "forge-config-api-port",
	"yet_another_config_lib_v3": "yacl", "owo": "owo-lib", "trinkets": "trinkets", "sodium": "sodium", "iris": "iris",
}

func searchName(id string) string {
	if s := slugOf[id]; s != "" {
		return s
	}
	return id
}

func ProjectBySlug(ctx context.Context, slug string) (*Project, error) {
	var p Project
	if err := getJSON(ctx, ModrinthAPI+"/project/"+url.PathEscape(slug), &p); err != nil {
		if isNotFound(err) {
			return nil, errors.New("Modrinthにそのページは見つかりませんでした")
		}
		return nil, err
	}
	cacheMu.Lock()
	projs[p.ID] = p
	cacheMu.Unlock()
	return &p, nil
}

// ---- ダウンロードフォルダーの見張り ----

type seenFile struct {
	size int64
	mod  time.Time
}
type Watcher struct {
	mu    sync.Mutex
	dir   string
	base  map[string]seenFile
	prev  map[string]seenFile
	done  map[string]seenFile
	Found []Found
}
type Found struct {
	Name  string    `json:"name"`
	Items []*Staged `json:"items"`
	Error string    `json:"error"`
}

func scan(dir string) map[string]seenFile {
	out := map[string]seenFile{}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		l := strings.ToLower(e.Name())
		if !e.Type().IsRegular() || (!strings.HasSuffix(l, ".jar") && !strings.HasSuffix(l, ".zip")) {
			continue
		}
		if i, err := e.Info(); err == nil {
			out[e.Name()] = seenFile{i.Size(), i.ModTime()}
		}
	}
	return out
}

// Start より前からあるファイルには触れません。
func (w *Watcher) Start(dir string) error {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return errors.New("ダウンロードフォルダーが見つかりません。入手したファイルは、画面に落として追加してください")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dir, w.base, w.prev, w.done, w.Found = dir, scan(dir), nil, map[string]seenFile{}, []Found{}
	return nil
}

// Poll は新しく届いたファイルを調べます。大きさが2回続けて同じになるまで待ちます。
func (w *Watcher) Poll(ctx context.Context) []Found {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.dir == "" {
		return []Found{}
	}
	now := scan(w.dir)
	for n, f := range now {
		if w.base[n] == f || w.done[n] == f || w.prev[n] != f || f.size == 0 || f.size > 512<<20 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(w.dir, n))
		if err != nil {
			continue
		}
		w.done[n] = f
		items, skip, err := StageAll(ctx, n, b, "")
		if errors.Is(err, errNotMod) {
			continue // MODと関係のないzip
		}
		r := Found{Name: n, Items: items}
		if err != nil {
			r.Error = err.Error()
		} else if len(skip) > 0 {
			r.Error = "読み取れずに飛ばしたファイルがあります：" + strings.Join(skip, "、")
		}
		w.Found = append([]Found{r}, slices.DeleteFunc(w.Found, func(x Found) bool { return x.Name == n })...)
	}
	w.prev = now
	return w.Found
}
