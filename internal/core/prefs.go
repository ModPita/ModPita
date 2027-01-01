package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

type prefs struct {
	Lang string `json:"lang"`
	Raw  bool   `json:"raw"` // MODの説明を翻訳せず、原文のまま出す
}

var langRe = regexp.MustCompile(`^[a-z]{2}$`)

func (a *App) prefsPath() string { return filepath.Join(a.Data, "settings.json") }

func (a *App) prefs() prefs {
	var p prefs
	b, _ := os.ReadFile(a.prefsPath())
	if json.Unmarshal(b, &p) != nil {
		return prefs{}
	}
	if !langRe.MatchString(p.Lang) {
		p.Lang = ""
	}
	return p
}

func (a *App) savePrefs(p prefs) error {
	b, _ := json.Marshal(p)
	return writeAtomic(a.prefsPath(), b)
}

// Lang は選ばれている表示言語です。まだ選ばれていなければ空です。
func (a *App) Lang() string { return a.prefs().Lang }

// Auto は、MODの説明を表示言語に翻訳するかどうかです。やめるまではオンです。
func (a *App) Auto() bool { return !a.prefs().Raw }

func (a *App) SetAuto(on bool) error {
	p := a.prefs()
	p.Raw = !on
	return a.savePrefs(p)
}

func (a *App) SetLang(l string) error {
	if !langRe.MatchString(l) {
		return errors.New("知らない操作です")
	}
	p := a.prefs()
	p.Lang = l
	return a.savePrefs(p)
}
