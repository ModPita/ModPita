package core

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
)

type Need struct {
	ID    string
	Range string
}

// JarInfo は jar の中の説明ファイルから読み取った情報です。
type JarInfo struct {
	ID, Name, Version string
	Loaders           []string
	MCRange           map[string][]string // ローダーごとの対応ゲームバージョン（どれか1つに合えばよい）
	Needs             map[string][]Need
	Breaks            []Need // Fabric/Quilt のみ
	Provides          map[string]string
	Packages          map[string]bool
}

func readZip(f *zip.File, limit int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("大きすぎるファイルです")
	}
	return b, err
}

func ReadJar(b []byte) (*JarInfo, error) { return readJar(b, 0) }

func readJar(b []byte, depth int) (*JarInfo, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errors.New("ファイルが壊れているか、jarファイルではありません")
	}
	j := &JarInfo{MCRange: map[string][]string{}, Needs: map[string][]Need{}, Provides: map[string]string{}, Packages: map[string]bool{}}
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, ".class") {
			if f.Name == "optifine/Installer.class" { // OptiFineには説明ファイルがない
				j.addLoader("forge")
				j.set("optifine", "OptiFine", "")
			}
			j.Packages[strings.ReplaceAll(path.Dir(f.Name), "/", ".")] = true
			continue
		}
		switch f.Name {
		case "fabric.mod.json":
			if d, err := readZip(f, 4<<20); err == nil {
				j.fabric(d)
			}
		case "quilt.mod.json":
			if d, err := readZip(f, 4<<20); err == nil {
				j.quilt(d)
			}
		case "META-INF/mods.toml":
			if d, err := readZip(f, 4<<20); err == nil {
				j.toml(string(d), "forge")
			}
		case "META-INF/neoforge.mods.toml":
			if d, err := readZip(f, 4<<20); err == nil {
				j.toml(string(d), "neoforge")
			}
		case "mcmod.info":
			if d, err := readZip(f, 4<<20); err == nil {
				j.mcmod(d)
			}
		}
		if depth < 3 && strings.HasSuffix(f.Name, ".jar") && (strings.HasPrefix(f.Name, "META-INF/jar") || strings.HasPrefix(f.Name, "META-INF/jars/")) {
			if d, err := readZip(f, 64<<20); err == nil {
				if in, err := readJar(d, depth+1); err == nil {
					for k, v := range in.Provides {
						if _, ok := j.Provides[k]; !ok {
							j.Provides[k] = v
						}
					}
				}
			}
		}
	}
	return j, nil
}

// mcmod は古いForge（1.12.2まで）の説明ファイルです。
func (j *JarInfo) mcmod(b []byte) {
	j.addLoader("forge")
	type ent struct{ ModID, Name, Version, MCVersion string }
	var es []ent
	if looseJSON(b, &es) != nil {
		var w struct{ ModList []ent }
		if looseJSON(b, &w) != nil {
			return
		}
		es = w.ModList
	}
	for _, e := range es {
		if e.ModID == "" {
			continue
		}
		j.set(e.ModID, e.Name, e.Version)
		if r := mcRangeOf(e.MCVersion); r != "" && len(j.MCRange["forge"]) == 0 {
			j.MCRange["forge"] = []string{r}
		}
	}
}
func (j *JarInfo) addLoader(l string) {
	for _, x := range j.Loaders {
		if x == l {
			return
		}
	}
	j.Loaders = append(j.Loaders, l)
}
func (j *JarInfo) set(id, name, ver string) {
	if j.ID == "" {
		j.ID, j.Name, j.Version = id, name, ver
	}
	j.Provides[id] = ver
}

// 制作者のJSONには文字列内の生の改行が混ざることがあるため、空白に直してから読みます。
func looseJSON(b []byte, v any) error {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if json.Unmarshal(b, v) == nil {
		return nil
	}
	out, in, esc := make([]byte, 0, len(b)), false, false
	for _, c := range b {
		if in && !esc && c < 0x20 {
			c = ' '
		}
		if c == '"' && !esc {
			in = !in
		}
		esc = in && c == '\\' && !esc
		out = append(out, c)
	}
	return json.Unmarshal(out, v)
}
func ranges(r json.RawMessage) []string {
	var s string
	if json.Unmarshal(r, &s) == nil {
		return []string{s}
	}
	var a []string
	json.Unmarshal(r, &a)
	return a
}
func (j *JarInfo) fabric(b []byte) {
	j.addLoader("fabric")
	var m struct {
		ID, Name, Version string
		Provides          []string
		Depends, Breaks   map[string]json.RawMessage
	}
	if looseJSON(b, &m) != nil || m.ID == "" {
		return
	}
	j.set(m.ID, m.Name, m.Version)
	for _, p := range m.Provides {
		j.Provides[p] = m.Version
	}
	for id, r := range m.Depends {
		if id == "minecraft" {
			j.MCRange["fabric"] = ranges(r)
		} else {
			j.Needs["fabric"] = append(j.Needs["fabric"], Need{id, strings.Join(ranges(r), " || ")})
		}
	}
	for id, r := range m.Breaks {
		for _, x := range ranges(r) {
			j.Breaks = append(j.Breaks, Need{id, x})
		}
	}
}
func (j *JarInfo) quilt(b []byte) {
	j.addLoader("quilt")
	var m struct {
		L struct {
			ID, Version string
			Metadata    struct{ Name string }
		} `json:"quilt_loader"`
	}
	if looseJSON(b, &m) == nil && m.L.ID != "" {
		j.set(m.L.ID, m.L.Metadata.Name, m.L.Version)
	}
}

var (
	kvRe  = regexp.MustCompile(`^\s*"?([A-Za-z_]+)"?\s*=\s*(.+?)\s*$`)
	depRe = regexp.MustCompile(`^\[\[\s*dependencies\.?"?([^"\]]*)"?\s*\]\]`)
	strRe = regexp.MustCompile(`^(?:"([^"]*)"|'([^']*)')`)
)

// toml は mods.toml の必要な項目だけを読む小さな読み取り器です。
func (j *JarInfo) toml(s, loader string) {
	j.addLoader(loader)
	section := ""
	var cur map[string]string
	flush := func() {
		if cur == nil {
			return
		}
		switch section {
		case "mods":
			if cur["modId"] != "" {
				j.set(cur["modId"], cur["displayName"], cur["version"])
			}
		case "dep":
			req := cur["mandatory"] == "true" || (cur["mandatory"] == "" && (cur["type"] == "" || strings.EqualFold(cur["type"], "required")))
			if cur["modId"] == "" || !req || strings.EqualFold(cur["side"], "SERVER") {
				break
			}
			if cur["modId"] == "minecraft" {
				j.MCRange[loader] = []string{cur["versionRange"]}
			} else {
				j.Needs[loader] = append(j.Needs[loader], Need{cur["modId"], cur["versionRange"]})
			}
		}
		cur = nil
	}
	multi := ""
	for _, line := range strings.Split(s, "\n") {
		if multi != "" {
			if strings.Contains(line, multi) {
				multi = ""
			}
			continue
		}
		t := strings.TrimSpace(line)
		if t == "" || t[0] == '#' {
			continue
		}
		if t[0] == '[' {
			flush()
			switch {
			case strings.HasPrefix(t, "[[mods]]"):
				section, cur = "mods", map[string]string{}
			case depRe.MatchString(t):
				section, cur = "dep", map[string]string{}
			default:
				section = ""
			}
			continue
		}
		m := kvRe.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		skip := false
		for _, d := range []string{`"""`, `'''`} {
			if strings.HasPrefix(m[2], d) {
				skip = true
				if !strings.Contains(m[2][3:], d) {
					multi = d
				}
			}
		}
		if skip || cur == nil {
			continue
		}
		val := m[2]
		if q := strRe.FindStringSubmatch(val); q != nil {
			val = q[1] + q[2]
		} else {
			val = strings.TrimSpace(strings.SplitN(val, "#", 2)[0])
		}
		cur[m[1]] = val
	}
	flush()
}

func (j *JarInfo) Runs(loader string) bool {
	for _, l := range j.Loaders {
		if l == loader || (loader == "quilt" && l == "fabric") {
			return true
		}
	}
	return false
}
func (j *JarInfo) key(loader string) string {
	if loader == "quilt" {
		return "fabric"
	}
	return loader
}

// FitsMC は「明らかに合わない」ときだけ false を返します。
func (j *JarInfo) FitsMC(mc, loader string) bool {
	rs := j.MCRange[j.key(loader)]
	if len(rs) == 0 {
		return true
	}
	for _, r := range rs {
		var m, k bool
		if j.key(loader) == "fabric" {
			m, k = fabricMatch(mc, r)
		} else {
			m, k = mavenMatch(mc, r)
		}
		if m || !k {
			return true
		}
	}
	return false
}
