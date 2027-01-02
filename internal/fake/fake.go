// Package fake は、テストと画面確認のための偽の配布サイトです。製品には入りません。
package fake

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"modpita/internal/core"
)

type mod struct {
	id, slug, title, desc string
	dl                    int
	games                 map[string]string // loader -> "mc,mc"
	deps                  []string
	hidden                bool
	cats                  string
}

var mods = []mod{
	{"P1", "sodium", "Sodium", "The fastest and most compatible rendering optimization mod for Minecraft.", 272412627, map[string]string{"fabric": "26.4.1,26.2,1.21.1,1.20.1", "neoforge": "26.2,1.21.1"}, nil, false, "optimization"},
	{"P2", "iris", "Iris Shaders", "A modern shader pack loader intended to be compatible with existing shader packs.", 150000000, map[string]string{"fabric": "26.2,1.21.1,1.20.1", "neoforge": "26.2,1.21.1"}, []string{"P1"}, false, "decoration"},
	{"P3", "create", "Create", "Aesthetic Technology that empowers the Player.", 42000000, map[string]string{"neoforge": "1.21.1", "forge": "1.20.1"}, []string{"P6"}, false, "technology"},
	{"P4", "jei", "Just Enough Items (JEI)", "View Items and Recipes.", 90000000, map[string]string{"fabric": "26.2,1.21.1,1.20.1", "neoforge": "26.4.1,26.2,1.21.1", "forge": "1.20.1"}, nil, false, "utility"},
	{"P5", "modmenu", "Mod Menu", "Adds a mod menu to view the list of mods you have installed.", 110000000, map[string]string{"fabric": "26.4.1,26.2,1.21.1,1.20.1"}, []string{"P7"}, false, "utility"},
	{"P6", "ponder", "Ponder", "Library", 1, map[string]string{"neoforge": "1.21.1", "forge": "1.20.1"}, nil, true, "library"},
	{"P8", "nice-light", "Nice Light Shaders", "Soft light and water.", 60000000, map[string]string{"iris": "26.4.1,26.2,1.21.1,1.20.1"}, nil, false, "realistic"},
	{"P9", "tiny-light", "Tiny Light", "A very light shader.", 5000000, map[string]string{"iris": "1.21.1,1.20.1"}, nil, false, "potato"},
	{"P10", "oculus", "Oculus", "Iris for Forge", 9000000, map[string]string{"forge": "1.20.1"}, nil, false, "utility"},
	{"P7", "fabric-api", "Fabric API", "Lightweight and modular API providing common hooks.", 180000000, map[string]string{"fabric": "26.4.1,26.2,1.21.1,1.20.1"}, nil, false, "library"},
}

var ShaderZip = Jar(map[string]string{"shaders/final.fsh": "x"})

// AppExe は、更新の確認で配る「新しい版」の中身です。
var AppExe []byte

func Jar(files map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, c := range files {
		w, _ := z.Create(n)
		w.Write([]byte(c))
	}
	z.Close()
	return b.Bytes()
}

func (m mod) jar(loader, mc string) []byte {
	cls := map[string]string{"com/example/" + m.slug + "/Main.class": "x"}
	if loader == "fabric" {
		dep := map[string]string{"minecraft": mc, "fabricloader": ">=0.15"}
		for _, d := range m.deps {
			dep[find(d).slug] = "*"
		}
		j, _ := json.Marshal(map[string]any{"schemaVersion": 1, "id": m.slug, "name": m.title, "version": "1.0.0", "depends": dep})
		cls["fabric.mod.json"] = string(j)
	} else {
		t := fmt.Sprintf("modLoader=\"javafml\"\n[[mods]]\nmodId=\"%s\"\nversion=\"1.0.0\"\ndisplayName=\"%s\"\n[[dependencies.%s]]\nmodId=\"minecraft\"\ntype=\"required\"\nmandatory=true\nversionRange=\"[%s]\"\n", m.slug, m.title, m.slug, mc)
		for _, d := range m.deps {
			t += fmt.Sprintf("[[dependencies.%s]]\nmodId=\"%s\"\ntype=\"required\"\nmandatory=true\nversionRange=\"[1,)\"\n", m.slug, find(d).slug)
		}
		n := "META-INF/mods.toml"
		if loader == "neoforge" {
			n = "META-INF/neoforge.mods.toml"
		}
		cls[n] = t
	}
	return Jar(cls)
}
func idOf(s string) string {
	for _, m := range mods {
		if m.slug == s {
			return m.id
		}
	}
	return s
}
func find(id string) mod {
	for _, m := range mods {
		if m.id == id {
			return m
		}
	}
	return mod{}
}

// Start は偽サイトを立て、core の接続先をそちらに向けます。installer はNeoForge導入ファイルの中身です。
func Start(installer []byte) *httptest.Server {
	files, byHash := map[string][]byte{}, map[string]core.Ver{}
	vers := map[string][]core.Ver{}
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, m := range mods {
		vers[m.id] = []core.Ver{}
		for l, gs := range m.games {
			for _, g := range strings.Split(gs, ",") {
				b, n := m.jar(l, g), fmt.Sprintf("%s-%s-%s.jar", m.slug, l, g)
				if l == "iris" {
					b, n = Jar(map[string]string{"shaders/final.fsh": m.slug + g}), fmt.Sprintf("%s é %s.zip", m.slug, g)
				}
				files[n] = b
				h5, h1 := sha512.Sum512(b), sha1.Sum(b)
				day = day.Add(-time.Hour)
				v := core.Ver{ID: "v-" + n, ProjectID: m.id, Number: "1.0.0+" + g, Game: []string{g}, Loaders: []string{l}, Type: "release", Date: day, Deps: []core.Dep{},
					Files: []core.File{{URL: s.URL + "/cdn/" + n, Filename: n, Primary: true, Size: 1578370, Hashes: map[string]string{"sha512": hex.EncodeToString(h5[:]), "sha1": hex.EncodeToString(h1[:])}}}}
				if g == "26.4.1" {
					v.Type = "beta"
				}
				for _, d := range m.deps {
					v.Deps = append(v.Deps, core.Dep{ProjectID: d, Type: "required"})
				}
				if m.slug == "iris" { // 本物と同じく、組になるSodiumの版を指定する
					v.Deps[0].VersionID = "pin-" + l + "-" + g
				}
				if m.slug == "sodium" { // 最新版のほかに、Irisが指定する古い版もある
					old := v
					old.ID, old.Number, old.Date = "pin-"+l+"-"+g, "0.9.0+"+g, day.AddDate(-1, 0, 0)
					vers[m.id] = append(vers[m.id], old)
				}
				vers[m.id] = append(vers[m.id], v)
				byHash[hex.EncodeToString(h5[:])] = v
			}
		}
	}
	js := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("/mr/search", func(w http.ResponseWriter, r *http.Request) {
		qs, fc := strings.ToLower(r.URL.Query().Get("query")), r.URL.Query().Get("facets")
		hits := []core.Hit{}
		for _, m := range mods {
			ok := !m.hidden && (strings.Contains(strings.ToLower(m.title), qs) || strings.Contains(m.slug, qs))
			_, sh := m.games["iris"]
			ok = ok && sh == strings.Contains(fc, "project_type:shader")
			for _, c := range []string{"optimization", "technology", "magic", "utility", "library", "realistic", "potato"} {
				if strings.Contains(fc, `"categories:`+c+`"`) && m.cats != c {
					ok = false
				}
			}
			if strings.Contains(fc, `"versions:`) {
				in := false
				for l, g := range m.games {
					for _, x := range strings.Split(g, ",") {
						in = in || (strings.Contains(fc, `"versions:`+x+`"`) && strings.Contains(fc, `"categories:`+l+`"`))
					}
				}
				ok = ok && in
			}
			if ok {
				hits = append(hits, core.Hit{ID: m.id, Slug: m.slug, Title: m.title, Description: m.desc, Author: "author", Downloads: m.dl, Categories: []string{m.cats}, Kind: map[bool]string{true: "shader", false: "mod"}[sh]})
			}
		}
		js(w, map[string]any{"hits": hits, "total_hits": len(hits)})
	})
	mux.HandleFunc("/mr/project/{id}/version", func(w http.ResponseWriter, r *http.Request) { js(w, vers[idOf(r.PathValue("id"))]) })
	mux.HandleFunc("/mr/project/{id}", func(w http.ResponseWriter, r *http.Request) {
		for _, m := range mods {
			if m.id == r.PathValue("id") || m.slug == r.PathValue("id") {
				js(w, core.Project{ID: m.id, Slug: m.slug, Title: m.title})
				return
			}
		}
		http.NotFound(w, r)
	})
	gh := Jar(map[string]string{"fabric.mod.json": `{"id":"minimap","name":"Example Minimap","version":"3.1","depends":{"minecraft":"~1.21.1","fabric":"*"}}`})
	mux.HandleFunc("/gh/repos/someone/minimap/releases", func(w http.ResponseWriter, r *http.Request) {
		d := sha256.Sum256(gh)
		js(w, []any{map[string]any{"tag_name": "v3.1", "assets": []any{
			map[string]any{"name": "minimap-fabric-3.1.jar", "size": len(gh), "digest": "sha256:" + hex.EncodeToString(d[:]), "browser_download_url": s.URL + "/ghdl/a.jar"},
			map[string]any{"name": "minimap-old.jar", "size": len(gh), "digest": nil, "browser_download_url": s.URL + "/ghdl/b.jar"},
			map[string]any{"name": "minimap-bad.jar", "size": len(gh), "digest": "sha256:00", "browser_download_url": s.URL + "/ghdl/c.jar"},
			map[string]any{"name": "minimap-3.1-sources.jar", "size": 1, "browser_download_url": s.URL + "/ghdl/s.jar"},
		}}})
	})
	repo := func(full, desc string, stars int, topics ...string) map[string]any {
		o, n, _ := strings.Cut(full, "/")
		return map[string]any{"full_name": full, "name": n, "owner": map[string]any{"login": o, "avatar_url": ""}, "description": desc, "stargazers_count": stars, "topics": topics,
			"created_at": "2021-01-02T00:00:00Z", "pushed_at": "2026-12-20T00:00:00Z"}
	}
	repos := []map[string]any{
		repo("someone/farview", "See far away terrain without lag.", 2370, "minecraft-mod"),
		repo("someone/plain", "A small tweak mod with short file names.", 640),
		repo("someone/wallhack", "A hacked client for Fabric", 4097, "utility-mod"),
		repo("newbie/farview", "farview free download", 1),
		repo("someone/nofiles", "Source code only.", 300),
	}
	mux.HandleFunc("/gh/search/repositories", func(w http.ResponseWriter, r *http.Request) {
		q, _, _ := strings.Cut(strings.ToLower(r.URL.Query().Get("q")), " minecraft in:")
		out := []any{}
		for _, x := range repos {
			if strings.HasPrefix(q, "topic:") || strings.Contains(x["full_name"].(string), q) {
				out = append(out, x)
			}
		}
		js(w, map[string]any{"total_count": len(out), "items": out})
	})
	mux.HandleFunc("/gh/repos/{o}/{n}", func(w http.ResponseWriter, r *http.Request) {
		for _, x := range repos {
			if x["full_name"] == r.PathValue("o")+"/"+r.PathValue("n") {
				js(w, x)
				return
			}
		}
		http.NotFound(w, r)
	})
	ghFiles := map[string][]byte{}
	ghMod := func(id, mc string) []byte {
		return Jar(map[string]string{"fabric.mod.json": fmt.Sprintf(`{"id":"%s","name":"%s mod","version":"2","depends":{"minecraft":"%s","fabric":"*"}}`, id, id, mc)})
	}
	rel := func(tag, date string, pre bool, fs map[string][]byte) map[string]any {
		as := []any{}
		for n, b := range fs {
			ghFiles[n] = b
			d := sha256.Sum256(b)
			as = append(as, map[string]any{"name": n, "size": len(b), "digest": "sha256:" + hex.EncodeToString(d[:]), "browser_download_url": s.URL + "/ghf/" + n})
		}
		return map[string]any{"tag_name": tag, "prerelease": pre, "published_at": date, "assets": as}
	}
	rels := map[string][]any{
		"farview": {
			rel("v3-beta", "2026-12-10T00:00:00Z", true, map[string][]byte{"farview-fabric-mc26.2-3.0.jar": ghMod("farview", "26.2")}),
			rel("v2.2", "2026-12-02T00:00:00Z", false, map[string][]byte{"farview-fabric-1.21.1-2.2.jar": ghMod("farview", "1.20.1")}), // 名前と中身が違う
			rel("v2.1", "2026-12-01T00:00:00Z", false, map[string][]byte{"farview-fabric-1.21.1-2.1.jar": ghMod("farview", "~1.21.1"), "farview-fabric-1.21.1-2.1-sources.jar": []byte("x"), "farview-paper-1.21.1-2.1.jar": []byte("x")}),
		},
		"plain":    {rel("v5", "2026-11-01T00:00:00Z", false, map[string][]byte{"plain-5.jar": ghMod("plain", ">=1.21 <1.21.2")})},
		"nofiles":  {},
		"updated":  {rel("v99.9.0", "2026-11-01T00:00:00Z", true, nil), rel("v99.10.0", "2026-10-01T00:00:00Z", true, nil), rel("nightly", "2026-12-01T00:00:00Z", true, nil)},
		"ModPita":  {rel("v99.0.0", "2026-11-01T00:00:00Z", true, map[string][]byte{"ModPita-windows.zip": Jar(map[string]string{"ModPita.exe": string(AppExe)})})},
		"plainold": {rel("v0.0.1", "2026-11-01T00:00:00Z", false, nil)},
		"wallhack": {rel("v1", "2026-11-01T00:00:00Z", false, map[string][]byte{"wh-fabric-1.21.1.jar": ghMod("wh", "1.21.1")})},
	}
	// 照合用の値と中身が違うもの、照合用の値がないもの
	for n, sum := range map[string]string{"tampered": "sha256:" + strings.Repeat("0", 64), "nosum": ""} {
		rels[n] = []any{map[string]any{"tag_name": "v99.0.0", "assets": []any{map[string]any{"name": "ModPita-windows.zip", "digest": sum, "browser_download_url": s.URL + "/ghf/ModPita-windows.zip"}}}}
	}
	mux.HandleFunc("/gh/repos/{o}/{n}/releases", func(w http.ResponseWriter, r *http.Request) { js(w, rels[r.PathValue("n")]) })
	mux.HandleFunc("/ghf/{f}", func(w http.ResponseWriter, r *http.Request) { w.Write(ghFiles[r.PathValue("f")]) })
	mux.HandleFunc("/ghdl/{f}", func(w http.ResponseWriter, r *http.Request) { w.Write(gh) })
	mux.HandleFunc("/promos", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"promos": map[string]string{"1.7.10-recommended": "10.13.4.1614"}})
	})
	mux.HandleFunc("/forge/{v}/{f}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("v") != "1.7.10-10.13.4.1614-1.7.10" {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.PathValue("f"), ".sha1") {
			h := sha1.Sum(installer)
			fmt.Fprint(w, hex.EncodeToString(h[:]))
			return
		}
		w.Write(installer)
	})
	mux.HandleFunc("/mr/projects", func(w http.ResponseWriter, r *http.Request) {
		var ids []string
		q, _ := url.QueryUnescape(r.URL.Query().Get("ids"))
		json.Unmarshal([]byte(q), &ids)
		out := []core.Project{}
		for _, i := range ids {
			if m := find(idOf(i)); m.id != "" {
				out = append(out, core.Project{ID: m.id, Slug: m.slug, Title: m.title})
			}
		}
		js(w, out)
	})
	mux.HandleFunc("/mr/version_file/{h}", func(w http.ResponseWriter, r *http.Request) {
		if v, ok := byHash[r.PathValue("h")]; ok {
			js(w, v)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/mr/tag/game_version", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]any{}
		for i, g := range []string{"26.4.1", "26.2-rc-1", "26.2", "1.21.1", "1.20.1", "1.12.2", "1.7.10"} {
			t := "release"
			if strings.Contains(g, "rc") {
				t = "snapshot"
			}
			out = append(out, map[string]any{"version": g, "version_type": t, "date": day.AddDate(0, -i, 0)})
		}
		js(w, out)
	})
	mux.HandleFunc("/cdn/{f}", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.Write(files[r.PathValue("f")])
	})
	mux.HandleFunc("/fab/versions/loader/{mc}", func(w http.ResponseWriter, r *http.Request) {
		js(w, []any{map[string]any{"loader": map[string]any{"version": "0.21.0", "stable": false}}, map[string]any{"loader": map[string]any{"version": "0.20.1", "stable": true}}})
	})
	mux.HandleFunc("/fab/versions/loader/{mc}/{l}/profile/json", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"id": "fabric-loader-" + r.PathValue("l") + "-" + r.PathValue("mc"), "inheritsFrom": r.PathValue("mc")})
	})
	mux.HandleFunc("/neolist", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"versions": []string{"21.1.9", "21.1.200", "21.1.37", "26.2.0.95", "26.4.1.7-beta"}})
	})
	mux.HandleFunc("/neo/{v}/{f}", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.PathValue("f"), ".sha1") {
			h := sha1.Sum(installer)
			fmt.Fprint(w, hex.EncodeToString(h[:]))
			return
		}
		w.Write(installer)
	})
	core.ModrinthAPI, core.FabricMeta, core.NeoList, core.NeoMaven = s.URL+"/mr", s.URL+"/fab", s.URL+"/neolist", s.URL+"/neo"
	core.GitHubAPI, core.ForgePromos, core.ForgeMaven = s.URL+"/gh", s.URL+"/promos", s.URL+"/forge"
	core.CleanStage()
	core.AllowHTTP = true
	core.ResetCache()
	core.AllowedHosts = map[string]bool{strings.TrimPrefix(s.URL, "http://"): true}
	return s
}
