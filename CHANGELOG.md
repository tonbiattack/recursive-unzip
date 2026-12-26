# Changelog

このプロジェクトは[Semantic Versioning](https://semver.org/)に従います。

## Unreleased

- Explorer右クリックメニューで複数のZIPを選択したとき、同時に起動されたプロセスを集約し、コマンドプロンプトを1つだけ表示するよう修正
- Installation scriptの登録コマンドを項目ごとの `%1` に戻し、既存の `%*` 登録からも更新できるように修正

## [0.1.0] - 2026-09-10

### Added

- ZIPを安全に再帰展開するWindows向けCLI
- Explorerの右クリックメニュー登録・解除スクリプト
- 展開に成功した内部ZIPだけを削除し、選択した最上位ZIPを残すExplorer向け動作
- Zip Slipとシンボリックリンク経由の書き込みを拒否する検証
