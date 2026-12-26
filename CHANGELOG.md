# Changelog

このプロジェクトは[Semantic Versioning](https://semver.org/)に従います。

## Unreleased

- Explorer右クリックメニューで複数のZIPを選択したとき、同時に起動されたプロセスを集約し、コマンドプロンプトを1つだけ表示するよう修正
- Installation scriptの登録コマンドを項目ごとの `%1` に戻し、既存の `%*` 登録からも更新できるように修正
- ZIP展開を高速化: 展開先ディレクトリの検査をキャッシュし、大きなZIPではファイルを並列展開。再帰探索の最終周回で通常ファイル数を集計し、Explorer集約の待機時間を400msから150msへ短縮
- 再帰展開と内部ZIP削除の対象を、今回の展開で生成・上書きされたZIPだけに限定。展開先に以前から存在する無関係なZIPを処理・削除しなくなった
- Windows x86-64向けリリースパッケージの生成スクリプトと、タグpush時にテスト・ビルドを通過した成果物をGitHub Releasesへ添付するワークフローを追加。配布ZIPには実行ファイル、Explorer登録・解除スクリプト、README、CHANGELOG、CONTRIBUTING、SECURITY、操作デモ、LICENSE、SHA-256チェックサムを含める
- READMEを日英対応にし、実際のExplorer操作デモGIF、展開前後のディレクトリ例、GitHub ReleasesからのGo不要な最短導入手順を追加

## [0.1.0] - 2026-09-10

### Added

- ZIPを安全に再帰展開するWindows向けCLI
- Explorerの右クリックメニュー登録・解除スクリプト
- 展開に成功した内部ZIPだけを削除し、選択した最上位ZIPを残すExplorer向け動作
- Zip Slipとシンボリックリンク経由の書き込みを拒否する検証
