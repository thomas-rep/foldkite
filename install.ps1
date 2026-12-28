# SPDX-License-Identifier: GPL-3.0-only

<#
.SYNOPSIS
Installs, updates or removes Foldkite for the current user. Needs no administrator rights.

.DESCRIPTION
Downloads the latest release from GitHub, compares its SHA-256 checksum, copies
the program to %LOCALAPPDATA%\Programs\Foldkite, adds it to the Start menu and
starts it. It changes nothing else: no firewall rules, no security settings, no
start with Windows.

Received photos and the pairing are never touched, neither by an update nor by
-Uninstall.

.PARAMETER Zip
Installs from this file instead of downloading.

.PARAMETER NoStart
Does not start the program afterwards.

.PARAMETER Uninstall
Removes the program.
#>
param([string]$Zip, [switch]$NoStart, [switch]$Uninstall)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue' # the progress bar slows downloads down

$release = 'https://github.com/thomas-rep/foldkite/releases/latest/download/Foldkite-windows-x64.zip'
$folder = Join-Path $env:LOCALAPPDATA 'Programs\Foldkite'
$program = Join-Path $folder 'Foldkite.exe'
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'Foldkite.lnk'
$content = 'Foldkite.exe', 'CHANGELOG.md', 'LICENSE', 'THIRD-PARTY-LICENSES.txt', 'README.md', 'README.zh-CN.md'

# Ends the installed program. A transfer that is running continues after the next start.
function Stop-Installed {
    $running = @(Get-Process -Name Foldkite -ErrorAction SilentlyContinue)
    $others = @($running | Where-Object { $_.Path -ne $program })
    if ($others.Count -gt 0) {
        throw "Another copy of Foldkite is running: $($others[0].Path). Quit it from its icon in the notification area, then try again."
    }
    foreach ($process in $running) {
        Stop-Process -InputObject $process -Force
        $process.WaitForExit()
    }
}

if ($Uninstall) {
    Stop-Installed
    Remove-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name Foldkite -ErrorAction SilentlyContinue
    foreach ($path in @($shortcut) + ($content | ForEach-Object { Join-Path $folder $_ })) {
        if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path }
    }
    if ((Test-Path -LiteralPath $folder) -and -not (Get-ChildItem -LiteralPath $folder -Force)) { Remove-Item -LiteralPath $folder }
    Write-Output 'Foldkite has been removed. Received photos and the settings in %AppData%\Foldkite are still there.'
    return
}

if (-not [Environment]::Is64BitOperatingSystem -or [Environment]::OSVersion.Version.Major -lt 10) {
    throw 'Foldkite needs 64-bit Windows 10 or 11.'
}

$work = Join-Path ([IO.Path]::GetTempPath()) ('foldkite-' + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $work | Out-Null
try {
    if (-not $Zip) {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        $Zip = Join-Path $work 'Foldkite.zip'
        Invoke-WebRequest -UseBasicParsing -Uri $release -OutFile $Zip
        Invoke-WebRequest -UseBasicParsing -Uri "$release.sha256" -OutFile "$Zip.sha256"
        $expected = ((Get-Content -LiteralPath "$Zip.sha256" -Raw).Trim() -split '\s+')[0]
        $actual = (Get-FileHash -LiteralPath $Zip -Algorithm SHA256).Hash
        if ($actual -ne $expected) { throw "The download is damaged: its checksum is $actual instead of $expected. Nothing was installed." }
    }
    $unpacked = Join-Path $work 'unpacked'
    Expand-Archive -LiteralPath $Zip -DestinationPath $unpacked
    if (-not (Test-Path -LiteralPath (Join-Path $unpacked 'Foldkite.exe'))) { throw 'The zip does not contain Foldkite.exe. Nothing was installed.' }

    Stop-Installed
    New-Item -ItemType Directory -Path $folder -Force | Out-Null
    foreach ($name in $content) { Copy-Item -LiteralPath (Join-Path $unpacked $name) -Destination $folder -Force }
}
finally {
    Remove-Item -LiteralPath $work -Recurse -Force
}

$link = (New-Object -ComObject WScript.Shell).CreateShortcut($shortcut)
$link.TargetPath = $program
$link.WorkingDirectory = $folder
$link.Save()

$version = (Get-Item -LiteralPath $program).VersionInfo.ProductVersion
Write-Output "Foldkite $version is installed in $folder."
if (-not $NoStart) {
    Start-Process -FilePath $program
    Write-Output 'It is running. Scan the code in its window with the Foldkite app on the iPhone.'
}
