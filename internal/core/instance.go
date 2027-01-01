package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Mod struct {
	File      string `json:"file"` // 有効時のファイル名（〜.jar）
	Title     string `json:"title"`
	Icon      string `json:"icon"`
	Number    string `json:"number"`
	ProjectID string `json:"projectId"`
	URL       string `json:"url"`
	Repo      string `json:"repo"` // GitHubから入れたときの「作者/名前」
	Sha1      string `json:"sha1"`
	Sha512    string `json:"sha512"`
	Size      int64  `json:"size"`
	NeededBy  string `json:"neededBy"`
	Enabled   bool   `json:"enabled"`
}
type Instance struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	MC            string    `json:"mc"`
	Loader        string    `json:"loader"`
	LoaderVersion string    `json:"loaderVersion"`
	VersionID     string    `json:"versionId"`
	Memory        int       `json:"memory"`
	Created       time.Time `json:"created"`
	Mods          []Mod     `json:"mods"`
	Shaders       []Mod     `json:"shaders"`
	Todo          []Todo    `json:"todo"` // パックに書かれていて、まだ入っていないMOD
}

var instRe = regexp.MustCompile(`^[a-z0-9]{8,32}$`)
var badName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

func (a *App) dir(id string) string     { return filepath.Join(a.Data, "instances", id) }
func (a *App) gameDir(id string) string { return filepath.Join(a.dir(id), "game") }
func (a *App) GameDir(id string) (string, error) {
	if _, err := a.Load(id); err != nil {
		return "", err
	}
	return a.gameDir(id), nil
}

func (a *App) Load(id string) (*Instance, error) {
	if !instRe.MatchString(id) {
		return nil, errors.New("構成が見つかりません")
	}
	b, err := os.ReadFile(filepath.Join(a.dir(id), a.tag()+".json"))
	if err != nil {
		return nil, errors.New("構成が見つかりません")
	}
	var in Instance
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, errors.New("構成の情報が壊れています")
	}
	in.ID = id
	a.sync(&in)
	a.syncShaders(&in)
	if in.Todo == nil {
		in.Todo = []Todo{}
	}
	return &in, nil
}
func (a *App) save(in *Instance) error {
	b, _ := json.MarshalIndent(in, "", "  ")
	return writeAtomic(filepath.Join(a.dir(in.ID), a.tag()+".json"), b)
}

// sync は、フォルダーを直接いじった場合でも実際のファイルに一覧を合わせます。
func (a *App) sync(in *Instance) {
	es, _ := os.ReadDir(filepath.Join(a.gameDir(in.ID), "mods"))
	on := map[string]bool{}
	size := map[string]int64{}
	for _, e := range es {
		n := e.Name()
		base := strings.TrimSuffix(n, ".disabled")
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(base), ".jar") {
			continue
		}
		on[base] = on[base] || base == n
		if i, err := e.Info(); err == nil {
			size[base] = i.Size()
		}
	}
	mods := []Mod{}
	for _, m := range in.Mods {
		if v, ok := on[m.File]; ok {
			m.Enabled = v
			mods = append(mods, m)
			delete(on, m.File)
		}
	}
	for f, v := range on {
		mods = append(mods, Mod{File: f, Title: strings.TrimSuffix(f, ".jar"), Enabled: v, Size: size[f]})
	}
	sort.SliceStable(mods, func(i, j int) bool {
		if x, y := mods[i].NeededBy == "", mods[j].NeededBy == ""; x != y {
			return x
		}
		return strings.ToLower(mods[i].Title) < strings.ToLower(mods[j].Title)
	})
	in.Mods = mods
}

func (a *App) List() []*Instance {
	out := []*Instance{}
	es, _ := os.ReadDir(filepath.Join(a.Data, "instances"))
	for _, e := range es {
		if in, err := a.Load(e.Name()); err == nil {
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

type Progress func(msg string, done, total int)

func cleanName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	if s == "" {
		s = "新しい構成"
	}
	return s
}

func (a *App) prepare(ctx context.Context, name, mc, loader, lv string, p Progress) (*Instance, error) {
	if err := a.Ready(); err != nil {
		return nil, err
	}
	p(LoaderName(loader)+" を準備しています", 0, 0)
	var err error
	if lv == "" {
		if lv, err = LatestLoader(ctx, mc, loader); err != nil {
			return nil, err
		}
	}
	vid, err := a.InstallLoader(ctx, mc, loader, lv, func(s string) { p(s, 0, 0) })
	if err != nil {
		return nil, err
	}
	b := make([]byte, 6)
	rand.Read(b)
	in := &Instance{ID: hex.EncodeToString(b), Name: cleanName(name), MC: mc, Loader: loader, LoaderVersion: lv, VersionID: vid, Memory: 4, Created: time.Now(), Mods: []Mod{}, Shaders: []Mod{}, Todo: []Todo{}}
	return in, os.MkdirAll(filepath.Join(a.gameDir(in.ID), "mods"), 0o755)
}

// finish は操作設定とサーバー一覧を引き継ぎ、公式ランチャーに登録します。
func (a *App) finish(in *Instance) error {
	for _, f := range []string{"options.txt", "servers.dat"} {
		dst := filepath.Join(a.gameDir(in.ID), f)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(a.MC, f)); err == nil {
			writeAtomic(dst, b)
		}
	}
	if err := a.save(in); err != nil {
		return err
	}
	return a.saveProfile(in)
}

func (a *App) Create(ctx context.Context, name, mc, loader string, ids []string, p Progress) (*Instance, error) {
	p("入れるMODを確認しています", 0, 0)
	plan, err := MakePlan(ctx, mc, loader, ids, nil)
	if err != nil {
		return nil, err
	}
	in, err := a.prepare(ctx, name, mc, loader, "", p)
	if err != nil {
		return nil, err
	}
	if err = a.fetch(ctx, in, plan, p); err == nil {
		err = a.putLocals(in, plan)
	}
	if err == nil {
		err = a.firstShader(in, plan)
	}
	if err == nil {
		err = a.finish(in)
	}
	if err != nil {
		os.RemoveAll(a.dir(in.ID)) // 作りかけを残さない（まだ一度も遊んでいない新規フォルダー）
		return nil, err
	}
	return in, nil
}

func safeJar(n string) (string, error) {
	n = badName.ReplaceAllString(n, "_")
	if n == "" || strings.HasPrefix(n, ".") || !strings.HasSuffix(strings.ToLower(n), ".jar") {
		return "", fmt.Errorf("MODのファイル名が正しくありません: %s", n)
	}
	return n, nil
}

func (a *App) fetch(ctx context.Context, in *Instance, plan *Plan, p Progress) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var first error
	done := 0
	sem := make(chan struct{}, 4)
	items := []PlanItem{}
	for _, it := range plan.Items {
		if it.ver != nil {
			items = append(items, it)
		}
	}
	p("MODをダウンロードしています", 0, len(items))
	for _, it := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			f := it.ver.File()
			folder, check := "mods", safeJar
			if it.Shader {
				folder, check = "shaderpacks", safeZip
			}
			name, err := check(f.Filename)
			if err == nil {
				err = checkURL(f.URL, AllowedHosts)
			}
			if err == nil {
				err = Download(ctx, f.URL, filepath.Join(a.gameDir(in.ID), folder, name), f.Hashes)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if first == nil {
					first = err
					cancel()
				}
				return
			}
			m := Mod{File: name, Title: it.Title, Icon: it.Icon, Number: it.Number, ProjectID: it.ProjectID,
				URL: f.URL, Sha1: f.Hashes["sha1"], Sha512: f.Hashes["sha512"], Size: f.Size, NeededBy: it.NeededBy, Enabled: true}
			if it.Shader {
				in.Shaders = append(in.Shaders, m)
			} else {
				if it.Replaces { // 新しい版を落とし終えてから、古い版を外す
					in.Mods = slices.DeleteFunc(in.Mods, func(o Mod) bool {
						if o.ProjectID != it.ProjectID || o.File == name {
							return o.ProjectID == it.ProjectID
						}
						if e := os.Remove(a.modPath(in, o)); e != nil && first == nil {
							first = errors.New("古い版と入れ替えられませんでした。マイクラを終了してから試してください")
						}
						return true
					})
				}
				in.Mods = append(in.Mods, m)
			}
			in.doneTodo(m.Title)
			done++
			p("MODをダウンロードしています", done, len(items))
		}()
	}
	wg.Wait()
	return first
}

func (in *Instance) projects() map[string]string {
	out := map[string]string{}
	for _, m := range append(slices.Clone(in.Mods), in.Shaders...) {
		if m.ProjectID != "" {
			out[m.ProjectID] = m.Number
		}
	}
	return out
}

// firstShader は、今回入れた影パックを最初から使う設定にします。
func (a *App) firstShader(in *Instance, plan *Plan) error {
	for _, it := range plan.Items {
		if !it.Shader {
			continue
		}
		for _, m := range in.Shaders {
			if (it.local != nil && m.File == it.local.File) || (it.local == nil && m.ProjectID == it.ProjectID) {
				return a.useShader(in, m.File)
			}
		}
	}
	return nil
}

func (a *App) PlanAdd(ctx context.Context, id string, ids []string) (*Plan, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	p, err := MakePlan(ctx, in.MC, in.Loader, ids, in.projects())
	if err != nil {
		return nil, err
	}
	for _, it := range p.Items {
		if it.local != nil {
			p.Problems = append(p.Problems, a.warnings(in, it.local)...)
		}
	}
	return p, nil
}

// putLocals は、手持ちやGitHubのファイルを構成に入れます。
func (a *App) putLocals(in *Instance, plan *Plan) error {
	for _, it := range plan.Items {
		if it.local != nil {
			if err := a.put(in, it.local); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) Add(ctx context.Context, id string, ids []string, p Progress) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	plan, err := MakePlan(ctx, in.MC, in.Loader, ids, in.projects())
	if err != nil {
		return nil, err
	}
	if err = a.fetch(ctx, in, plan, p); err == nil {
		err = a.putLocals(in, plan)
	}
	if err == nil {
		err = a.firstShader(in, plan)
	}
	if e := a.save(in); err == nil {
		err = e
	}
	return in, err
}

func (a *App) modPath(in *Instance, m Mod) string {
	p := filepath.Join(a.gameDir(in.ID), "mods", m.File)
	if !m.Enabled {
		p += ".disabled"
	}
	return p
}

func (a *App) Toggle(id, file string, on bool) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	for i, m := range in.Mods {
		if m.File == file && m.Enabled != on {
			from := a.modPath(in, m)
			in.Mods[i].Enabled = on
			if err := os.Rename(from, a.modPath(in, in.Mods[i])); err != nil {
				return nil, errors.New("切り替えられませんでした。マイクラを終了してから試してください")
			}
		}
	}
	return in, a.save(in)
}

func (a *App) Remove(id, file string) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(in.Mods, func(m Mod) bool { return m.File == file })
	if i < 0 {
		return in, nil
	}
	if err := os.Remove(a.modPath(in, in.Mods[i])); err != nil {
		return nil, errors.New("外せませんでした。マイクラを終了してから試してください")
	}
	in.Mods = slices.Delete(in.Mods, i, i+1)
	return in, a.save(in)
}

func (a *App) Settings(id, name string, mem int) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	if err := a.Ready(); err != nil {
		return nil, err
	}
	in.Name, in.Memory = cleanName(name), min(max(mem, 2), 16)
	if err := a.saveProfile(in); err != nil {
		return nil, err
	}
	return in, a.save(in)
}

// Play はこの構成を一番上にして公式ランチャーを開きます。
func (a *App) Play(id string) error {
	in, err := a.Load(id)
	if err != nil {
		return err
	}
	if !a.Running() {
		if err := a.saveProfile(in); err != nil {
			return err
		}
	}
	return a.OpenLauncher()
}

// Trash はワールドごと消えないよう、削除せずに退避フォルダーへ移します。
func (a *App) Trash(id string) (string, error) {
	in, err := a.Load(id)
	if err != nil {
		return "", err
	}
	if err := a.Ready(); err != nil {
		return "", err
	}
	to := filepath.Join(a.Data, "removed", time.Now().Format("20060102-150405")+"-"+id)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(a.dir(id), to); err != nil {
		return "", errors.New("片付けられませんでした。マイクラを終了してから試してください")
	}
	return to, a.editProfiles(func(ps map[string]json.RawMessage) error {
		delete(ps, a.tag()+"-"+in.ID)
		return nil
	})
}
