package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// 影パック（シェーダーパック）は mods ではなく shaderpacks に入れます。
// 動かすには Iris Shaders か、Forgeの場合は Oculus が必要です。

func engineSlug(loader string) string {
	if loader == "forge" {
		return "oculus"
	}
	return "iris"
}

// isShader は、MODローダー用の版が1つもなく、影パックとして配られているかを返します。
func isShader(vs []Ver) bool {
	found := false
	for _, v := range vs {
		for _, l := range v.Loaders {
			switch l {
			case "fabric", "forge", "neoforge", "quilt":
				return false
			case "iris", "optifine":
				found = true
			}
		}
	}
	return found
}

func safeZip(n string) (string, error) {
	n = badName.ReplaceAllString(n, "_")
	if n == "" || strings.HasPrefix(n, ".") || !strings.HasSuffix(strings.ToLower(n), ".zip") {
		return "", fmt.Errorf("影パックのファイル名が正しくありません: %s", n)
	}
	return n, nil
}

func (a *App) shaderDir(id string) string { return filepath.Join(a.gameDir(id), "shaderpacks") }

// syncShaders は、実際のフォルダーの中身と、選ばれている影パックに一覧を合わせます。
func (a *App) syncShaders(in *Instance) {
	es, _ := os.ReadDir(a.shaderDir(in.ID))
	size := map[string]int64{}
	for _, e := range es {
		if i, err := e.Info(); err == nil && e.Type().IsRegular() && strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			size[e.Name()] = i.Size()
		}
	}
	on := a.currentShader(in)
	out := []Mod{}
	for _, m := range in.Shaders {
		if _, ok := size[m.File]; ok {
			out = append(out, m)
			delete(size, m.File)
		}
	}
	for f, n := range size {
		out = append(out, Mod{File: f, Title: f[:len(f)-4], Size: n})
	}
	for i := range out {
		out[i].Enabled = out[i].File == on
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	in.Shaders = out
}

func (a *App) shaderConf(in *Instance) string {
	return filepath.Join(a.gameDir(in.ID), "config", engineSlug(in.Loader)+".properties")
}

var uniRe = regexp.MustCompile(`\\u[0-9A-Fa-f]{4}|\\.`)

func unprop(s string) string {
	return uniRe.ReplaceAllStringFunc(s, func(e string) string {
		if len(e) == 6 {
			n, _ := strconv.ParseUint(e[2:], 16, 16)
			return string(rune(n))
		}
		return e[1:]
	})
}
func prop(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '\\' || r == '#' || r == '!' || r == '=' || r == ':' || (r == ' ' && i == 0):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r > 0xffff:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04X\u%04X`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		case r > 126:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (a *App) currentShader(in *Instance) string {
	b, _ := os.ReadFile(a.shaderConf(in))
	pack, on := "", true
	for _, l := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		switch strings.TrimSpace(k) {
		case "shaderPack":
			pack = unprop(strings.TrimSpace(v))
		case "enableShaders":
			on = strings.TrimSpace(v) != "false"
		}
	}
	if !on {
		return ""
	}
	return pack
}

// useShader は、ほかの設定を残したまま、起動時に使う影パックだけを書き換えます。空なら影をオフにします。
func (a *App) useShader(in *Instance, file string) error {
	p := a.shaderConf(in)
	b, _ := os.ReadFile(p)
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		k, _, _ := strings.Cut(strings.TrimSpace(l), "=")
		k = strings.TrimSpace(k)
		if l == "" || k == "enableShaders" || (k == "shaderPack" && file != "") {
			continue
		}
		out = append(out, l)
	}
	if file != "" {
		out = append(out, "shaderPack="+prop(file))
	}
	out = append(out, fmt.Sprintf("enableShaders=%t", file != ""), "")
	return writeAtomic(p, []byte(strings.Join(out, "\n")))
}

func (a *App) UseShader(id, file string) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	if file != "" && !slices.ContainsFunc(in.Shaders, func(m Mod) bool { return m.File == file }) {
		return nil, errors.New("その影パックは見つかりませんでした")
	}
	if err := a.useShader(in, file); err != nil {
		return nil, errors.New("切り替えられませんでした。マイクラを終了してから試してください")
	}
	a.syncShaders(in)
	return in, nil
}

func (a *App) RemoveShader(id, file string) (*Instance, error) {
	in, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(in.Shaders, func(m Mod) bool { return m.File == file })
	if i < 0 {
		return in, nil
	}
	if in.Shaders[i].Enabled {
		if err := a.useShader(in, ""); err != nil {
			return nil, err
		}
	}
	if err := os.Remove(filepath.Join(a.shaderDir(id), in.Shaders[i].File)); err != nil {
		return nil, errors.New("外せませんでした。マイクラを終了してから試してください")
	}
	in.Shaders = slices.Delete(in.Shaders, i, i+1)
	return in, a.save(in)
}
