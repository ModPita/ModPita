// Package core は、MODの検索・組み合わせ計算・導入・診断をまとめた中核部分です。
package core

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const Version = "0.9.2"

// 接続先。テストと画面確認では差し替えます。
var (
	ModrinthAPI  = "https://api.modrinth.com/v2"
	FabricMeta   = "https://meta.fabricmc.net/v2"
	QuiltMeta    = "https://meta.quiltmc.org/v3"
	NeoList      = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge"
	NeoMaven     = "https://maven.neoforged.net/releases/net/neoforged/neoforge"
	ForgePromos  = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
	ForgeMaven   = "https://maven.minecraftforge.net/net/minecraftforge/forge"
	AllowedHosts = map[string]bool{"cdn.modrinth.com": true, "github.com": true, "raw.githubusercontent.com": true, "gitlab.com": true}
	AllowHTTP    = false
)

var client = &http.Client{Timeout: 10 * time.Minute}

func get(ctx context.Context, u string) (*http.Response, error) {
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent())
		res, err := client.Do(req)
		if err != nil {
			if try < 2 && ctx.Err() == nil {
				time.Sleep(time.Second)
				continue
			}
			return nil, fmt.Errorf("%s につながりませんでした。ネット接続を確認してください", hostOf(u))
		}
		if res.StatusCode == 200 {
			return res, nil
		}
		res.Body.Close()
		if (res.StatusCode == 429 || res.StatusCode >= 500) && try < 3 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(2<<try) * time.Second):
			}
			continue
		}
		return nil, &StatusError{res.StatusCode, hostOf(u)}
	}
}

type StatusError struct {
	Code int
	Host string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s がエラーを返しました（%d）。時間をおいて試してください", e.Host, e.Code)
}
func isNotFound(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Code == 404
}
func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return p.Host
}
func getJSON(ctx context.Context, u string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := get(ctx, u)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 128<<20)).Decode(v); err != nil {
		return fmt.Errorf("%s の返事を読み取れませんでした", hostOf(u))
	}
	return nil
}

// ---- Modrinth ----

type Hit struct {
	ID          string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Icon        string   `json:"icon_url"`
	Downloads   int      `json:"downloads"`
	Categories  []string `json:"categories"`
	Kind        string   `json:"project_type"`
	Stars       int      `json:"stars"`
	Updated     string   `json:"updated"`
	Young       bool     `json:"young"` // 公開から間もないか、評価が少ない
	Cheat       bool     `json:"cheat"` // チート系の可能性
}
type File struct {
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Size     int64             `json:"size"`
	Hashes   map[string]string `json:"hashes"`
}
type Dep struct {
	VersionID string `json:"version_id"`
	ProjectID string `json:"project_id"`
	Type      string `json:"dependency_type"`
}
type Ver struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Number    string    `json:"version_number"`
	Game      []string  `json:"game_versions"`
	Loaders   []string  `json:"loaders"`
	Type      string    `json:"version_type"`
	Date      time.Time `json:"date_published"`
	Deps      []Dep     `json:"dependencies"`
	Files     []File    `json:"files"`
}

func (v *Ver) File() *File {
	for i := range v.Files {
		if v.Files[i].Primary {
			return &v.Files[i]
		}
	}
	if len(v.Files) > 0 {
		return &v.Files[0]
	}
	return nil
}

type Project struct {
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
	Icon  string `json:"icon_url"`
}

func q(v any) string { b, _ := json.Marshal(v); return url.QueryEscape(string(b)) }

var genreRe = regexp.MustCompile(`^[a-z-]+$`)

// Search の genre は配布サイトの分類名です。「shader」か「shader:分類」なら影パックを探します。
func Search(ctx context.Context, query, mc, loader, genre string, offset int) ([]Hit, int, error) {
	facets := [][]string{{"project_type:mod"}, {"client_side:required", "client_side:optional"}}
	cat, shader := strings.CutPrefix(genre, "shader")
	cat = strings.TrimPrefix(cat, ":")
	if shader {
		facets, loader = [][]string{{"project_type:shader"}}, "iris"
	}
	if cat == "map" { // 地図は配布サイトに分類がないので、言葉で探す
		query, cat = strings.TrimSpace(query+" map"), ""
	}
	if cat != "" {
		if !genreRe.MatchString(cat) {
			return nil, 0, errors.New("知らない系統です")
		}
		facets = append(facets, []string{"categories:" + cat})
	}
	if mc != "" {
		facets = append(facets, []string{"versions:" + mc})
	}
	switch loader {
	case "":
		facets = append(facets, []string{"categories:fabric", "categories:neoforge", "categories:forge"})
	case "quilt":
		facets = append(facets, []string{"categories:quilt", "categories:fabric"})
	default:
		facets = append(facets, []string{"categories:" + loader})
	}
	idx := "relevance"
	if query == "" {
		idx = "downloads"
	}
	var r struct {
		Hits  []Hit `json:"hits"`
		Total int   `json:"total_hits"`
	}
	u := fmt.Sprintf("%s/search?query=%s&index=%s&limit=20&offset=%d&facets=%s", ModrinthAPI, url.QueryEscape(query), idx, offset, q(facets))
	err := getJSON(ctx, u, &r)
	return r.Hits, r.Total, err
}

var (
	cacheMu  sync.Mutex
	verCache = map[string][]Ver{}
	gameList []string
	projs    = map[string]Project{}
)

func Versions(ctx context.Context, project string) ([]Ver, error) {
	cacheMu.Lock()
	c, ok := verCache[project]
	cacheMu.Unlock()
	if ok {
		return c, nil
	}
	if strings.HasPrefix(project, ghPrefix) {
		vs, err := ghVersions(ctx, project)
		if err == nil {
			cacheMu.Lock()
			verCache[project] = vs
			cacheMu.Unlock()
		}
		return vs, err
	}
	var vs []Ver
	if err := getJSON(ctx, ModrinthAPI+"/project/"+url.PathEscape(project)+"/version?include_changelog=false", &vs); err != nil {
		return nil, err
	}
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].Date.After(vs[j].Date) })
	cacheMu.Lock()
	verCache[project] = vs
	cacheMu.Unlock()
	return vs, nil
}

func Projects(ctx context.Context, ids []string) (map[string]Project, error) {
	out, need := map[string]Project{}, []string{}
	cacheMu.Lock()
	for _, id := range ids {
		if p, ok := projs[id]; ok {
			out[id] = p
		} else {
			need = append(need, id)
		}
	}
	cacheMu.Unlock()
	for len(need) > 0 {
		n := min(len(need), 100)
		var ps []Project
		if err := getJSON(ctx, ModrinthAPI+"/projects?ids="+q(need[:n]), &ps); err != nil {
			return out, err
		}
		cacheMu.Lock()
		for _, p := range ps {
			projs[p.ID] = p
			out[p.ID] = p
		}
		cacheMu.Unlock()
		need = need[n:]
	}
	return out, nil
}

// GameVersions は正式版のゲームバージョンを新しい順に返します。
func GameVersions(ctx context.Context) ([]string, error) {
	cacheMu.Lock()
	c := gameList
	cacheMu.Unlock()
	if c != nil {
		return c, nil
	}
	var t []struct {
		Version string    `json:"version"`
		Type    string    `json:"version_type"`
		Date    time.Time `json:"date"`
	}
	if err := getJSON(ctx, ModrinthAPI+"/tag/game_version", &t); err != nil {
		return nil, err
	}
	sort.SliceStable(t, func(i, j int) bool { return t[i].Date.After(t[j].Date) })
	for _, v := range t {
		if v.Type == "release" {
			c = append(c, v.Version)
		}
	}
	cacheMu.Lock()
	gameList = c
	cacheMu.Unlock()
	return c, nil
}

func ByHash(ctx context.Context, sha512hex string) (*Ver, error) {
	var v Ver
	err := getJSON(ctx, ModrinthAPI+"/version_file/"+sha512hex+"?algorithm=sha512", &v)
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// ---- ダウンロード ----

func checkURL(u string, hosts map[string]bool) error {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "https" && !AllowHTTP) || (hosts != nil && !hosts[p.Host]) {
		return fmt.Errorf("許可していない配布元です: %s", hostOf(u))
	}
	return nil
}

// Download は一時ファイルに落とし、ハッシュが合ったときだけ正式な名前にします。
func Download(ctx context.Context, u, dest string, hashes map[string]string) error {
	want512, want256, want1 := strings.ToLower(hashes["sha512"]), strings.ToLower(hashes["sha256"]), strings.ToLower(hashes["sha1"])
	if want512 == "" && want1 == "" && want256 == "" {
		return errors.New("照合用のハッシュがないため、ダウンロードを中止しました")
	}
	res, err := get(ctx, u)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".dl-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h5, h2, h1 := sha512.New(), sha256.New(), sha1.New()
	_, err = io.Copy(io.MultiWriter(tmp, h5, h2, h1), res.Body)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("%s のダウンロードが途中で止まりました", filepath.Base(dest))
	}
	bad := (want512 != "" && hex.EncodeToString(h5.Sum(nil)) != want512) ||
		(want256 != "" && hex.EncodeToString(h2.Sum(nil)) != want256) ||
		(want1 != "" && hex.EncodeToString(h1.Sum(nil)) != want1)
	if bad {
		return fmt.Errorf("%s の中身が配布元の情報と一致しません。壊れているか書き換えられている可能性があるため、導入しませんでした", filepath.Base(dest))
	}
	return os.Rename(tmp.Name(), dest)
}

func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, bytes.NewReader(b))
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ResetCache は覚えておいた検索結果を捨てます。
func ResetCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	ghMu.Lock()
	ghList, ghFound = map[string]ghResult{}, map[string]ghPage{}
	ghMu.Unlock()
	verCache, gameList, projs = map[string][]Ver{}, nil, map[string]Project{}
}
