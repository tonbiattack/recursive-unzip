<#
.SYNOPSIS
  現在のユーザーのExplorer右クリックメニューへ「ZIPを再帰展開」を登録します。

.DESCRIPTION
  HKCU:\Software\Classes 配下だけを変更するため、管理者権限は不要であり、
  マシン全体の関連付けも変更しません。選択したZIPのパスを recursive-unzip.exe
  へ渡します。MultiSelectModel=Player は、Shellが対応する範囲で複数選択を
  扱うための設定です。
#>
[CmdletBinding()]
param(
    # 省略時は、このscriptsフォルダの親にあるrecursive-unzip.exeを使う。
    [Parameter(Mandatory = $false)]
    [string]$ExecutablePath
)

# 未定義変数をエラーにし、失敗を握りつぶさないインストール処理にする。
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($ExecutablePath)) {
    # パラメーター既定値の評価時には $PSScriptRoot が未設定の場合があるため、
    # スクリプト本体で既定の実行ファイルを決定する。
    $ExecutablePath = Join-Path (Split-Path -Parent $PSScriptRoot) "recursive-unzip.exe"
}

try {
    # 相対パスを絶対パスへ解決し、登録するコマンド文字列を一意にする。
    $resolvedExecutable = (Resolve-Path -LiteralPath $ExecutablePath).Path
}
catch {
    throw "recursive-unzip.exe が見つかりません: $ExecutablePath"
}

# 誤ってPowerShellスクリプトや別形式のファイルを登録しないよう、拡張子を確認する。
if (-not $resolvedExecutable.EndsWith(".exe", [System.StringComparison]::OrdinalIgnoreCase)) {
    throw "Windows向けの .exe ファイルを指定してください: $resolvedExecutable"
}

# SystemFileAssociationsを使い、既定のZIPアプリの関連付けを置き換えずに独自verbを追加する。
$verbKey = "HKCU:\Software\Classes\SystemFileAssociations\.zip\shell\RecursiveUnzip"
$commandKey = Join-Path $verbKey "command"

# verb本体を作り、表示名・アイコン・複数選択モデル・メニュー位置を設定する。
New-Item -Path $verbKey -Force | Out-Null
Set-ItemProperty -Path $verbKey -Name "MUIVerb" -Value "ZIPを再帰展開"
Set-ItemProperty -Path $verbKey -Name "Icon" -Value ('"{0}",0' -f $resolvedExecutable)
Set-ItemProperty -Path $verbKey -Name "MultiSelectModel" -Value "Player"
Set-ItemProperty -Path $verbKey -Name "Position" -Value "Top"

# Explorerは複数選択時に項目ごとにプロセスを起動する。実行ファイル側が
# 同時に起動されたプロセスを1つへ集約し、コンソールも1つにまとめる。
# --no-open を付け、展開に成功してもExplorerのウィンドウを追加で開かない。
# %1 で各項目のパスを渡し、%*と同様に引用符付きの%1も対象にする。
# 実行ファイルは引用符で囲み、空白を含む配置先でも正しく起動できるようにする。
# Explorerからは、内部ZIPだけを削除し、利用者が選んだ最上位ZIPは残す。
New-Item -Path $commandKey -Force | Out-Null
$command = '"{0}" --delete-nested-zip --no-open "%1"' -f $resolvedExecutable
Set-Item -Path $commandKey -Value $command

# 登録結果を表示し、利用者が設定した実行コマンドを確認できるようにする。
Write-Host "Explorer右クリックメニューを登録しました。"
Write-Host "対象: .zip"
Write-Host "コマンド: $command"
Write-Host "Windows 11では右クリック後の『その他のオプションを表示』内に表示される場合があります。"
