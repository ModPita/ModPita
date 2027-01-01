package server

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"modpita/internal/core"
)

var jp = regexp.MustCompile(`[ぁ-んァ-ヶ一-龠]`)

// 画面に出る日本語が、どの言語のファイルにも必ずあることを確かめます。
func TestEveryMessageIsTranslated(t *testing.T) {
	texts := map[string]string{} // 文字列 → 場所
	files, _ := filepath.Glob("../core/*.go")
	for _, f := range append(files, "server.go") {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING && !strings.HasPrefix(l.Value, "`") {
				if s, _ := strconv.Unquote(l.Value); jp.MatchString(s) {
					texts[s] = f
				}
			}
			return true
		})
	}
	js, _ := os.ReadFile("web/app.js")
	src := regexp.MustCompile(`(?m)(^|\s)//.*$`).ReplaceAllString(string(js), "")
	for _, m := range regexp.MustCompile(`'((?:[^'\\\n]|\\.)*)'`).FindAllStringSubmatch(src, -1) {
		if jp.MatchString(m[1]) && !strings.ContainsAny(m[1], "`") {
			texts[m[1]] = "app.js"
		}
	}
	inner := map[string]bool{"別の種類": true, core.Author: true, "%s（%s）に %s が含まれていません": true, "2006年1月": true, " または ": true, "マイクラ MOD ": true, "MOD一覧": true,
		"$1 以上": true, "$1 以上 $2 未満": true, "$1 〜 $2": true, "$1 未満": true, "$1 系": true, "億回": true, "万回": true, "回": true}
	hole := regexp.MustCompile(`%[swdv]`)
	langs, _ := filepath.Glob("web/lang/*.json")
	if len(langs) < 3 {
		t.Fatal("翻訳ファイルがない")
	}
	var first map[string]string
	for _, lf := range langs {
		var d map[string]string
		b, _ := os.ReadFile(lf)
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(lf, err)
		}
		if first == nil {
			first = d
		}
		all := ""
		for k, v := range d {
			all += k + "\n"
			if _, ok := first[k]; !ok || len(d) != len(first) {
				t.Errorf("%s: 言語によって項目が違う: %s", lf, k)
			}
			for i := 0; i < strings.Count(k, "{}"); i++ {
				if !strings.Contains(v, "{"+strconv.Itoa(i)+"}") {
					t.Errorf("%s: 差し込みが足りない: %s", lf, k)
				}
			}
		}
		for s, f := range texts {
			if inner[s] || strings.HasPrefix(s, "https://") {
				continue
			}
			if !strings.Contains(all, hole.ReplaceAllString(s, "{}")) {
				t.Errorf("%s: 訳がない（%s）: %s", lf, f, s)
			}
		}
	}
}
