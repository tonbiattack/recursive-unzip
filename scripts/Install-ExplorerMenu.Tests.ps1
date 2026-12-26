Describe "Install-ExplorerMenu" {
    It "registers one Player command that passes each selected ZIP to the exe" {
        $scriptPath = Join-Path $PSScriptRoot "Install-ExplorerMenu.ps1"
        $executablePath = Join-Path $TestDrive "recursive-unzip.exe"
        New-Item -ItemType File -Path $executablePath | Out-Null

        Mock New-Item { }
        Mock Set-ItemProperty { }
        Mock Set-Item { }
        Mock Write-Host { }

        & $scriptPath -ExecutablePath $executablePath

        $verbKey = "HKCU:\Software\Classes\SystemFileAssociations\.zip\shell\RecursiveUnzip"
        $commandKey = Join-Path $verbKey "command"
        $expectedCommand = ('"{0}" --delete-nested-zip --no-open "%1"' -f $executablePath)

        Should -Invoke Set-ItemProperty -Times 1 -Exactly -ParameterFilter {
            $Path -eq $verbKey -and $Name -eq "MultiSelectModel" -and $Value -eq "Player"
        }
        Should -Invoke Set-Item -Times 1 -Exactly -ParameterFilter {
            $Path -eq $commandKey -and $Value -eq $expectedCommand
        }
    }
}
