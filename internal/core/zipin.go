package core

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

// ZIPの中身を見分けて読み込む部分です。

func slash(s string) string { return strings.ToValidUTF8(strings.ReplaceAll(s, "\\", "/"), "_") }

func openZip(b []byte) (*zip.Reader, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errors.New("壊れているか、ダウンロードが途中です。もう一度入手してください")
	}
	for _, f := range z.File {
		if f.Flags&1 != 0 {
			return nil, errors.New("パスワード付きのZIPです。展開してから、中のファイルを選んでください")
		}
		if f.Method != zip.Store && f.Method != zip.Deflate && !strings.HasSuffix(f.Name, "/") {
			return nil, errors.New("特殊な圧縮方式のZIPです。展開してから、中のファイルを選んでください")
		}
	}
	return z, nil
}

type Todo struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// PackInfo の Type は、mrpack（共有ファイル）、curse（CurseForgeのパック）、
// folder（ほかのランチャーの書き出し）、mods（バージョン情報のない詰め合わせ）です。
type PackInfo struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	MC      string   `json:"mc"`
	Loader  string   `json:"loader"`
	Count   int      `json:"count"`
	Unknown []string `json:"unknown"` // ファイルに直接同梱されたjar
	Todo    []Todo   `json:"todo"`    // 自分で入手する必要があるMOD
	ix      packIndex
	lv      string
	z       *zip.Reader
	layers  []string // 構成に写すフォルダー
}

// ReadPack は、中の説明ファイルから種類を見分けます。フォルダーごと圧縮したZIPも読めます。
func ReadPack(b []byte) (*PackInfo, error) { return readPack(b, 0) }

func readPack(b []byte, depth int) (*PackInfo, error) {
	z, err := openZip(b)
	if err != nil {
		return nil, fmt.Errorf("このファイルは%w", err)
	}
	p := &PackInfo{z: z, Unknown: []string{}, Todo: []Todo{}}
	at := map[string]*zip.File{} // 名前 → 一番浅い場所のファイル
	var nested *zip.File
	for _, f := range z.File {
		n := slash(f.Name)
		if strings.Count(n, "/") <= 1 {
			base := path.Base(n)
			if o := at[base]; o == nil || strings.Count(slash(o.Name), "/") > strings.Count(n, "/") {
				at[base] = f
			}
		}
		if strings.HasSuffix(strings.ToLower(n), ".mrpack") && nested == nil {
			nested = f
		}
	}
	read := func(name string) (string, []byte, error) {
		f := at[name]
		if f == nil {
			return "", nil, nil
		}
		d, err := readZip(f, 32<<20)
		if err != nil {
			return "", nil, errors.New("ZIPの中身を読み取れませんでした")
		}
		return strings.TrimSuffix(slash(f.Name), name), d, nil
	}
	for _, k := range []struct {
		file string
		fn   func(base string, d []byte) error
	}{{"modrinth.index.json", p.mrpack}, {"manifest.json", p.curse}, {"mmc-pack.json", p.prism}, {"minecraftinstance.json", p.curseApp}} {
		base, d, err := read(k.file)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		if err := k.fn(base, d); err == errOther {
			continue
		} else if err != nil {
			return nil, err
		}
		if p.Loader == "neoforge" && cmpV(versionNums(p.MC), false, []int{1, 20, 2}, false) < 0 {
			return nil, errors.New("1.20.1以前のNeoForgeを使うパックには対応していません")
		}
		if p.Type == "curse" {
			_, list, err := read("modlist.html")
			if err != nil {
				return nil, err
			}
			p.names(string(list))
		}
		if p.Type == "folder" {
			if _, d, _ := read("instance.cfg"); d != nil {
				if m := cfgName.FindSubmatch(d); m != nil {
					p.Name = string(m[1])
				}
			}
		}
		p.Name = cleanName(p.Name)
		for _, f := range z.File {
			for _, l := range p.layers {
				if r, ok := strings.CutPrefix(slash(f.Name), l); ok && strings.HasPrefix(r, "mods/") && strings.HasSuffix(strings.ToLower(r), ".jar") {
					p.Unknown = append(p.Unknown, path.Base(r))
				}
			}
		}
		if p.Type == "folder" {
			p.Count = len(p.Unknown)
		}
		return p, nil
	}
	if nested != nil && depth == 0 {
		d, err := readZip(nested, 1<<30)
		if err != nil {
			return nil, errors.New("ZIPの中の共有ファイルを取り出せませんでした")
		}
		return readPack(d, 1)
	}
	p.Type = "mods"
	return p, nil
}

var (
	errOther = errors.New("別の種類")
	cfgName  = regexp.MustCompile(`(?m)^name=(.+?)\r?$`)
	listRe   = regexp.MustCompile(`(?is)<a\s[^>]*href="(https?://(?:www\.)?curseforge\.com/[^"]+)"[^>]*>(.*?)</a>`)
	tagRe    = regexp.MustCompile(`<[^>]*>`)
	byRe     = regexp.MustCompile(`\s*\(by [^()]*(?:\([^()]*\)[^()]*)*\)\s*$`)
)

func (p *PackInfo) mrpack(base string, d []byte) error {
	if json.Unmarshal(d, &p.ix) != nil {
		return errors.New("共有ファイルの中身を読み取れませんでした")
	}
	if p.ix.Format != 1 || p.ix.Game != "minecraft" {
		return errors.New("対応していない共有ファイルです")
	}
	p.Type, p.Name, p.MC = "mrpack", p.ix.Name, p.ix.Deps["minecraft"]
	for l, k := range depKey {
		if v := p.ix.Deps[k]; v != "" {
			p.Loader, p.lv = l, v
		}
	}
	if p.MC == "" || p.Loader == "" {
		return errors.New("共有ファイルに、バージョンかローダーの情報がありません")
	}
	keep := []packFile{}
	for _, f := range p.ix.Files {
		if f.Env["client"] == "unsupported" {
			continue
		}
		if _, err := safeRel(f.Path); err != nil {
			return err
		}
		if len(f.Downloads) == 0 {
			return errors.New("共有ファイルに、ダウンロード先のない項目があります")
		}
		if err := checkURL(f.Downloads[0], AllowedHosts); err != nil {
			return err
		}
		if f.Hashes["sha512"] == "" {
			return errors.New("共有ファイルに、照合できない項目があります")
		}
		keep = append(keep, f)
	}
	p.ix.Files, p.Count = keep, len(keep)
	p.layers = []string{base + "overrides/", base + "client-overrides/"}
	return nil
}

func (p *PackInfo) loaderID(id string) bool {
	l, v, ok := strings.Cut(id, "-")
	if _, known := depKey[l]; !ok || !known {
		return false
	}
	p.Loader, p.lv = l, strings.TrimPrefix(v, p.MC+"-")
	return true
}

func (p *PackInfo) curse(base string, d []byte) error {
	var m struct {
		Type string `json:"manifestType"`
		MC   struct {
			Version string
			Loaders []struct {
				ID      string
				Primary bool
			} `json:"modLoaders"`
		} `json:"minecraft"`
		Name, Overrides string
		Files           []struct {
			Project  int `json:"projectID"`
			Required *bool
		}
	}
	if looseJSON(d, &m) != nil || m.Type != "minecraftModpack" || m.MC.Version == "" {
		return errOther
	}
	p.Type, p.Name, p.MC = "curse", m.Name, m.MC.Version
	for _, l := range m.MC.Loaders {
		if p.Loader == "" || l.Primary {
			p.loaderID(l.ID)
		}
	}
	if p.Loader == "" {
		return errors.New("このパックには、対応しているローダーの情報がありません")
	}
	for _, f := range m.Files {
		p.Todo = append(p.Todo, Todo{fmt.Sprintf("CurseForgeの番号 %d", f.Project), fmt.Sprintf("https://www.curseforge.com/projects/%d", f.Project)})
	}
	p.Count = len(m.Files)
	if m.Overrides == "" {
		m.Overrides = "overrides"
	}
	p.layers = []string{base + strings.Trim(slash(m.Overrides), "/") + "/"}
	return nil
}

// names は、同梱の一覧（modlist.html）があれば、番号の代わりにMODの名前とページを使います。
// 並び順は番号の一覧と同じとは限らないので、個数が合うときだけ置き換えます。
func (p *PackInfo) names(list string) {
	out := []Todo{}
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		n := strings.TrimSpace(byRe.ReplaceAllString(html.UnescapeString(tagRe.ReplaceAllString(m[2], "")), ""))
		if n != "" {
			out = append(out, Todo{n, html.UnescapeString(m[1])})
		}
	}
	if len(out) > 0 && len(out) == len(p.Todo) {
		p.Todo = out
	}
}

// prism は Prism Launcher と MultiMC の書き出しです。
func (p *PackInfo) prism(base string, d []byte) error {
	var m struct {
		Components []struct{ UID, Version string }
	}
	if json.Unmarshal(d, &m) != nil {
		return errOther
	}
	for _, c := range m.Components {
		switch c.UID {
		case "net.minecraft":
			p.MC = c.Version
		case "net.fabricmc.fabric-loader":
			p.Loader, p.lv = "fabric", c.Version
		case "org.quiltmc.quilt-loader":
			p.Loader, p.lv = "quilt", c.Version
		case "net.minecraftforge":
			p.Loader, p.lv = "forge", c.Version
		case "net.neoforged":
			p.Loader, p.lv = "neoforge", c.Version
		}
	}
	if p.MC == "" || p.Loader == "" {
		p.MC, p.Loader = "", ""
		return errOther
	}
	p.Type, p.Name = "folder", "読み込んだ構成"
	p.layers = []string{base + "minecraft/", base + ".minecraft/"}
	return nil
}

// curseApp は、CurseForgeアプリの構成フォルダーをそのまま圧縮したものです。
func (p *PackInfo) curseApp(base string, d []byte) error {
	var m struct {
		Name   string
		Game   string `json:"gameVersion"`
		Loader struct {
			Name string
			MC   string `json:"minecraftVersion"`
		} `json:"baseModLoader"`
	}
	if looseJSON(d, &m) != nil {
		return errOther
	}
	if p.MC = m.Loader.MC; p.MC == "" {
		p.MC = m.Game
	}
	// Fabricなどは「fabric-0.16.9-1.21.1」の形で書かれます
	if p.MC == "" || !p.loaderID(strings.TrimSuffix(m.Loader.Name, "-"+p.MC)) {
		p.MC = ""
		return errOther
	}
	p.Type, p.Name, p.layers = "folder", m.Name, []string{base}
	return nil
}

// 写しても使わない、または別のパソコンのものを持ち込まないほうがよいもの
var skipDirs = map[string]bool{"logs": true, "crash-reports": true, "versions": true, "libraries": true, "assets": true, "runtime": true, "natives": true, "webcache2": true}

func overlay(z *zip.Reader, layer, root string, total *int64) error {
	for _, f := range z.File {
		rel, ok := strings.CutPrefix(slash(f.Name), layer)
		if !ok || rel == "" || strings.HasSuffix(rel, "/") || !f.Mode().IsRegular() {
			continue
		}
		top, _, sub := strings.Cut(rel, "/")
		if (sub && skipDirs[strings.ToLower(top)]) || (!sub && (strings.HasPrefix(top, "launcher_") || top == "minecraftinstance.json")) {
			continue
		}
		dst, err := safeRel(rel)
		if err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return errors.New("ZIPの中身を取り出せませんでした")
		}
		d, err := io.ReadAll(io.LimitReader(r, 1<<30))
		r.Close()
		if err != nil {
			return errors.New("ZIPファイルが壊れています")
		}
		if *total += int64(len(d)); *total > 6<<30 {
			return errors.New("ZIPの中身が大きすぎます")
		}
		if err := writeAtomic(filepath.Join(root, dst), d); err != nil {
			return err
		}
	}
	return nil
}

// ---- パックに書かれていて、まだ入っていないMOD ----

var (
	parenRe = regexp.MustCompile(`[(\[（【][^)\]）】]*[)\]）】]`)
	wordRe  = regexp.MustCompile(`(?i)\b(?:fabric|neoforge|forge|quilt|edition|for|port)\b`)
)

// normTitle は、サイトごとの書き方の違い（ローダー名やかっこ書き）をならします。
func normTitle(s string) string {
	keep := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	if n := keep(wordRe.ReplaceAllString(parenRe.ReplaceAllString(s, ""), "")); len(n) > 4 {
		return n
	}
	return keep(s) // 「Fabric API」のように、削ると名前がほとんど残らないもの
}

func (in *Instance) doneTodo(title string) {
	n := normTitle(title)
	out := []Todo{}
	for _, t := range in.Todo {
		if normTitle(t.Name) != n {
			out = append(out, t)
		}
	}
	in.Todo = out
}

func (a *App) DropTodo(id, name string) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	out := []Todo{}
	for _, t := range in.Todo {
		if t.Name != name {
			out = append(out, t)
		}
	}
	in.Todo = out
	return in, a.save(in)
}

type Match struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

// MatchTodo は、残りのうちModrinthにも同じ名前・同じページ名であり、対応版もあるものを探します。
func (a *App) MatchTodo(ctx context.Context, id string) ([]Match, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	bySlug := map[string]Todo{}
	slugs := []string{}
	for _, t := range in.Todo {
		if s := path.Base(strings.TrimRight(t.URL, "/")); !strings.Contains(t.URL, "/projects/") && genreRe.MatchString(strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) || r == '_' {
				return 'a'
			}
			return r
		}, s)) {
			bySlug[s] = t
			slugs = append(slugs, s)
		}
	}
	found := []Match{}
	for len(slugs) > 0 {
		n := min(len(slugs), 80)
		var ps []Project
		if err := getJSON(ctx, ModrinthAPI+"/projects?ids="+q(slugs[:n]), &ps); err != nil {
			return nil, err
		}
		slugs = slugs[n:]
		for _, p := range ps {
			if t, ok := bySlug[p.Slug]; ok && normTitle(t.Name) == normTitle(p.Title) {
				found = append(found, Match{t.Name, p.ID})
			}
		}
	}
	good := make([]bool, len(found))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, m := range found {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			vs, err := Versions(ctx, m.ID)
			if err == nil {
				l := in.Loader
				if isShader(vs) {
					l = "iris"
				}
				good[i] = best(vs, in.MC, l) != nil
			}
		}()
	}
	wg.Wait()
	out := []Match{}
	for i, m := range found {
		if good[i] {
			out = append(out, m)
		}
	}
	return out, nil
}
