// demo は、偽の配布サイトにつないで画面を確かめるための起動用です。配布しません。
package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"modpita/internal/core"
	"modpita/internal/fake"
	"modpita/internal/server"
)

func main() {
	ins, _ := os.ReadFile(os.Getenv("INSTALLER"))
	fake.Start(ins)
	core.OpenURL = func(u string) error { fmt.Println("open", u); return nil }
	d := os.Args[1]
	os.MkdirAll(filepath.Join(d, "mc"), 0o755)
	os.WriteFile(filepath.Join(d, "mc", "launcher_profiles.json"), []byte(`{"profiles":{},"settings":{"keep":1}}`), 0o644)
	s := server.New(&core.App{Data: filepath.Join(d, "data"), MC: filepath.Join(d, "mc"), Running: func() bool { return false }})
	l, _ := s.Listen()
	fmt.Println(s.URL())
	http.Serve(l, s.Handler())
}
