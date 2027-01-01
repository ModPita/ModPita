package core

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// 共有ファイルは、ほかのランチャーでも読める .mrpack 形式です。
type packFile struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Env       map[string]string `json:"env,omitempty"`
	Downloads []string          `json:"downloads"`
	Size      int64             `json:"fileSize"`
}
type packIndex struct {
	Format    int               `json:"formatVersion"`
	Game      string            `json:"game"`
	VersionID string            `json:"versionId"`
	Name      string            `json:"name"`
	Files     []packFile        `json:"files"`
	Deps      map[string]string `json:"dependencies"`
}

var depKey = map[string]string{"fabric": "fabric-loader", "quilt": "quilt-loader", "forge": "forge", "neoforge": "neoforge"}

// Export は共有ファイルを作ります。配布元が分からないMODは中に入れず、名前を返します。
func (a *App) Export(id string, config bool) (b []byte, name string, left []string, err error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, "", nil, err
	}
	ix := packIndex{Format: 1, Game: "minecraft", VersionID: "1", Name: in.Name, Files: []packFile{},
		Deps: map[string]string{"minecraft": in.MC, depKey[in.Loader]: in.LoaderVersion}}
	left = []string{}
	add := func(folder string, m Mod) {
		if m.URL == "" || m.Sha1 == "" || m.Sha512 == "" {
			left = append(left, m.Title)
			return
		}
		ix.Files = append(ix.Files, packFile{Path: folder + m.File, Hashes: map[string]string{"sha1": m.Sha1, "sha512": m.Sha512}, Downloads: []string{m.URL}, Size: m.Size})
	}
	for _, m := range in.Mods {
		if m.Enabled {
			add("mods/", m)
		}
	}
	for _, m := range in.Shaders {
		add("shaderpacks/", m)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("modrinth.index.json")
	j, _ := json.MarshalIndent(ix, "", "  ")
	w.Write(j)
	if config {
		root := filepath.Join(a.gameDir(id), "config")
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
			if e != nil {
				if os.IsNotExist(e) {
					return nil
				}
				return e
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			data, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			w, e := z.Create("overrides/config/" + filepath.ToSlash(rel))
			if e == nil {
				_, e = w.Write(data)
			}
			return e
		})
		if err != nil {
			return nil, "", nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, "", nil, err
	}
	return buf.Bytes(), badName.ReplaceAllString(in.Name, "_") + ".mrpack", left, nil
}

func safeRel(p string) (string, error) {
	bad := fmt.Errorf("共有ファイルに安全でない保存先が含まれているため、中止しました")
	if p == "" || strings.ContainsAny(p, "\\:\x00") || strings.HasPrefix(p, "/") {
		return "", bad
	}
	for _, s := range strings.Split(p, "/") {
		if s == ".." || strings.TrimRight(s, ". ") != s {
			return "", bad
		}
	}
	c := path.Clean(p)
	if !filepath.IsLocal(filepath.FromSlash(c)) {
		return "", bad
	}
	return filepath.FromSlash(c), nil
}

func (a *App) Import(ctx context.Context, b []byte, prog Progress) (*Instance, error) {
	p, err := ReadPack(b)
	if err != nil {
		return nil, err
	}
	if p.Type == "mods" {
		return nil, errors.New("バージョンの情報がないZIPです。MODとして追加してください")
	}
	in, err := a.prepare(ctx, p.Name, p.MC, p.Loader, p.lv, prog)
	if err != nil {
		return nil, err
	}
	if err = a.fillPack(ctx, in, p, prog); err == nil {
		err = a.finish(in)
	}
	if err != nil {
		os.RemoveAll(a.dir(in.ID))
		return nil, err
	}
	return in, nil
}

func (a *App) fillPack(ctx context.Context, in *Instance, p *PackInfo, prog Progress) error {
	root := a.gameDir(in.ID)
	// 配布元の情報から、MODの名前とアイコンを補います（失敗しても導入は続けます）。
	info := map[string]*Ver{}
	ids := []string{}
	for i, f := range p.ix.Files {
		rel, _ := safeRel(f.Path)
		prog("MODをダウンロードしています", i, len(p.ix.Files))
		if err := Download(ctx, f.Downloads[0], filepath.Join(root, rel), f.Hashes); err != nil {
			return err
		}
		if _, _, ok := packItem(f.Path); ok {
			if v, err := ByHash(ctx, f.Hashes["sha512"]); err == nil && v != nil {
				info[f.Path] = v
				ids = append(ids, v.ProjectID)
			}
		}
	}
	ps, _ := Projects(ctx, ids)
	for _, f := range p.ix.Files {
		file, shader, ok := packItem(f.Path)
		if !ok {
			continue
		}
		m := Mod{File: file, Title: file[:len(file)-4], URL: f.Downloads[0], Sha1: f.Hashes["sha1"], Sha512: f.Hashes["sha512"], Size: f.Size, Enabled: true}
		if v := info[f.Path]; v != nil {
			m.ProjectID, m.Number = v.ProjectID, v.Number
			if t := ps[v.ProjectID]; t.Title != "" {
				m.Title, m.Icon = t.Title, t.Icon
			}
		}
		if shader {
			in.Shaders = append(in.Shaders, m)
		} else {
			in.Mods = append(in.Mods, m)
		}
	}
	in.Todo = append(in.Todo, p.Todo...)
	prog("設定などを写しています", 0, 0)
	var total int64
	for _, l := range p.layers {
		if err := overlay(p.z, l, root, &total); err != nil {
			return err
		}
	}
	a.sync(in)
	a.syncShaders(in)
	for i, m := range in.Mods { // 直接入っていたMODは、中身から名前を読む
		if m.ProjectID == "" && m.URL == "" {
			if j := a.jar(in, m); j != nil && j.Name != "" {
				in.Mods[i].Title = j.Name
				if !strings.Contains(j.Version, "${") {
					in.Mods[i].Number = j.Version
				}
			}
		}
	}
	if len(in.Shaders) > 0 {
		if _, err := os.Stat(a.shaderConf(in)); os.IsNotExist(err) {
			return a.useShader(in, in.Shaders[0].File)
		}
	}
	return nil
}

// packItem は、共有ファイルの項目がMODか影パックなら、そのファイル名を返します。
func packItem(p string) (file string, shader, ok bool) {
	d, file := path.Split(p)
	return file, d == "shaderpacks/", (d == "mods/" && strings.HasSuffix(file, ".jar")) || (d == "shaderpacks/" && strings.HasSuffix(file, ".zip"))
}
