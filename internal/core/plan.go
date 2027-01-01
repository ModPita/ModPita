package core

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
)

var MatrixLoaders = []string{"fabric", "neoforge", "forge"}

type Combo struct {
	MC     string   `json:"mc"`
	Loader string   `json:"loader"`
	OK     []string `json:"ok"`     // 対応版があるMOD
	Beta   []string `json:"beta"`   // ベータ・アルファ版しかないMOD
	Unsure []string `json:"unsure"` // 手持ちのファイルで、対応が推定か不明なMOD
}

func fits(v *Ver, mc, loader string) bool {
	if !slices.Contains(v.Game, mc) {
		return false
	}
	return slices.Contains(v.Loaders, loader) || (loader == "quilt" && slices.Contains(v.Loaders, "fabric"))
}

// best は条件に合う版のうち、正式版を優先して最新を選びます（vs は新しい順）。
func best(vs []Ver, mc, loader string) *Ver {
	var pick *Ver
	rank := map[string]int{"release": 3, "beta": 2, "alpha": 1}
	for i := range vs {
		if vs[i].File() != nil && fits(&vs[i], mc, loader) && (pick == nil || rank[vs[i].Type] > rank[pick.Type]) {
			pick = &vs[i]
		}
	}
	return pick
}

// Matrix は、選んだMODが何個動くかを「バージョン×ローダー」ごとに数え、良い順に並べます。
func Matrix(ctx context.Context, ids []string) ([]Combo, error) {
	games, err := GameVersions(ctx)
	if err != nil {
		return nil, err
	}
	all := make([][]Ver, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if strings.HasPrefix(id, jarPrefix) {
				if staged(id) == nil {
					errs[i] = errors.New("ファイルの預かりが切れました。一度外して、もう一度選んでください")
				}
				return
			}
			all[i], errs[i] = Versions(ctx, id)
		}()
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return nil, e
		}
	}
	engines := map[string][]Ver{}
	for i, id := range ids {
		s := staged(id)
		if len(engines) == 0 && (isShader(all[i]) || (s != nil && s.Shader)) {
			for _, e := range []string{"iris", "oculus"} {
				vs, err := Versions(ctx, e)
				if err != nil && !isNotFound(err) {
					return nil, err
				}
				engines[e] = vs
			}
		}
	}
	out := []Combo{}
	for _, g := range games {
		for _, l := range MatrixLoaders {
			if n := versionNums(g); l == "neoforge" && cmpV(n, false, []int{1, 20, 2}, false) < 0 {
				continue // これより前のNeoForgeは導入方法が違い、対応していない
			}
			engine := best(engines[engineSlug(l)], g, l) != nil
			c := Combo{MC: g, Loader: l, OK: []string{}, Beta: []string{}, Unsure: []string{}}
			for i, id := range ids {
				if s := staged(id); s != nil {
					if ok, unknown := s.fit(g, l); ok && (!s.Shader || engine) {
						c.OK = append(c.OK, id)
						if unknown {
							c.Unsure = append(c.Unsure, id)
						}
					}
				} else if isShader(all[i]) {
					if engine && best(all[i], g, "iris") != nil {
						c.OK = append(c.OK, id)
					}
				} else if b := best(all[i], g, l); b != nil {
					c.OK = append(c.OK, id)
					if b.Type != "release" {
						c.Beta = append(c.Beta, id)
					}
				}
			}
			if len(c.OK) > 0 {
				out = append(out, c)
			}
		}
	}
	// 個数が多い順、テスト版が少ない順、新しいゲームバージョン順。
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := len(out[i].OK), len(out[j].OK); a != b {
			return a > b
		}
		if a, b := len(out[i].Unsure), len(out[j].Unsure); a != b {
			return a < b
		}
		return len(out[i].Beta) < len(out[j].Beta)
	})
	return out[:min(len(out), 24)], nil
}

type PlanItem struct {
	ProjectID string `json:"projectId"`
	Title     string `json:"title"`
	Icon      string `json:"icon"`
	Number    string `json:"number"`
	Type      string `json:"type"`
	Size      int64  `json:"size"`
	NeededBy  string `json:"neededBy"`
	Local     bool   `json:"local"`
	Shader    bool   `json:"shader"`
	Replaces  bool   `json:"replaces"` // 導入済みの別の版と入れ替える
	ver       *Ver
	local     *Staged
}
type Plan struct {
	MC       string     `json:"mc"`
	Loader   string     `json:"loader"`
	Items    []PlanItem `json:"items"`
	Missing  []string   `json:"missing"`
	Problems []string   `json:"problems"`
}

// MakePlan は前提MODまでたどって、入れるファイルの一覧を作ります。have は導入済みのプロジェクトと、その版の番号です。
func MakePlan(ctx context.Context, mc, loader string, ids []string, have map[string]string) (*Plan, error) {
	p := &Plan{MC: mc, Loader: loader, Items: []PlanItem{}, Missing: []string{}, Problems: []string{}}
	type job struct{ id, version, by string }
	queue, seen := []job{}, map[string]bool{}
	for h := range have {
		seen[h] = true
	}
	needEngine := ""
	jarNames, provided := map[string]string{}, map[string]bool{}
	var locals []*Staged
	type need struct{ title, id string }
	unmet := []need{}
	for _, id := range ids {
		s := staged(id)
		if strings.HasPrefix(id, ghPrefix) {
			var err error
			if s, err = ghResolve(ctx, id, mc, loader); err != nil {
				return nil, err
			}
			if s == nil {
				p.Missing = append(p.Missing, path.Base(id))
				continue
			}
		}
		if s != nil {
			locals = append(locals, s)
			jarNames[s.Key] = s.Title
			for k := range s.info.Provides {
				provided[k] = true
			}
			if s.ver != nil {
				seen[s.ver.ProjectID] = true
			}
			p.Items = append(p.Items, PlanItem{ProjectID: id, Title: s.Title, Icon: s.Icon, Number: s.Number, Type: "release", Size: s.Size, Local: true, Shader: s.Shader, local: s})
			if s.Shader {
				needEngine = s.Key
			}
			continue
		}
		if strings.HasPrefix(id, jarPrefix) {
			return nil, errors.New("ファイルの預かりが切れました。一度外して、もう一度選んでください")
		}
		queue = append(queue, job{id: id})
	}
	for _, s := range locals {
		if s.ver != nil {
			for _, d := range s.ver.Deps {
				if d.Type == "required" {
					queue = append(queue, job{d.ProjectID, d.VersionID, s.Key})
				}
			}
			continue
		}
		for _, n := range s.info.Needs[s.info.key(loader)] {
			if builtin[n.ID] || provided[n.ID] {
				continue
			}
			if slug := slugOf[n.ID]; slug != "" {
				if pr, err := ProjectBySlug(ctx, slug); err == nil {
					queue = append(queue, job{id: pr.ID, by: s.Key})
					continue
				}
			}
			unmet = append(unmet, need{s.Title, n.ID})
		}
	}
	missing := map[string]string{}
	type clash struct{ a, b string }
	clashes := []clash{}
	pinned := map[string]bool{} // ほかのMODが版を1つに指定しているもの
	engineAdded := false
walk:
	for len(queue) > 0 {
		j := queue[0]
		queue = queue[1:]
		if j.id == "" && j.version != "" { // バージョンだけ指定された前提
			var v Ver
			if err := getJSON(ctx, ModrinthAPI+"/version/"+j.version, &v); err != nil {
				if isNotFound(err) {
					p.Problems = append(p.Problems, "前提MODの1つが配布元で見つかりませんでした")
					continue
				}
				return nil, err
			}
			j.id = v.ProjectID
		}
		if j.id == "" || (seen[j.id] && (j.version == "" || pinned[j.id])) {
			continue
		}
		again := seen[j.id]
		seen[j.id] = true
		vs, err := Versions(ctx, j.id)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		var v *Ver
		if j.version != "" {
			for i := range vs {
				if vs[i].ID == j.version && fits(&vs[i], mc, loader) && vs[i].File() != nil {
					v = &vs[i]
				}
			}
		}
		if v != nil {
			pinned[j.id] = true
		}
		if again {
			// もう選んである版と違うときだけ、指定された版に差し替えます。
			if v == nil || jarNames[j.id] != "" {
				continue
			}
			if n, ok := have[j.id]; ok {
				if n == "" || n == v.Number {
					continue
				}
			} else if i := slices.IndexFunc(p.Items, func(it PlanItem) bool { return it.ProjectID == j.id }); i >= 0 {
				p.Items[i].Number, p.Items[i].Type, p.Items[i].Size, p.Items[i].ver = v.Number, v.Type, v.File().Size, v
				continue
			} else {
				continue
			}
		}
		shader := isShader(vs)
		if v == nil && shader {
			v = best(vs, mc, "iris")
		} else if v == nil {
			v = best(vs, mc, loader)
		}
		if v == nil {
			missing[j.id] = j.by
			continue
		}
		p.Items = append(p.Items, PlanItem{ProjectID: j.id, Number: v.Number, Type: v.Type, Size: v.File().Size, NeededBy: j.by, Shader: shader, Replaces: again, ver: v})
		if shader {
			needEngine = j.id
		}
		for _, d := range v.Deps {
			switch d.Type {
			case "required":
				queue = append(queue, job{d.ProjectID, d.VersionID, j.id})
			case "incompatible":
				if d.ProjectID != "" && d.VersionID == "" {
					clashes = append(clashes, clash{j.id, d.ProjectID})
				}
			}
		}
	}
	if needEngine != "" && !engineAdded {
		// 影パックを動かすMODを足して、もう一度前提をたどります。
		engineAdded = true
		pr, err := ProjectBySlug(ctx, engineSlug(loader))
		if err != nil {
			return nil, err
		}
		queue = append(queue, job{id: pr.ID, by: needEngine})
		goto walk
	}
	names := []string{}
	for id := range seen {
		names = append(names, id)
	}
	ps, err := Projects(ctx, names)
	if err != nil {
		return nil, err
	}
	name := func(id string) string {
		if t := jarNames[id]; t != "" {
			return t
		}
		if t := ps[id].Title; t != "" {
			return t
		}
		return id
	}
	for i := range p.Items {
		it := &p.Items[i]
		if !it.Local {
			it.Title, it.Icon = name(it.ProjectID), ps[it.ProjectID].Icon
		}
		if it.NeededBy != "" {
			it.NeededBy = name(it.NeededBy)
		}
	}
	plain := strings.NewReplacer("-", "", "_", "")
	for _, n := range unmet {
		found := false
		for id := range seen {
			found = found || (missing[id] == "" && plain.Replace(ps[id].Slug) == plain.Replace(n.id))
		}
		if !found {
			p.Problems = append(p.Problems, fmt.Sprintf("「%s」には前提MOD「%s」も必要です。自動では用意できないので、探して追加してください", n.title, n.id))
		}
	}
	for id, by := range missing {
		if by == "" {
			p.Missing = append(p.Missing, name(id))
		} else {
			p.Problems = append(p.Problems, fmt.Sprintf("「%s」に必要な前提MOD「%s」の、%s（%s）対応版がありません", name(by), name(id), mc, LoaderName(loader)))
		}
	}
	for _, c := range clashes {
		if seen[c.b] && missing[c.b] == "" {
			p.Problems = append(p.Problems, fmt.Sprintf("「%s」と「%s」は一緒に使えないと、制作者が指定しています", name(c.a), name(c.b)))
		}
	}
	sort.Strings(p.Missing)
	sort.Strings(p.Problems)
	return p, nil
}

func LoaderName(l string) string {
	return map[string]string{"fabric": "Fabric", "neoforge": "NeoForge", "forge": "Forge", "quilt": "Quilt"}[l]
}
