package core

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// 更新に使うファイルの名前。tools/package.py が作る名前と合わせます。
const updateZip, updateExe = "ModPita-windows.zip", "ModPita.exe"

// SelfUpdate は、利用者がボタンを押したときだけ、配布ページの新しい版に入れ替えます。
// 照合用の値が合わないもの、別の場所から配られたものは使いません。
// start は新しい版を起動します。起動できなければ、前の版へ戻します。
func SelfUpdate(ctx context.Context, repo, exe string, start func() error, p Progress) (*Update, error) {
	if in := strings.ToLower(exe); strings.HasPrefix(in, strings.ToLower(os.TempDir())) && strings.Contains(filepath.Dir(in), ".zip") {
		return nil, errors.New("ZIPの中から直接開いているため、更新できません。ZIPを展開してから開いてください")
	}
	p("新しい版を確認しています", 0, 0)
	u, err := CheckUpdate(ctx, repo)
	if err != nil {
		return nil, err
	}
	if u.Version == "" {
		return nil, errors.New("最新の版です")
	}
	if u.sum == "" || (!AllowHTTP && !strings.HasPrefix(u.file, "https://github.com/"+repo+"/releases/download/")) {
		return nil, errors.New("更新用のファイルを確認できませんでした。配布ページからダウンロードしてください")
	}
	p("新しい版をダウンロードしています", 0, 0)
	dir, err := os.MkdirTemp("", "modpita-update-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	z := filepath.Join(dir, updateZip)
	if err := Download(ctx, u.file, z, map[string]string{"sha256": u.sum}); err != nil {
		return nil, err
	}
	b, err := exeIn(z)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	p("新しい版に入れ替えています", 0, 0)
	undo, err := swap(exe, b)
	if err != nil {
		return nil, err
	}
	if err := start(); err != nil {
		undo()
		return nil, errors.New("新しい版を起動できなかったため、前の版に戻しました")
	}
	return u, nil
}

func exeIn(path string) ([]byte, error) {
	bad := errors.New("更新用のファイルを確認できませんでした。配布ページからダウンロードしてください")
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, bad
	}
	defer r.Close()
	for _, f := range r.File {
		if f.Name != updateExe {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, bad
		}
		defer rc.Close()
		const max = 200 << 20
		b, err := io.ReadAll(io.LimitReader(rc, max+1))
		if err != nil || len(b) == 0 || len(b) > max || (runtime.GOOS == "windows" && !bytes.HasPrefix(b, []byte("MZ"))) {
			return nil, bad
		}
		return b, nil
	}
	return nil, bad
}

// swap は動いているexeを別名にずらし、空いた名前に新しいものを置きます。
// Windowsでは、動いているexeは消せませんが、名前は変えられます。
func swap(exe string, b []byte) (undo func(), err error) {
	old, next := exe+".old", exe+".new"
	defer os.Remove(next)
	if err := os.WriteFile(next, b, 0o755); err != nil {
		return nil, errors.New("アプリのあるフォルダーに書き込めません。ModPita.exe をデスクトップなどに移してから試してください")
	}
	os.Remove(old)
	busy := errors.New("ModPita.exe を入れ替えられませんでした。ほかに開いているモドピタがあれば閉じて、もう一度試してください")
	if patient(func() error { return os.Rename(exe, old) }) != nil {
		return nil, busy
	}
	undo = func() {
		patient(func() error { os.Remove(exe); return os.Rename(old, exe) })
	}
	if patient(func() error { return os.Rename(next, exe) }) != nil {
		undo()
		return nil, busy
	}
	return undo, nil
}

// patient は、ウイルス対策ソフトが調べている間などの一時的な失敗を待ちます。
func patient(fn func() error) (err error) {
	for i := 0; i < 20; i++ {
		if err = fn(); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

// CleanUpdate は、更新のときにずらした前の版を消します。
func CleanUpdate(exe string) {
	patient(func() error {
		if err := os.Remove(exe + ".old"); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}
