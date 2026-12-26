Describe "Build-ReleasePackage" {
    It "creates a Windows x86-64 package with required files and a matching SHA-256 checksum" {
        $scriptPath = Join-Path $PSScriptRoot "Build-ReleasePackage.ps1"
        $fakeExecutable = Join-Path $TestDrive "recursive-unzip.exe"
        $outputDirectory = Join-Path $TestDrive "dist"
        [System.IO.File]::WriteAllText($fakeExecutable, "fake executable")

        & $scriptPath -ExecutablePath $fakeExecutable -OutputDirectory $outputDirectory

        $zipPath = Join-Path $outputDirectory "recursive-unzip-windows-x64.zip"
        $checksumPath = Join-Path $outputDirectory "recursive-unzip-windows-x64.zip.sha256"
        Should -Exist -Path $zipPath
        Should -Exist -Path $checksumPath

        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $archive = [System.IO.Compression.ZipFile]::OpenRead($zipPath)
        try {
            $entries = @($archive.Entries | ForEach-Object { ($_.FullName -replace "\\", "/").TrimEnd("/") })
        }
        finally {
            $archive.Dispose()
        }

        foreach ($entry in @(
            "recursive-unzip.exe",
            "scripts/Install-ExplorerMenu.ps1",
            "scripts/Uninstall-ExplorerMenu.ps1",
            "LICENSE",
            "README.md",
            "CHANGELOG.md",
            "CONTRIBUTING.md",
            "SECURITY.md",
            "docs/demo.gif"
        )) {
            $entries | Should -Contain $entry
        }

        $repoRoot = Split-Path -Parent $PSScriptRoot
        if (Test-Path -LiteralPath (Join-Path $repoRoot "README.en.md") -PathType Leaf) {
            $entries | Should -Contain "README.en.md"
        }

        $actualHash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
        $checksumText = Get-Content -LiteralPath $checksumPath -Raw
        $checksumText | Should -Be ("{0}  recursive-unzip-windows-x64.zip" -f $actualHash)
    }

    It "rejects a non-exe input" {
        $scriptPath = Join-Path $PSScriptRoot "Build-ReleasePackage.ps1"
        $fakeFile = Join-Path $TestDrive "recursive-unzip.txt"
        $outputDirectory = Join-Path $TestDrive "dist-invalid"
        [System.IO.File]::WriteAllText($fakeFile, "not executable")

        { & $scriptPath -ExecutablePath $fakeFile -OutputDirectory $outputDirectory } | Should -Throw
    }
}
