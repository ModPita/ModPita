package server

import (
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"modpita/internal/core"
)

// 更新のあと、開いている画面を新しい版が引き継ぐための「宛先 合言葉」。
const resumeKey = "MODPITA_RESUME"

// Run はアプリを動かします。更新の直後なら、前の版が使っていた画面をそのまま引き継ぎます。
func Run(app *core.App, open func(url string)) error {
	s := New(app)
	s.Idle = func() {
		core.CleanStage()
		os.Exit(0)
	}
	if exe, err := os.Executable(); err == nil {
		go core.CleanUpdate(exe)
	}
	l := s.resume(os.Getenv(resumeKey))
	os.Unsetenv(resumeKey)
	if l == nil {
		var err error
		if l, err = s.Listen(); err != nil {
			return err
		}
		go open(s.URL())
	}
	return http.Serve(l, s.Handler())
}

// resume は、前の版が終わって宛先が空くのを待ちます。引き継げなければnilを返します。
func (s *Server) resume(v string) net.Listener {
	host, tok, ok := strings.Cut(v, " ")
	if !ok || !strings.HasPrefix(host, "127.0.0.1:") || len(tok) != len(s.Token) {
		return nil
	}
	for i := 0; i < 75; i++ {
		if l, err := net.Listen("tcp", host); err == nil {
			s.Host, s.Token = host, tok
			s.timer = time.AfterFunc(time.Minute, s.idle) // 画面がもう閉じられていたら終わる
			return l
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// handover は新しい版を起動し、すぐに落ちないことを確かめてから、自分を終わらせます。
func (s *Server) handover(exe string) error {
	c := exec.Command(exe, os.Args[1:]...)
	c.Env = append(os.Environ(), resumeKey+"="+s.Host+" "+s.Token)
	if err := c.Start(); err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() { c.Wait(); close(gone) }()
	select {
	case <-gone:
		return errors.New("exited")
	case <-time.After(2 * time.Second):
	}
	time.AfterFunc(time.Second, s.Idle)
	return nil
}
