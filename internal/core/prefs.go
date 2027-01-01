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
}

var langRe = regexp.MustCompile(`^[a-z]{2}$`)

func (a *App) prefsPath() string { return filepath.Join(a.Data, "settings.json") }

// Lang は選ばれている表示言語です。まだ選ばれていなければ空です。
func (a *App) Lang() string {
	var p prefs
	b, _ := os.ReadFile(a.prefsPath())
	if json.Unmarshal(b, &p) != nil || !langRe.MatchString(p.Lang) {
		return ""
	}
	return p.Lang
}

func (a *App) SetLang(l string) error {
	if !langRe.MatchString(l) {
		return errors.New("知らない操作です")
	}
	b, _ := json.Marshal(prefs{l})
	return writeAtomic(a.prefsPath(), b)
}
