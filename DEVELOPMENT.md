# 開発の手引き

Go 1.22 以上の標準機能だけで作っています。外部のGoライブラリは使っていません。

```
go test ./...                    # テスト（偽の配布サイトを使うので、ネット接続は不要）
go run ./cmd/demo 作業フォルダー     # 偽の配布サイトで画面を確かめる
python3 tools/package.py         # Windows用のZIPを out/ に作る
```

| 場所 | 役割 |
|---|---|
| `internal/core/selfupdate.go`、`internal/server/run.go` | アプリの更新（照合、入れ替え、画面の引き継ぎ） |
| `internal/core/about.go` | 作者名、連絡先、公開ページ |
| `internal/core/plan.go` | 組み合わせ計算、前提MOD |
| `internal/core/outside.go` | ほかのサイトのファイル、ダウンロードフォルダーの見張り |
| `internal/core/github.go` | GitHubの検索と、合うファイルの自動選択 |
| `internal/core/shader.go` | 影パックの管理と切り替え |
| `internal/core/launcher.go` | ローダー導入、公式ランチャーへの登録 |
| `internal/core/jar.go`、`vrange.go` | MODファイルの読み取り、対応バージョンの判定 |
| `internal/core/diagnose.go` | 起動前チェック、ログ診断 |
| `internal/core/zipin.go`、`pack.go` | ZIPと共有ファイル（.mrpack） |
| `internal/server` | 画面と、画面からの指示の受け口 |

画面は、このパソコンの中だけで動く小さなサーバー（127.0.0.1）を、Edgeの窓で開いています。起動のたびに変わる合言葉がないと操作できません。

## 言語を足す

1. `internal/server/web/lang/en.json` を写して `言語.json`（2文字）を作り、右側だけ訳す（`{0}` などは残す）
2. `internal/server/web/i18n.js` の `LANGS` に1行足す
3. `go test ./...` で訳し漏れがないか確かめる

## 新しい版を出す

1. `internal/core/api.go` の `Version` を上げる
2. `python3 tools/winres.py` でexeの製品情報を作り直す（`pip install pillow` が必要）
3. GitHubの「Actions」→「build」→「Run workflow」を押すと、テストのあとに、ZIP付きの下書きができる
4. 「Releases」で下書きを確かめて、手で公開する（ZIPの名前 `ModPita-windows.zip` と中の `ModPita.exe` は、アプリの更新で使うので変えない）
