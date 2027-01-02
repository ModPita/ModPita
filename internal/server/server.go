// Package server は、画面（HTML）とこのPCの中だけで使う窓口を提供します。
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"modpita/internal/core"
)

//go:embed web
var web embed.FS

type Server struct {
	App    *core.App
	Token  string
	Host   string
	ImgSrc string
	boot   string // 起動のたびに変わる印。更新で入れ替わったことを画面が見分ける
	Idle   func() // 画面が閉じられてしばらくたったら呼ばれる

	watch  core.Watcher
	mu     sync.Mutex
	subs   map[chan []byte]bool
	busy   bool
	cancel context.CancelFunc
	timer  *time.Timer
}

func New(app *core.App) *Server {
	b := make([]byte, 24)
	rand.Read(b)
	return &Server{App: app, boot: time.Now().Format(time.RFC3339Nano), Token: hex.EncodeToString(b), subs: map[chan []byte]bool{}, ImgSrc: "https://cdn.modrinth.com"}
}

func (s *Server) Listen() (net.Listener, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		s.Host = l.Addr().String()
	}
	return l, err
}
func (s *Server) URL() string { return "http://" + s.Host + "/#" + s.Token }

func (s *Server) ok(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.Token)) == 1
}

func (s *Server) Handler() http.Handler {
	root, _ := fs.Sub(web, "web")
	files := http.FileServer(http.FS(root))
	mux := http.NewServeMux()
	mux.Handle("GET /", files)
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("POST /api/{name}", s.api)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ほかのサイトから操作されないよう、宛先と合言葉を確かめます。
		if r.Host != s.Host {
			http.Error(w, "forbidden", 403)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' https://avatars.githubusercontent.com "+s.ImgSrc+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) send(v any) {
	b, _ := json.Marshal(v)
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.subs {
		select {
		case c <- b:
		default:
		}
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if !s.ok(r.URL.Query().Get("t")) {
		http.Error(w, "forbidden", 403)
		return
	}
	f, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	c := make(chan []byte, 256)
	s.mu.Lock()
	s.subs[c] = true
	if s.timer != nil {
		s.timer.Stop()
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, c)
		if len(s.subs) == 0 && s.Idle != nil {
			s.timer = time.AfterFunc(10*time.Second, s.idle)
		}
		s.mu.Unlock()
	}()
	fmt.Fprint(w, ": ok\n\n")
	f.Flush()
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			fmt.Fprintf(w, "data: %s\n\n", b)
		case <-t.C:
			fmt.Fprint(w, ": \n\n")
		}
		f.Flush()
	}
}

func (s *Server) idle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.subs) > 0 {
		return
	}
	if s.busy { // 導入の途中なら、終わるまで待つ
		s.timer = time.AfterFunc(10*time.Second, s.idle)
		return
	}
	go s.Idle()
}

// job は時間のかかる処理を裏で動かし、進み具合を画面へ送ります。
func (s *Server) job(fn func(ctx context.Context, p core.Progress) (any, error)) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return nil, errors.New("ほかの導入が進行中です。終わってから試してください")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.busy, s.cancel = true, cancel
	go func() {
		defer cancel()
		v, err := fn(ctx, func(m string, d, t int) {
			s.send(map[string]any{"kind": "progress", "message": m, "done": d, "total": t})
		})
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
		if err != nil {
			msg := err.Error()
			if ctx.Err() != nil {
				msg = "中止しました"
			}
			s.send(map[string]any{"kind": "error", "message": msg})
			return
		}
		s.send(map[string]any{"kind": "done", "result": v})
	}()
	return map[string]bool{"started": true}, nil
}

type args struct {
	Query, MC, Loader, Genre, ID, Name, File, Text string
	Offset, Memory                                 int
	IDs                                            []string
	On, Config                                     bool
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	if !s.ok(r.Header.Get("X-Token")) {
		http.Error(w, "forbidden", 403)
		return
	}
	name := r.PathValue("name")
	limit := int64(4 << 20)
	if name == "stage" || name == "readpack" || name == "import" {
		limit = 1 << 30
	} else if name == "diagnose" {
		limit = 32 << 20
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		s.reply(w, nil, errors.New("ファイルが大きすぎます"))
		return
	}
	if name == "export" {
		s.export(w, body)
		return
	}
	v, err := s.call(r, name, body)
	s.reply(w, v, err)
}

func (s *Server) reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		w.WriteHeader(400)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

func (s *Server) export(w http.ResponseWriter, body []byte) {
	var a args
	json.Unmarshal(body, &a)
	b, name, left, err := s.App.Export(a.ID, a.Config)
	if err != nil {
		s.reply(w, nil, err)
		return
	}
	j, _ := json.Marshal(left)
	w.Header().Set("Content-Type", "application/x-modrinth-modpack+zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Name", url.PathEscape(name))
	w.Header().Set("X-Left", url.PathEscape(string(j)))
	w.Write(b)
}

// judge は、開いている構成に合うかどうかの判定を付けます（元の情報は書き換えない）。
func (s *Server) judge(id string, items []*core.Staged) []*core.Staged {
	out := []*core.Staged{}
	for _, it := range items {
		c := *it
		if id != "" {
			c.Warnings = s.App.Warnings(id, it.Key)
		}
		out = append(out, &c)
	}
	return out
}

func (s *Server) call(r *http.Request, name string, body []byte) (any, error) {
	ctx, app := r.Context(), s.App
	qs := r.URL.Query()
	var a args
	switch name {
	case "stage", "readpack", "import":
	default:
		if len(body) > 0 && json.Unmarshal(body, &a) != nil {
			return nil, errors.New("画面からの指示を読み取れませんでした")
		}
	}
	switch name {
	case "status":
		msg := ""
		if err := app.Ready(); err != nil {
			msg = err.Error()
		}
		return map[string]any{"version": core.Version, "boot": s.boot, "lang": app.Lang(), "auto": app.Auto(), "notice": msg, "instances": app.List()}, nil
	case "about":
		return app.About(), nil
	case "update":
		return core.CheckUpdate(ctx, core.Repo)
	case "selfupdate":
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		return s.job(func(c context.Context, p core.Progress) (any, error) {
			return core.SelfUpdate(c, core.Repo, exe, func() error { return s.handover(exe) }, p)
		})
	case "report":
		t, err := app.Report(a.ID)
		return map[string]string{"text": t}, err
	case "setauto":
		return true, app.SetAuto(a.On)
	case "setlang":
		return true, app.SetLang(a.Text)
	case "search":
		h, n, err := core.Search(ctx, a.Query, a.MC, a.Loader, a.Genre, a.Offset)
		return map[string]any{"hits": h, "total": n}, err
	case "matrix":
		return core.Matrix(ctx, a.IDs)
	case "plan":
		return core.MakePlan(ctx, a.MC, a.Loader, a.IDs, nil)
	case "planadd":
		return app.PlanAdd(ctx, a.ID, a.IDs)
	case "create":
		if err := app.Ready(); err != nil {
			return nil, err
		}
		return s.job(func(c context.Context, p core.Progress) (any, error) {
			return app.Create(c, a.Name, a.MC, a.Loader, a.IDs, p)
		})
	case "add":
		return s.job(func(c context.Context, p core.Progress) (any, error) { return app.Add(c, a.ID, a.IDs, p) })
	case "cancel":
		s.mu.Lock()
		if s.busy {
			s.cancel()
		}
		s.mu.Unlock()
		return true, nil
	case "instance":
		return app.Load(a.ID)
	case "toggle":
		return app.Toggle(a.ID, a.File, a.On)
	case "remove":
		return app.Remove(a.ID, a.File)
	case "useshader":
		return app.UseShader(a.ID, a.File)
	case "removeshader":
		return app.RemoveShader(a.ID, a.File)
	case "settings":
		return app.Settings(a.ID, a.Name, a.Memory)
	case "play":
		return true, app.Play(a.ID)
	case "folder":
		d, err := app.GameDir(a.ID)
		if err != nil {
			return nil, err
		}
		return true, core.OpenFolder(d)
	case "trash":
		p, err := app.Trash(a.ID)
		return map[string]string{"path": p}, err
	case "check":
		return app.Check(a.ID)
	case "diagnose":
		text, found := a.Text, true
		if text == "" {
			var err error
			if text, found, err = app.LogText(a.ID); err != nil {
				return nil, err
			}
		}
		f, err := app.Diagnose(a.ID, text)
		return map[string]any{"found": found, "findings": f}, err
	case "stage":
		it, skip, err := core.StageAll(ctx, qs.Get("name"), body, "")
		return map[string]any{"items": s.judge(qs.Get("id"), it), "skipped": skip}, err
	case "addstaged":
		w, err := app.AddStaged(ctx, a.ID, a.File, a.On)
		return map[string]any{"warnings": w}, err
	case "watchstart":
		d, err := core.DownloadsDir()
		if err == nil {
			err = s.watch.Start(d)
		}
		return map[string]string{"dir": d}, err
	case "watchpoll":
		fs := []core.Found{}
		for _, f := range s.watch.Poll(ctx) {
			f.Items = s.judge(a.ID, f.Items)
			fs = append(fs, f)
		}
		return fs, nil
	case "open":
		return true, core.OpenURL(a.Text)
	case "todomatch":
		return app.MatchTodo(ctx, a.ID)
	case "tododone":
		return app.DropTodo(a.ID, a.Name)
	case "ghsearch":
		h, n, err := core.GitHubSearch(ctx, a.Query, a.Offset)
		return map[string]any{"hits": h, "total": n}, err
	case "ghready": // 選ぶ前に、使えるファイルがあるかを確かめる
		for _, id := range a.IDs {
			if _, err := core.Versions(ctx, id); err != nil {
				return nil, err
			}
		}
		return true, nil
	case "github":
		return core.GitHubFiles(ctx, a.Text)
	case "githubget":
		it, err := core.GitHubGet(ctx, a.Text, a.File)
		return s.judge(a.ID, it), err
	case "project":
		return core.ProjectBySlug(ctx, a.Text)
	case "readpack":
		return core.ReadPack(body)
	case "import":
		if err := app.Ready(); err != nil {
			return nil, err
		}
		return s.job(func(c context.Context, p core.Progress) (any, error) { return app.Import(c, body, p) })
	}
	return nil, errors.New("知らない操作です")
}
