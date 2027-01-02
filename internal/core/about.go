package core

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// 公開する人の情報。変えるときは、ここだけを書き換えます。
const (
	Author  = "みすみ。"
	Contact = "modpita.support@proton.me" // 連絡先のメールアドレス。空の間は画面に出ません
	Repo    = "ModPita/ModPita"           // GitHubの「アカウント名/ModPita」。空の間は更新の確認などが出ません
)

type About struct {
	Version string `json:"version"`
	Author  string `json:"author"`
	Contact string `json:"contact"`
	Repo    string `json:"repo"`
	Data    string `json:"data"`
}

func (a *App) About() About { return About{Version, Author, Contact, Repo, a.Data} }

func userAgent() string {
	for _, c := range []string{Contact, Repo} {
		if c != "" {
			return "modpita/" + Version + " (" + c + ")"
		}
	}
	return "modpita/" + Version
}

type Update struct {
	Version string `json:"version"` // 新しい版がなければ空
	URL     string `json:"url"`
	file    string // ZIPの場所
	sum     string // GitHubが示す照合用の値（sha256）
}

// CheckUpdate は、利用者がボタンを押したときだけ呼びます。勝手には確認しません。
func CheckUpdate(ctx context.Context, repo string) (*Update, error) {
	if repo == "" {
		return nil, errors.New("知らない操作です")
	}
	var rs []struct {
		Tag   string `json:"tag_name"`
		Draft bool   `json:"draft"`
		Files []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
			URL    string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := getJSON(ctx, GitHubAPI+"/repos/"+repo+"/releases?per_page=20", &rs); err != nil {
		return nil, ghError(err)
	}
	now, _, _ := parseV(Version)
	u := &Update{}
	for _, r := range rs {
		v, _, ok := parseV(r.Tag)
		if ok && !r.Draft && cmpV(v, false, now, false) > 0 {
			now = v
			u.Version, u.URL = strings.TrimPrefix(r.Tag, "v"), "https://github.com/"+repo+"/releases"
			u.file, u.sum = "", ""
			for _, f := range r.Files {
				if s, ok := strings.CutPrefix(f.Digest, "sha256:"); ok && f.Name == updateZip {
					u.file, u.sum = f.URL, s
				}
			}
		}
	}
	return u, nil
}

// Report は不具合の報告に貼る文章です。構成の名前やフォルダーの場所など、個人が分かるものは入れません。
func (a *App) Report(id string) (string, error) {
	in, err := a.Load(id)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "ModPita %s (%s/%s)\nMinecraft %s / %s %s / %dGB\n", Version, runtime.GOOS, runtime.GOARCH, in.MC, LoaderName(in.Loader), in.LoaderVersion, in.Memory)
	list := func(name string, ms []Mod) {
		if len(ms) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s (%d)\n", name, len(ms))
		for _, m := range ms {
			mark := "on "
			if !m.Enabled {
				mark = "off"
			}
			fmt.Fprintf(&b, "- [%s] %s\n", mark, m.File)
		}
	}
	list("Mods", in.Mods)
	list("Shader packs", in.Shaders)
	return b.String(), nil
}
