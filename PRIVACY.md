# プライバシーの説明 / Privacy

最終更新：2027年1月2日

## 日本語

**モドピタ（ModPita）は、利用者の情報を集めません。** 作者のサーバーはなく、作者へ何かが送られることもありません。広告や利用状況の計測もありません。

MODを探したり入れたりするために、次のサイトと直接通信します。通信先のサイトには、一般的なWebサイトと同じように、IPアドレスとアプリの名前・版が伝わります。

| 通信先 | いつ | 送る内容 |
|---|---|---|
| Modrinth | アプリを開いたとき、検索、導入 | 検索の言葉、選んだMODの番号。ほかから入手したファイルを読み込むときは、そのファイルの照合用の値（ハッシュ） |
| GitHub | GitHubでの検索と導入、「アプリを更新」を押したとき（勝手には確認・更新しません） | 検索の言葉、選んだページの名前 |
| Fabric、Quilt、NeoForge、Forge | ローダーの導入 | 選んだバージョン |

- 「CurseForgeで探す」「Webで探す」などを押すと、入力した言葉を付けて、ふだんのブラウザーでそのサイトを開きます
- ファイルの中身、ログ、MODの一覧、ワールドは送りません
- 英語以外の表示では、MODの説明を自動で翻訳するために、Edgeが翻訳用のデータをMicrosoftからダウンロードします。翻訳はパソコンの中で行い、説明の文章は送りません。「自動翻訳をやめる」でオフにできます
- ログの診断は、パソコンの中だけで行います
- ダウンロードフォルダーは、「ほかのサイトから入れる」画面を開いている間だけ、新しく増えた .jar と .zip を見ます
- 「報告用の情報をコピー」はコピーするだけで、自動では送りません

構成や設定は、パソコンの `%APPDATA%\ModPita` に保存されます。

ForgeとNeoForgeの導入では、それぞれの公式の導入プログラムを使います。その通信は、各プログラムが行います。

## English

**ModPita does not collect any information about you.** The author has no server for it, and nothing is sent to the author. There are no ads or usage tracking.

The app contacts these sites directly. They receive your IP address and the app's name and version, as any website would.

- **Modrinth** (when the app opens, searching, installing): search words and the mods you choose. When you import a file from elsewhere, a checksum of that file is sent to identify it.
- **GitHub** (searching and installing from GitHub, or pressing "Update the app"; it never checks or updates by itself): search words and the page you choose.
- **Fabric, Quilt, NeoForge, Forge** (installing a loader): the version you choose.

Buttons such as "Search CurseForge" open that site in your browser with the words you typed. File contents, logs, mod lists and worlds are never sent. When the app is not shown in English, Edge downloads translation data from Microsoft to translate mod descriptions; the text itself is translated on your computer, and you can turn this off. Logs are checked on your computer only. The Downloads folder is watched only while the "Install from other sites" window is open. Forge and NeoForge are installed with their own official installers, which make their own connections.

## 連絡先 / Contact

みすみ。 — modpita.support@proton.me
