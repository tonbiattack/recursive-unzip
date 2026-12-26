# recursive-unzip

[![CI](https://github.com/tonbiattack/recursive-unzip/actions/workflows/ci.yml/badge.svg)](https://github.com/tonbiattack/recursive-unzip/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

[English](README.en.md)

**recursive-unzip** は、Windows 11 の Explorer で選択した ZIP ファイルを展開し、展開後に見つかった内部 ZIP もなくなるまで再帰的に展開する、外部依存のない Go 製 CLI ツールです。元の ZIP ファイルは既定では削除しません。

![Explorer で demo.zip を選択し、右クリックメニューの「ZIPを再帰展開」を実行すると、demo/sub/inner まで展開されるデモ](docs/demo.gif)

*実際の Windows 11 Explorer で撮影した操作デモです。`demo.zip` を右クリックして **ZIPを再帰展開** を実行すると、内部の `sub.zip` と `inner.zip` も展開され、内部 ZIP は削除されます。*

## 最短導入（Go不要）

1. [GitHub Releases](https://github.com/tonbiattack/recursive-unzip/releases) から `recursive-unzip-windows-x64.zip` と `recursive-unzip-windows-x64.zip.sha256` をダウンロードします。
2. PowerShell で2つの SHA-256 ハッシュが一致することを確認し、ZIP を展開します。

   ```powershell
   Get-FileHash .\recursive-unzip-windows-x64.zip -Algorithm SHA256
   Get-Content .\recursive-unzip-windows-x64.zip.sha256
   Expand-Archive .\recursive-unzip-windows-x64.zip -DestinationPath .\recursive-unzip
   cd .\recursive-unzip
   ```

3. Explorer の右クリックメニューに登録します。

   ```powershell
   Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force; .\scripts\Install-ExplorerMenu.ps1
   ```

4. ZIP を右クリックし、**ZIPを再帰展開** を実行します。

配布 ZIP は `v*` タグのリリースで生成されます。配布 ZIP がまだ添付されていない旧リリースを利用する場合は、[ソースからビルドする場合](#ソースからビルドする場合) の手順を使ってください。管理者権限は不要です。詳細は [配布パッケージ](#配布パッケージ) と [Explorer右クリックメニューへの登録](#explorer右クリックメニューへの登録) を参照してください。

## 展開前後の例

### 展開前

```text
demo.zip
├─ readme.txt
├─ sub.zip
│  ├─ sub.txt
│  └─ inner.zip
│     └─ inner.txt
```

### Explorer メニューで「ZIPを再帰展開」を実行した後

```text
demo.zip          ← 最上位 ZIP は残る
demo/
├─ readme.txt
└─ sub/
   ├─ sub.txt
   └─ inner/
      └─ inner.txt
```

内部の `sub.zip` と `inner.zip` は展開成功後に削除されます。最上位の `demo.zip` は残ります。

> **設計方針:** ZIPを選択して右クリックし、`ZIPを再帰展開` を実行するだけで、ネストされたZIPを意識せず展開を完了できます。ZIP以外の選択項目は無視します。

|項目|内容|
|---|---|
|対象環境|Windows 11（x86-64）|
|配布形式|単一の `recursive-unzip.exe`（配布ZIPには登録・解除スクリプトとドキュメントも同梱）|
|主な入力|1個以上の `.zip` ファイルパス|
|標準の出力先|各ZIPと同じフォルダ内の、拡張子を除いたフォルダ|
|既定の競合動作|既存フォルダに上書き展開|
|外部サービス・通信|不要|
|ZIPの削除|Explorerメニューでは展開成功した内部ZIPだけを削除し、選択した最上位ZIPは保持。CLIでは`--delete-nested-zip`または`--delete-zip`で指定|

## 機能

このツールは最初に指定されたZIPだけを処理対象とし、ZIP内にあるZIPは同じ規則で展開します。たとえば `images.zip` の内部に `sub.zip`、さらにその内部に `inner.zip` があるとき、最終的に `images/sub/inner/` まで作成します。最上位ZIPと内部ZIPはいずれも既定では残ります。収集・再帰処理・内部ZIP削除の対象は今回の展開で生成または上書きされたZIPだけであり、展開先に以前から存在する無関係なZIPやファイルには触れません。

|機能|実装内容|
|---|---|
|再帰展開|ネスト階層に固定上限を設けず、未処理の内部ZIPがなくなるまで反復処理します。Explorerメニューでは展開成功した内部ZIPを削除し、最上位ZIPは残します。|
|複数選択|CLIに渡された複数ZIPを順に処理します。あるZIPに失敗しても、後続の最上位ZIPを処理します。|
|ZIP以外|`.zip` 以外の引数は無視します。ZIPが0件なら日本語メッセージを表示して終了します。|
|Zip Slip対策|絶対パス、ドライブ指定、展開先から外へ出る `..` を含む危険なエントリを拒否します。|
|日本語・空白パス|GoのUnicode文字列と標準ライブラリのパス処理で扱います。|
|既存フォルダ|既定では同名ファイルを上書きします。スキップまたは別名フォルダ作成も選べます。|
|完了後の表示|CLIでは成功後にExplorerを開きます。Explorerメニューからの実行では追加のExplorerウィンドウを開きません。|

## 利用方法

### CLI

PowerShellまたはコマンドプロンプトから、ZIPのフルパスまたは相対パスを指定します。空白を含むパスは必ず引用符で囲んでください。

```powershell
.\recursive-unzip.exe "C:\Users\your-name\Downloads\images.zip"
```

複数のZIPを処理する場合は、並べて指定します。テキストファイルなどが混ざっていても無視されます。

```powershell
.\recursive-unzip.exe a.zip b.zip c.txt
```

実行ログは標準出力へ出力されます。

```text
[START] C:\Users\your-name\Downloads\images.zip
[EXTRACT] images.zip -> C:\Users\your-name\Downloads\images
[EXTRACT] sub.zip -> C:\Users\your-name\Downloads\images\sub
[EXTRACT] inner.zip -> C:\Users\your-name\Downloads\images\sub\inner
[DONE] C:\Users\your-name\Downloads\images.zip
完了
成功: 1
失敗: 0
```

### オプション

|オプション|説明|
|---|---|
|`--delete-zip`|各ZIPの展開に成功した後、そのZIPを削除します。既定では削除しません。|
|`--delete-nested-zip`|展開成功後、内部ZIPだけを削除します。引数で指定した最上位ZIPは残します。Explorerメニューでは自動的に付与されます。|
|`--overwrite`|既存の展開先フォルダへ上書きします。既定の動作です。|
|`--skip-existing`|展開先フォルダが既にある場合、その最上位ZIPをスキップします。|
|`--rename-existing`|展開先フォルダが既にある場合、`name (2)`、`name (3)` のような別名フォルダへ展開します。|
|`--verbose`|展開する個々のファイルパスもログに表示します。|
|`--no-open`|処理完了後にExplorerを開きません。自動処理・テスト時に便利です。|
|`--help`|使用方法を表示します。|

`--overwrite`、`--skip-existing`、`--rename-existing` は排他的です。複数同時に指定すると、使用方法を表示して終了します。

### 既存の展開先と内部ZIPの扱い

既定では、`images.zip` の展開先 `images` が既に存在しても、そのフォルダを削除せずに展開します。ZIP内にある同じ相対パスのファイルは上書きし、ZIPに含まれない既存ファイルは残ります。

ZIPの中に含まれる内部ZIP（子ZIP）も、親の展開結果の一部として常に同じ上書き方式で展開します。したがって、`--skip-existing` と `--rename-existing` は最初に指定したZIPの展開先だけに適用され、内部ZIPの展開先には適用されません。内部ZIP・ファイルの収集と削除は今回の展開で生成・上書きされたものだけが対象です。展開先に以前から存在する無関係なZIPは再帰展開されず、`--delete-nested-zip`でも削除されません。

## 配布パッケージ

Windows x86-64向けの配布ZIPは、タグ（例: `v0.1.0`）を基点にGitHub Actionsのリリースワークフローが生成します。リリースを作成するには、CI（`go test ./... -count=1`とWindowsビルド）とPowerShellスクリプトのテストが通るタグをリポジトリへpushし、Actionsの `Release` ワークフローが完了してからGitHub Releasesの添付ファイルを確認してください。ワークフローは `go test ./... -count=1`、PowerShellスクリプトテスト、Windows向けビルドを通過した成果物だけをアップロードし、配布ZIPとSHA-256チェックサム（`recursive-unzip-windows-x64.zip.sha256`）を添付します。

リリースZIPには、`recursive-unzip.exe`、`scripts\Install-ExplorerMenu.ps1`、`scripts\Uninstall-ExplorerMenu.ps1`、`README.md`、`README.en.md`、`CHANGELOG.md`、`CONTRIBUTING.md`、`SECURITY.md`、`docs\demo.gif`、`LICENSE` が含まれます。GoやGitをインストールしていないWindows環境でも、ZIPを展開してPowerShellから登録・解除スクリプトを実行できます。管理者権限は不要です。配布ZIPの生成スクリプトは `scripts/Build-ReleasePackage.ps1` です。

## Explorer右クリックメニューへの登録

Windows Shellでは、ファイル種別の `shell` 配下に静的なverbとcommandを登録することで、Explorerの右クリックメニューへコマンドを追加できます。[1] 本プロジェクトでは、管理者権限を要求せず現在のユーザーに限定するため、`HKCU\Software\Classes` に登録します。

### GitHub Releasesから導入する場合（Go不要）

1. GitHub Releasesから `recursive-unzip-windows-x64.zip` と `recursive-unzip-windows-x64.zip.sha256` をダウンロードします。
2. PowerShellで必ずチェックサムを確認します。ハッシュが一致しない場合は導入せず、ダウンロードからやり直してください。

```powershell
Get-FileHash .\recursive-unzip-windows-x64.zip -Algorithm SHA256
Get-Content .\recursive-unzip-windows-x64.zip.sha256
```

3. ZIPを任意のフォルダへ展開し、展開したフォルダで次を実行します。`Install-ExplorerMenu.ps1` は同じフォルダの親にある `recursive-unzip.exe` を自動検出します。

```powershell
Expand-Archive .\recursive-unzip-windows-x64.zip -DestinationPath .\recursive-unzip
cd .\recursive-unzip
Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force; .\scripts\Install-ExplorerMenu.ps1
```

4. ExplorerでZIPを右クリックし、登録された **ZIPを再帰展開** を実行します。解除する場合は、同じフォルダで `.\scripts\Uninstall-ExplorerMenu.ps1` を実行します。

```powershell
.\scripts\Uninstall-ExplorerMenu.ps1
```

配布物に含まれるスクリプトは空白付き・日本語を含む配置パスでも登録できます。登録コマンドは実行ファイルを引用符で囲み、`%1` で選択した各項目のパスを渡します。

### ソースからビルドする場合

まず、プロジェクトルートでWindows向け実行ファイルをビルドします。

```powershell
go build -trimpath -ldflags="-s -w" -o .\recursive-unzip.exe .\cmd\recursive-unzip
```

続けて、同じPowerShellで次の**1行のコマンド**を実行してください。`recursive-unzip.exe` はスクリプトから自動検出されるため、通常は `-ExecutablePath` の指定は不要です。

```powershell
Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force; .\scripts\Install-ExplorerMenu.ps1
```

別フォルダに置いたexeを登録する場合だけ、次のように `-ExecutablePath` を指定します。

```powershell
Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force; .\scripts\Install-ExplorerMenu.ps1 -ExecutablePath "C:\Tools\recursive-unzip\recursive-unzip.exe"
```

`;` はPowerShellで2つのコマンドを区切る記号です。改行なしで連結すると、`-Force.\scripts\...` が `Set-ExecutionPolicy` の引数として解釈され、実行できません。

登録後はExplorerで1個以上のZIPを選び、右クリックして **ZIPを再帰展開** を選択します。展開に成功した内部ZIPは削除されますが、選択した最上位ZIPは残ります。Explorerメニューからの実行には`--no-open`が自動付与されるため、成功後に展開先をExplorerで開きません。Windows 11では、レジストリベースの静的verbが **その他のオプションを表示** のサブメニューに現れる場合があります。コマンド文字列では実行ファイルを引用符で囲み、`%1`で選択した各項目のパスを渡します。Windows Shellのcommand文字列では、スペースを含む可能性がある実行ファイル・引数を引用符で囲むことが推奨されています。[2]

> 複数選択には `MultiSelectModel=Player` を登録します。レジストリベースの静的verbはWindows Shellの既定上限により、1回に100項目を超える選択では表示されない場合があります。[3] その場合はCLIから複数ZIPを直接指定してください。

> Windows Explorerは複数選択した項目ごとに別プロセスを起動します。`recursive-unzip.exe` 側で同時起動されたインスタンスの引数を集約し、最初のインスタンスが全ZIPをまとめて処理します。このため、複数ZIPを選択してもコマンドプロンプトは1つだけ表示されます。集約は同じ実行ファイルと同じオプションの同時起動が対象で、各プロセスは最大3秒間リーダーへの受け渡しを試み、メッセージが届くたびに静穏期間(150ms)を延長します。別々の実行ファイルや異なるオプションの起動は混ざりません。

登録を解除するには、次を実行します。

```powershell
.\scripts\Uninstall-ExplorerMenu.ps1
```

## ビルド

Go 1.22以降を用意して、プロジェクトのルートで実行します。

```powershell
# Windows上
 go build -trimpath -ldflags="-s -w" -o recursive-unzip.exe .\cmd\recursive-unzip

# Linux/macOSからWindows x86-64向けにクロスビルド
$env:GOOS="windows"; $env:GOARCH="amd64"
go build -trimpath -ldflags="-s -w" -o recursive-unzip.exe .\cmd\recursive-unzip
```

Windows以外の環境でも展開処理自体はテストできますが、Explorerの起動はWindows上でのみ実行されます。

## テスト

自動テストは外部ファイルやネットワークを使用しません。プロジェクトルートで次を実行します。

```powershell
go test ./... -count=1
```

|検証項目|対象テスト|
|---|---|
|通常のZIP|ファイル・サブフォルダの展開|
|ZIP内ZIP|2階層・3階層の再帰展開、内部ZIPだけの削除|
|複数入力|複数ZIPを処理し、ZIP以外を無視|
|障害継続|壊れたZIPがあっても後続ZIPを処理|
|既存フォルダ|上書き・スキップ・別名フォルダ|
|安全性|`../`、Windowsドライブ指定、バックスラッシュ経路のZip Slip、ZIP内・既存展開先のシンボリックリンクを拒否|
|パス互換性|日本語名、空白を含むZIP名・フォルダ名|
|境界条件|空ZIP、`--delete-zip`、`--delete-nested-zip`|
|性能|多数ファイルの並列展開、同名エントリ重複時の順序保持|

## セキュリティと制約

ZIPのエントリパスは展開先の相対パスとして正規化し、`filepath.Rel` によって展開先フォルダの外へ出ないことを確認してから書き込みます。ZIP内のシンボリックリンク、および既に存在する展開先内のシンボリックリンクを経由する書き込みも拒否します。危険なエントリを1件でも含むZIPは失敗として扱い、外部への書き込みは行いません。

この初期版は標準ライブラリのZIP形式のみを対象とします。パスワード付きZIP、7z、RAR、GUI、進捗バー、ドラッグ&ドロップは実装対象外です。また、ZIP bombのような過大な展開結果を抑止するサイズ上限は設けていません。信頼できない配布元の大容量ZIPは、十分な空き容量がある隔離された場所で扱ってください。

展開速度は、ディスクの速度、同時アクセス、ウイルス対策ソフトのリアルタイム走査に強く影響されます。Goの標準ライブラリと単一実行ファイルという制約の下では、ファイルが大量に存在するZIPの展開はOSのファイル操作待ちが支配的になり、これ以上大きく高速化できない限界があります。大きなデータを持つZIPではファイル単位の並列展開が有効ですが、CPUやディスクの状況によって効果は変わります。

## ライセンス

[MIT License](LICENSE) の下で公開しています。

## 貢献・セキュリティ

開発・Pull Requestの手順は [CONTRIBUTING.md](CONTRIBUTING.md)、脆弱性報告は [SECURITY.md](SECURITY.md) を参照してください。

## 参考資料

[1]: https://learn.microsoft.com/en-us/windows/win32/shell/context-menu-handlers "Creating Shortcut Menu Handlers | Microsoft Learn"
[2]: https://learn.microsoft.com/en-us/windows/win32/shell/context "Extending Shortcut Menus | Microsoft Learn"
[3]: https://learn.microsoft.com/en-us/windows/win32/shell/how-to-employ-the-verb-selection-model "How to Employ the Verb Selection Model | Microsoft Learn"
