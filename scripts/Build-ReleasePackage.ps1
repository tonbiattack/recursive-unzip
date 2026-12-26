<#
.SYNOPSIS
  Windows x86-64向けの配布ZIPとSHA-256チェックサムを生成します。

.DESCRIPTION
  実行ファイル、Explorer登録・解除スクリプト、README、CHANGELOG、LICENSEを
  1つのZIPにまとめます。ZIPを展開したフォルダで scripts\Install-ExplorerMenu.ps1 を
  実行できる構成です。
#>
[CmdletBinding()]
param(
    # 既定では、リポジトリ直下のrecursive-unzip.exeを使う。
    [Parameter(Mandatory = $false)]
    [string]$ExecutablePath,
    # 出力先ディレクトリ。既定ではリポジトリ直下のdist。
    [Parameter(Mandatory = $false)]
    [string]$OutputDirectory
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($ExecutablePath)) {
    $ExecutablePath = Join-Path $repoRoot "recursive-unzip.exe"
}
if ([string]::IsNullOrWhiteSpace($OutputDirectory)) {
    $OutputDirectory = Join-Path $repoRoot "dist"
}

# 配布対象の存在と拡張子を確認し、別形式のファイルを同梱しない。
try {
    $resolvedExecutable = (Resolve-Path -LiteralPath $ExecutablePath).Path
}
catch {
    throw "recursive-unzip.exe が見つかりません: $ExecutablePath"
}
if (-not $resolvedExecutable.EndsWith(".exe", [System.StringComparison]::OrdinalIgnoreCase)) {
    throw "Windows向けの .exe ファイルを指定してください: $resolvedExecutable"
}

$installScript = Join-Path $repoRoot "scripts\Install-ExplorerMenu.ps1"
$uninstallScript = Join-Path $repoRoot "scripts\Uninstall-ExplorerMenu.ps1"
$licenseFile = Join-Path $repoRoot "LICENSE"
$readmeFile = Join-Path $repoRoot "README.md"
$englishReadmeFile = Join-Path $repoRoot "README.en.md"
$changelogFile = Join-Path $repoRoot "CHANGELOG.md"
$contributingFile = Join-Path $repoRoot "CONTRIBUTING.md"
$securityFile = Join-Path $repoRoot "SECURITY.md"
$demoGif = Join-Path $repoRoot "docs\demo.gif"

foreach ($file in @($resolvedExecutable, $installScript, $uninstallScript, $licenseFile, $readmeFile, $changelogFile, $contributingFile, $securityFile, $demoGif)) {
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
        throw "配布に必要なファイルが見つかりません: $file"
    }
}

New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$outputDirectoryPath = (Resolve-Path -LiteralPath $OutputDirectory).Path
$zipName = "recursive-unzip-windows-x64.zip"
$zipPath = Join-Path $outputDirectoryPath $zipName
$checksumPath = Join-Path $outputDirectoryPath ($zipName + ".sha256")

$stagingRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("recursive-unzip-package-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path (Join-Path $stagingRoot "scripts") -Force | Out-Null
New-Item -ItemType Directory -Path (Join-Path $stagingRoot "docs") -Force | Out-Null
try {
    Copy-Item -LiteralPath $resolvedExecutable -Destination (Join-Path $stagingRoot "recursive-unzip.exe") -Force
    Copy-Item -LiteralPath $installScript -Destination (Join-Path $stagingRoot "scripts\Install-ExplorerMenu.ps1") -Force
    Copy-Item -LiteralPath $uninstallScript -Destination (Join-Path $stagingRoot "scripts\Uninstall-ExplorerMenu.ps1") -Force
    Copy-Item -LiteralPath $licenseFile -Destination (Join-Path $stagingRoot "LICENSE") -Force
    Copy-Item -LiteralPath $readmeFile -Destination (Join-Path $stagingRoot "README.md") -Force
    Copy-Item -LiteralPath $changelogFile -Destination (Join-Path $stagingRoot "CHANGELOG.md") -Force
    Copy-Item -LiteralPath $contributingFile -Destination (Join-Path $stagingRoot "CONTRIBUTING.md") -Force
    Copy-Item -LiteralPath $securityFile -Destination (Join-Path $stagingRoot "SECURITY.md") -Force
    Copy-Item -LiteralPath $demoGif -Destination (Join-Path $stagingRoot "docs\demo.gif") -Force
    $packageItems = @(
        (Join-Path $stagingRoot "scripts"),
        (Join-Path $stagingRoot "docs"),
        (Join-Path $stagingRoot "recursive-unzip.exe"),
        (Join-Path $stagingRoot "LICENSE"),
        (Join-Path $stagingRoot "README.md"),
        (Join-Path $stagingRoot "CHANGELOG.md"),
        (Join-Path $stagingRoot "CONTRIBUTING.md"),
        (Join-Path $stagingRoot "SECURITY.md")
    )
    if (Test-Path -LiteralPath $englishReadmeFile -PathType Leaf) {
        $englishReadmeTarget = Join-Path $stagingRoot "README.en.md"
        Copy-Item -LiteralPath $englishReadmeFile -Destination $englishReadmeTarget -Force
        $packageItems += $englishReadmeTarget
    }

    if (Test-Path -LiteralPath $zipPath) {
        Remove-Item -LiteralPath $zipPath -Force
    }
    Compress-Archive -Path $packageItems -DestinationPath $zipPath -CompressionLevel Optimal

    if (Test-Path -LiteralPath $checksumPath) {
        Remove-Item -LiteralPath $checksumPath -Force
    }
    $hash = Get-FileHash -LiteralPath $zipPath -Algorithm SHA256
    Set-Content -LiteralPath $checksumPath -Value ("{0}  {1}" -f $hash.Hash.ToLowerInvariant(), $zipName) -Encoding ascii -NoNewline

    # 必須ファイルがZIP内に揃っていることを確認してから成功を返す。
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($zipPath)
    try {
        $entries = @($archive.Entries | ForEach-Object { ($_.FullName -replace "\\", "/").TrimEnd("/") })
        $requiredEntries = @(
            "recursive-unzip.exe",
            "scripts/Install-ExplorerMenu.ps1",
            "scripts/Uninstall-ExplorerMenu.ps1",
            "LICENSE",
            "README.md",
            "CHANGELOG.md",
            "CONTRIBUTING.md",
            "SECURITY.md",
            "docs/demo.gif"
        )
        foreach ($entry in $requiredEntries) {
            if ($entries -notcontains $entry) {
                throw "リリースZIPに必須ファイルがありません: $entry"
            }
        }
    }
    finally {
        $archive.Dispose()
    }

    Write-Host "配布ZIPを生成しました: $zipPath"
    Write-Host "SHA-256チェックサム: $checksumPath"
}
finally {
    if (Test-Path -LiteralPath $stagingRoot) {
        Remove-Item -LiteralPath $stagingRoot -Recurse -Force
    }
}
