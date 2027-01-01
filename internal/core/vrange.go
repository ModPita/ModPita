package core

import (
	"regexp"
	"strconv"
	"strings"
)

// バージョン範囲の判定。読み取れない書き方は known=false にして、誤った警告を出さないようにします。

var numRe = regexp.MustCompile(`^v?(\d+(?:\.\d+)*)(.*)$`)

func parseV(s string) (n []int, pre bool, ok bool) {
	m := numRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil, false, false
	}
	for _, p := range strings.Split(m[1], ".") {
		x, err := strconv.Atoi(p)
		if err != nil {
			return nil, false, false
		}
		n = append(n, x)
	}
	if m[2] != "" && m[2][0] != '-' && m[2][0] != '+' {
		return nil, false, false
	}
	return n, strings.HasPrefix(m[2], "-"), true
}
func at(n []int, i int) int {
	if i < len(n) {
		return n[i]
	}
	return 0
}
func cmpV(a []int, ap bool, b []int, bp bool) int {
	for i := 0; i < max(len(a), len(b)); i++ {
		if d := at(a, i) - at(b, i); d != 0 {
			return d
		}
	}
	if ap == bp {
		return 0
	}
	if ap {
		return -1
	}
	return 1
}

// fabricMatch は fabric.mod.json 形式（">=1.21 <1.22"、"~1.21.1"、"1.21.x" など）。
func fabricMatch(ver, expr string) (match, known bool) {
	expr = strings.TrimSpace(expr)
	if expr == "*" || expr == "" {
		return true, true
	}
	v, vp, ok := parseV(ver)
	if !ok {
		return false, false
	}
	for _, t := range strings.Fields(expr) {
		op := strings.TrimRight(t, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.-+*_")
		rest := t[len(op):]
		if rest == "" {
			return false, false
		}
		if w := strings.TrimRight(rest, "xX*"); w != rest && strings.HasSuffix(w, ".") {
			b, _, ok := parseV(strings.TrimSuffix(w, "."))
			if !ok || (op != "" && op != "=") {
				return false, false
			}
			for i := range b {
				if at(v, i) != b[i] {
					return false, true
				}
			}
			continue
		}
		b, bp, ok := parseV(strings.TrimSuffix(rest, "-"))
		if !ok {
			return false, false
		}
		bp = bp || strings.HasSuffix(rest, "-")
		c := cmpV(v, vp, b, bp)
		var r bool
		switch op {
		case "", "=":
			r = c == 0
		case ">=":
			r = c >= 0
		case ">":
			r = c > 0
		case "<=":
			r = c <= 0
		case "<":
			r = c < 0
		case "~":
			r = c >= 0 && at(v, 0) == at(b, 0) && at(v, 1) == at(b, 1)
		case "^":
			r = c >= 0 && at(v, 0) == at(b, 0)
		default:
			return false, false
		}
		if !r {
			return false, true
		}
	}
	return true, true
}

// mavenMatch は mods.toml 形式（"[1.21.1,1.22)" など）。
func mavenMatch(ver, expr string) (match, known bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "*" {
		return true, true
	}
	v, vp, ok := parseV(ver)
	if !ok {
		return false, false
	}
	if expr[0] != '[' && expr[0] != '(' {
		return true, true // 「推奨」の意味なので常に可
	}
	for expr != "" {
		end := strings.IndexAny(expr, "])")
		if end < 0 || (expr[0] != '[' && expr[0] != '(') {
			return false, false
		}
		lo, hi, two := strings.Cut(expr[1:end], ",")
		if !two {
			hi = lo
		}
		in := true
		if lo = strings.TrimSpace(lo); lo != "" {
			b, bp, ok := parseV(lo)
			if !ok {
				return false, false
			}
			c := cmpV(v, vp, b, bp)
			in = c > 0 || (c == 0 && expr[0] == '[')
		}
		if hi = strings.TrimSpace(hi); hi != "" {
			b, bp, ok := parseV(hi)
			if !ok {
				return false, false
			}
			c := cmpV(v, vp, b, bp)
			in = in && (c < 0 || (c == 0 && expr[end] == ']'))
		}
		if in {
			return true, true
		}
		expr = strings.TrimLeft(expr[end+1:], ", ")
	}
	return false, true
}
