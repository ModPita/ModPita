package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"modpita/internal/core"
	"modpita/internal/server"
)

func main() {
	app := core.NewApp()
	os.MkdirAll(app.Data, 0o755)
	if err := server.Run(app, func(url string) { open(url, filepath.Join(app.Data, "window")) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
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
