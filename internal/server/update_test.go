package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"modpita/internal/core"
	"modpita/internal/fake"
)

// 更新を本物のプロセスで確かめるため、このテストのexe自身をアプリとして動かします。
func TestMain(m *testing.M) {
	d := os.Getenv("MODPITA_TEST_APP")
	if d == "" {
		os.Exit(m.Run())
	}
	exe, _ := os.Executable()
	b, _ := os.ReadFile(exe)
	if bytes.HasSuffix(b, []byte("BROKEN")) {
		os.Exit(1)
	}
	next := append(b, os.Getenv("MODPITA_TEST_TAIL")...)
	fake.AppExe = next
	os.WriteFile(filepath.Join(d, "pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)
	fake.Start(nil)
	Run(&core.App{Data: filepath.Join(d, "data"), MC: filepath.Join(d, "mc"), Running: func() bool { return false }}, func(u string) {
		os.WriteFile(filepath.Join(d, "url.tmp"), []byte(u), 0o644)
		os.Rename(filepath.Join(d, "url.tmp"), filepath.Join(d, "url"))
	})
}

func TestSelfUpdateSwapsTheRunningApp(t *testing.T) {
	for _, tail := range []string{"NEWER", "BROKEN"} {
		t.Run(tail, func(t *testing.T) {
			d := t.TempDir()
			me, _ := os.Executable()
			orig, _ := os.ReadFile(me)
			exe := filepath.Join(d, "モドピタ (1).exe") // 名前を変えて使っている人もいる
			if err := os.WriteFile(exe, orig, 0o755); err != nil {
				t.Fatal(err)
			}
			c := exec.Command(exe)
			c.Env = append(os.Environ(), "MODPITA_TEST_APP="+d, "MODPITA_TEST_TAIL="+tail)
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			died := make(chan struct{})
			go func() { c.Wait(); close(died) }()
			wait := func(what string, ok func() bool) {
				t.Helper()
				for i := 0; i < 300; i++ {
					if ok() {
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
				t.Fatal("時間切れ: " + what)
			}
			var url string
			wait("起動", func() bool { b, _ := os.ReadFile(filepath.Join(d, "url")); url = string(b); return url != "" })
			base, tok, _ := strings.Cut(url, "#")
			call := func(name string) map[string]any {
				r, _ := http.NewRequest("POST", base+"api/"+name, strings.NewReader("{}"))
				r.Header.Set("X-Token", tok)
				res, err := http.DefaultClient.Do(r)
				if err != nil {
					return nil
				}
				defer res.Body.Close()
				b, _ := io.ReadAll(res.Body)
				var m map[string]any
				json.Unmarshal(b, &m)
				return m
			}
			boot := call("status")["boot"]
			if u := call("update"); u["version"] != "99.0.0" {
				t.Fatal(u)
			}
			if r := call("selfupdate"); r["started"] != true {
				t.Fatal(r)
			}
			now := func() []byte { b, _ := os.ReadFile(exe); return b }
			if tail == "BROKEN" {
				wait("前の版に戻る", func() bool {
					_, err := os.Stat(exe + ".old")
					r := call("selfupdate") // 前の回が終わっていれば、もう一度始められる
					return r["started"] == true && (err != nil || len(now()) == len(orig))
				})
				time.Sleep(4 * time.Second)
				if call("status")["boot"] != boot || !bytes.Equal(now(), orig) {
					t.Fatal("前の版に戻っていない")
				}
				c.Process.Kill()
				<-died
				return
			}
			// 宛先と合言葉が同じまま、新しい版が答える
			wait("引き継ぎ", func() bool { b := call("status")["boot"]; return b != nil && b != boot })
			<-died
			if !bytes.Equal(now(), append(orig, tail...)) {
				t.Fatal("入れ替わっていない")
			}
			wait("前の版の片付け", func() bool { _, err := os.Stat(exe + ".old"); return os.IsNotExist(err) })
			if _, err := os.Stat(exe + ".new"); err == nil {
				t.Fatal("作業用のファイルが残った")
			}
			b, _ := os.ReadFile(filepath.Join(d, "pid"))
			pid, _ := strconv.Atoi(string(b))
			if p, err := os.FindProcess(pid); err == nil {
				p.Kill()
			}
			wait("終了", func() bool { return call("status") == nil })
			time.Sleep(500 * time.Millisecond)
		})
	}
}
