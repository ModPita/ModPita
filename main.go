package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"modpita/internal/core"
	"modpita/internal/server"
)

func main() {
	app := core.NewApp()
	os.MkdirAll(app.Data, 0o755)
	s := server.New(app)
	l, err := s.Listen()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	s.Idle = func() {
		core.CleanStage()
		os.Exit(0)
	}
	go open(s.URL(), filepath.Join(app.Data, "window"))
	http.Serve(l, s.Handler())
}

// open は、Windowsに標準で入っているEdgeを、アプリらしい枠だけの窓で開きます。
func open(url, profile string) {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		p := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(p); base != "" && err == nil {
			if exec.Command(p, "--app="+url, "--user-data-dir="+profile, "--window-size=1240,820", "--no-first-run", "--no-default-browser-check").Start() == nil {
				return
			}
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
