package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// GitHubのMODは「gh:作者/名前」という番号で、Modrinthのプロジェクトと同じように扱います。
// 対応バージョンはファイル名から読み、入れる直前に中身でもう一度確かめます。

const ghPrefix = "gh:"

var GitHubAPI = "https://api.github.com"

type Asset struct {
	Release string `json:"release"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Size    int64  `json:"size"`
	digest  string
	pre     bool
	date    time.Time
}
type ghResult struct {
	at     time.Time
	assets []Asset
}
type ghPage struct {
	at    time.Time
	hits  []Hit
	total int
}

var (
	ghRe    = regexp.MustCompile(`^https?://(?:www\.)?github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9._-]+)`)
	ghIDRe  = regexp.MustCompile(`^gh:([A-Za-z0-9-]+)/([A-Za-z0-9._-]+)$`)
	ghMu    sync.Mutex
	ghList  = map[string]ghResult{} // 作者/名前 → 公開ファイル
	ghFound = map[string]ghPage{}   // 検索結果
	ghGot   = map[string]string{}   // ファイルURL → 預かり番号
)

const ghKeep = 15 * time.Minute // 回数制限が厳しいので、しばらく覚えておく

func ghError(err error) error {
	var se *StatusError
	if errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusTooManyRequests) {
		return errors.New("GitHubの回数制限に達しました。検索は1分、ファイルの確認は最大1時間ほど待つと、また使えます")
	}
	if isNotFound(err) {
		return errors.New("そのGitHubのページは見つかりませんでした")
	}
	return err
}

type ghRepo struct {
	Full  string `json:"full_name"`
	Name  string `json:"name"`
	Owner struct {
		Login  string `json:"login"`
		Avatar string `json:"avatar_url"`
	} `json:"owner"`
	Desc    string    `json:"description"`
	Stars   int       `json:"stargazers_count"`
	Created time.Time `json:"created_at"`
	Pushed  time.Time `json:"pushed_at"`
	Topics  []string  `json:"topics"`
}

var cheatRe = regexp.MustCompile(`(?i)\b(?:hack(?:ed)?[- ]?client|cheats?|hacks?|x-?ray|kill-?aura|anarchy)\b`)

func (r ghRepo) hit() Hit {
	cheat := cheatRe.MatchString(r.Desc + " " + strings.Join(r.Topics, " "))
	for _, t := range r.Topics {
		cheat = cheat || t == "utility-mod"
	}
	return Hit{ID: ghPrefix + r.Full, Title: r.Name, Description: r.Desc, Author: r.Owner.Login, Icon: r.Owner.Avatar, Kind: "mod", Categories: []string{},
		Stars: r.Stars, Updated: r.Pushed.Format("2006年1月"), Young: r.Stars < 20 || time.Since(r.Created) < 60*24*time.Hour, Cheat: cheat}
}

// GitHubSearch は、言葉があればマイクラ関係から探し、なければ人気順に並べます。URLならそのページだけを返します。
func GitHubSearch(ctx context.Context, query string, offset int) ([]Hit, int, error) {
	query = strings.TrimSpace(query)
	if m := ghRe.FindStringSubmatch(query); m != nil {
		var r ghRepo
		if err := getJSON(ctx, fmt.Sprintf("%s/repos/%s/%s", GitHubAPI, m[1], strings.TrimSuffix(m[2], ".git")), &r); err != nil {
			return nil, 0, ghError(err)
		}
		return []Hit{r.hit()}, 1, nil
	}
	if r := []rune(query); len(r) > 100 {
		query = string(r[:100])
	}
	qs, sortBy := "topic:minecraft-mod", "&sort=stars"
	if query != "" {
		// 検索の命令として読まれる記号は、ただの空白にします。
		word := strings.Join(strings.FieldsFunc(query, func(r rune) bool { return strings.ContainsRune(`:"<>()`, r) || r == ' ' || r == '　' }), " ")
		qs, sortBy = word+" minecraft in:name,description,topics,readme", ""
	}
	const per = 20
	key := fmt.Sprintf("%s|%d", qs, offset/per+1)
	ghMu.Lock()
	c, ok := ghFound[key]
	ghMu.Unlock()
	if ok && time.Since(c.at) < ghKeep {
		return c.hits, c.total, nil
	}
	var r struct {
		Total int      `json:"total_count"`
		Items []ghRepo `json:"items"`
	}
	if err := getJSON(ctx, fmt.Sprintf("%s/search/repositories?q=%s%s&per_page=%d&page=%d", GitHubAPI, url.QueryEscape(qs), sortBy, per, offset/per+1), &r); err != nil {
		return nil, 0, ghError(err)
	}
	c = ghPage{time.Now(), []Hit{}, min(r.Total, 1000)}
	for _, i := range r.Items {
		c.hits = append(c.hits, i.hit())
	}
	ghMu.Lock()
	ghFound[key] = c
	ghMu.Unlock()
	return c.hits, c.total, nil
}

func ghAssets(ctx context.Context, repo string) ([]Asset, error) {
	ghMu.Lock()
	c, ok := ghList[repo]
	ghMu.Unlock()
	if ok && time.Since(c.at) < ghKeep {
		return c.assets, nil
	}
	var rs []struct {
		Tag    string    `json:"tag_name"`
		Draft  bool      `json:"draft"`
		Pre    bool      `json:"prerelease"`
		Date   time.Time `json:"published_at"`
		Assets []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
			URL    string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := getJSON(ctx, fmt.Sprintf("%s/repos/%s/releases?per_page=100", GitHubAPI, repo), &rs); err != nil {
		return nil, ghError(err)
	}
	out := []Asset{}
	for _, r := range rs {
		for _, a := range r.Assets {
			if r.Draft || !strings.HasSuffix(strings.ToLower(a.Name), ".jar") || extraJar.MatchString(a.Name) {
				continue
			}
			out = append(out, Asset{Release: r.Tag, Name: a.Name, URL: a.URL, Size: a.Size, digest: strings.TrimPrefix(a.Digest, "sha256:"), pre: r.Pre, date: r.Date})
		}
	}
	if rest := slices.DeleteFunc(slices.Clone(out), func(a Asset) bool { return serverJar.MatchString(a.Name) }); len(rest) > 0 {
		out = rest
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].date.Equal(out[j].date) {
			return out[i].date.After(out[j].date)
		}
		return len(out[i].Name) < len(out[j].Name) // 同じ公開分では、余計な言葉の付かないものを優先
	})
	ghMu.Lock()
	ghList[repo] = ghResult{time.Now(), out}
	ghMu.Unlock()
	return out, nil
}

// 開発者向けの、遊ぶときには使わないファイル
var extraJar = regexp.MustCompile(`(?i)[-_.+](?:sources?|dev|javadoc|api|slim|deobf|shadow)\.jar$`)

// サーバー用など。ほかにファイルがあるときだけ除きます（MODの名前かもしれないため）
var serverJar = regexp.MustCompile(`(?i)[-_.](?:installer|server|bukkit|spigot|paper|velocity|bungee(?:cord)?)[-_.]`)

func repoOf(page string) (string, error) {
	m := ghRe.FindStringSubmatch(page)
	if m == nil {
		return "", errors.New("GitHubのURLを読み取れませんでした")
	}
	return m[1] + "/" + strings.TrimSuffix(m[2], ".git"), nil
}

func GitHubFiles(ctx context.Context, page string) ([]Asset, error) {
	repo, err := repoOf(page)
	if err != nil {
		return nil, err
	}
	return ghAssets(ctx, repo)
}

// GitHubGet は、そのページの一覧に本当に載っているファイルだけを取り込みます。
func GitHubGet(ctx context.Context, page, file string) ([]*Staged, error) {
	repo, err := repoOf(page)
	if err != nil {
		return nil, err
	}
	as, err := ghAssets(ctx, repo)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(as, func(a Asset) bool { return a.URL == file })
	if i < 0 {
		return nil, errors.New("ファイルが見つかりませんでした")
	}
	s, err := ghStage(ctx, repo, as[i])
	if err != nil {
		return nil, err
	}
	return []*Staged{s}, nil
}

func ghStage(ctx context.Context, repo string, a Asset) (*Staged, error) {
	ghMu.Lock()
	key := ghGot[a.URL]
	ghMu.Unlock()
	if s := staged(key); s != nil {
		return s, nil
	}
	if err := checkURL(a.URL, AllowedHosts); err != nil {
		return nil, err
	}
	if a.Size > 512<<20 {
		return nil, errors.New("ファイルが大きすぎます")
	}
	var b []byte
	if a.digest != "" {
		dir, err := os.MkdirTemp("", "modpita-gh-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		p := filepath.Join(dir, "x.jar")
		if err := Download(ctx, a.URL, p, map[string]string{"sha256": a.digest}); err != nil {
			return nil, err
		}
		if b, err = os.ReadFile(p); err != nil {
			return nil, err
		}
	} else { // 古い公開分には照合値がないため、大きさで途中切れだけを確かめます
		res, err := get(ctx, a.URL)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if b, err = io.ReadAll(io.LimitReader(res.Body, a.Size+1)); err != nil || int64(len(b)) != a.Size {
			return nil, errors.New("ダウンロードが途中で止まりました。もう一度試してください")
		}
	}
	s, err := stageJar(ctx, a.Name, b, a.URL)
	if err != nil {
		return nil, err
	}
	stageMu.Lock()
	s.repo, s.url = repo, a.URL
	stageMu.Unlock()
	ghMu.Lock()
	ghGot[a.URL] = s.Key
	ghMu.Unlock()
	return s, nil
}

// ---- ファイル名から対応バージョンを読む ----

var wildToken = regexp.MustCompile(`^(?:[mM][cC])?((?:1|2[6-9])\.\d{1,2})\.[xX]$`)

func nameGames(s string, games []string) []string {
	var sure, maybe []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("-_+ []()/,~", r) }) {
		p = strings.TrimSuffix(p, ".jar")
		hit := []string{}
		if m := wildToken.FindStringSubmatch(p); m != nil {
			for _, g := range games {
				if g == m[1] || strings.HasPrefix(g, m[1]+".") {
					hit = append(hit, g)
				}
			}
		} else if m := gameToken.FindStringSubmatch(p); m != nil && slices.Contains(games, m[1]) {
			if n := versionNums(m[1]); n[0] > 1 || n[1] >= 5 {
				hit = append(hit, m[1])
			}
		}
		if strings.HasPrefix(strings.ToLower(p), "mc") {
			sure = append(sure, hit...)
		} else {
			maybe = append(maybe, hit...)
		}
	}
	if len(sure) > 0 {
		return sure
	}
	return maybe
}

func nameLoaders(s string) []string {
	s = strings.ToLower(s)
	out := []string{}
	if strings.Contains(s, "neoforge") {
		out = append(out, "neoforge")
		s = strings.ReplaceAll(s, "neoforge", "")
	}
	for _, l := range []string{"fabric", "forge", "quilt"} {
		if strings.Contains(s, l) {
			out = append(out, l)
		}
	}
	return out
}

// ghVersions は公開ファイルを、Modrinthの版と同じ形にそろえます。
// ファイル名だけで分からないときは、新しいものを少しだけ落として中身を読みます。
func ghVersions(ctx context.Context, id string) ([]Ver, error) {
	m := ghIDRe.FindStringSubmatch(id)
	if m == nil {
		return nil, errors.New("GitHubのMODの指定が正しくありません")
	}
	repo := m[1] + "/" + m[2]
	as, err := ghAssets(ctx, repo)
	if err != nil {
		return nil, err
	}
	if len(as) == 0 {
		return nil, fmt.Errorf("「%s」のGitHubには、ダウンロードできるMODのファイルがありません。ページを開いて、別の配布先が案内されていないか確かめてください", m[2])
	}
	games, err := GameVersions(ctx)
	if err != nil {
		return nil, err
	}
	out := []Ver{}
	var common []string // 中身を読んで分かった、このMODのローダー
	agreed, looks := true, 0
	for _, a := range as {
		gs, ls := nameGames(a.Name, games), nameLoaders(a.Name)
		if len(gs) == 0 {
			gs = nameGames(a.Release, games)
		}
		if len(ls) == 0 {
			ls = nameLoaders(a.Release)
		}
		if len(ls) == 0 {
			ls = nameLoaders(m[2])
		}
		if (len(gs) == 0 || (len(ls) == 0 && common == nil)) && looks < 3 && a.Size < 60<<20 {
			looks++
			s, err := ghStage(ctx, repo, a)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err == nil && len(s.Loaders) > 0 {
				ls = s.Loaders
				if common != nil && !slices.Equal(common, ls) {
					agreed = false
				}
				common = ls
				if len(gs) == 0 {
					for _, g := range games {
						for _, l := range ls {
							if ok, unknown := s.fit(g, l); ok && !unknown && !slices.Contains(gs, g) {
								gs = append(gs, g)
							}
						}
					}
				}
			}
		}
		if len(ls) == 0 && agreed {
			ls = common
		}
		if len(gs) == 0 || len(ls) == 0 {
			continue
		}
		t := "release"
		if a.pre {
			t = "beta"
		}
		out = append(out, Ver{ID: a.URL, ProjectID: id, Number: a.Release, Game: gs, Loaders: ls, Type: t, Date: a.date,
			Files: []File{{URL: a.URL, Filename: a.Name, Primary: true, Size: a.Size}}})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("「%s」は、どのバージョン用か自動で判断できませんでした。「ほかのサイトから入れる」にURLを貼ると、ファイルを自分で選べます", m[2])
	}
	return out, nil
}

// ghResolve は、その組み合わせに合うファイルを落とし、中身が本当に合うものを返します（なければ nil）。
func ghResolve(ctx context.Context, id, mc, loader string) (*Staged, error) {
	vs, err := Versions(ctx, id)
	if err != nil {
		return nil, err
	}
	fit := []Ver{}
	for _, v := range vs {
		if fits(&v, mc, loader) {
			fit = append(fit, v)
		}
	}
	sort.SliceStable(fit, func(i, j int) bool { return fit[i].Type == "release" && fit[j].Type != "release" })
	as, err := ghAssets(ctx, strings.TrimPrefix(id, ghPrefix))
	if err != nil {
		return nil, err
	}
	for _, v := range fit[:min(len(fit), 4)] {
		i := slices.IndexFunc(as, func(a Asset) bool { return a.URL == v.ID })
		if i < 0 {
			continue
		}
		s, err := ghStage(ctx, strings.TrimPrefix(id, ghPrefix), as[i])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path.Base(id), err)
		}
		if ok, _ := s.fit(mc, loader); ok && len(s.Loaders) > 0 {
			return s, nil
		}
	}
	return nil, nil
}
