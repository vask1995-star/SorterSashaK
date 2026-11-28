#Requires -Version 5.1
<#
.SYNOPSIS
    Упаковка DrillingDispatcher.exe и rules.json в release\DrillingDispatcher_update.rar.

.DESCRIPTION
    Использует WinRAR (Rar.exe / WinRAR.exe), если он найден, иначе создаёт
    release\DrillingDispatcher_update.zip через Compress-Archive.

.EXAMPLE
    .\scripts\pack_release.ps1
#>
[CmdletBinding()]
param(
    [switch]$SkipBuild
)

$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$release = Join-Path $root 'release'
$rarArchive = Join-Path $release 'DrillingDispatcher_update.rar'
$zipArchive = Join-Path $release 'DrillingDispatcher_update.zip'
$items = @('DrillingDispatcher.exe', 'rules.json')
$exe = Join-Path $root 'DrillingDispatcher.exe'

if (-not $SkipBuild) {
    $go = 'C:\Program Files\Go\bin\go.exe'
    if (-not (Test-Path -LiteralPath $go)) {
        $cmd = Get-Command go -ErrorAction SilentlyContinue
        if ($cmd) { $go = $cmd.Source }
    }
    if (-not (Test-Path -LiteralPath $go)) {
        Write-Warning 'Go не найден — используется существующий DrillingDispatcher.exe'
    }
    else {
        Push-Location -LiteralPath $root
        try {
            $hash = (& git rev-parse --short HEAD 2>$null)
            if ($LASTEXITCODE -ne 0 -or -not $hash) { $hash = 'dev' }
            $hash = ($hash -join '').Trim()
            $buildTime = Get-Date -Format 'yyyy-MM-dd HH:mm'
            $ldflags = '-H windowsgui -s -w -X drilling-dispatcher/internal/web.BuildVersion=' + $hash +
                ' -X "drilling-dispatcher/internal/web.BuildTime=' + $buildTime + '"'
            & $go build -trimpath -ldflags $ldflags -o $exe ./cmd/app
            if ($LASTEXITCODE -ne 0) {
                throw ("go build завершился с кодом {0}" -f $LASTEXITCODE)
            }
            Write-Host ("Build: {0} · {1}" -f $hash, $buildTime) -ForegroundColor Cyan
        }
        finally {
            Pop-Location
        }
    }
}

if (-not (Test-Path -LiteralPath $release)) {
    New-Item -ItemType Directory -Path $release -Force | Out-Null
}
foreach ($old in @($rarArchive, $zipArchive)) {
    if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force }
}

$missing = @($items | Where-Object { -not (Test-Path -LiteralPath (Join-Path $root $_)) })
if ($missing.Count -gt 0) {
    throw ("Не найдены файлы для упаковки: {0}" -f ($missing -join ', '))
}

$rarCandidates = @(
    'C:\Program Files\WinRAR\Rar.exe',
    'C:\Program Files (x86)\WinRAR\Rar.exe',
    'C:\Program Files\WinRAR\WinRAR.exe',
    'C:\Program Files (x86)\WinRAR\WinRAR.exe'
)
$rar = $rarCandidates | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
if (-not $rar) {
    $cmd = Get-Command rar -ErrorAction SilentlyContinue
    if ($cmd) { $rar = $cmd.Source }
}

$archive = $zipArchive
if ($rar) {
    Push-Location -LiteralPath $root
    try {
        & $rar a -ep1 -idq $rarArchive DrillingDispatcher.exe rules.json | Out-Null
        if ($LASTEXITCODE -ne 0 -and $LASTEXITCODE -ne 1) {
            throw ("WinRAR завершился с кодом {0}" -f $LASTEXITCODE)
        }
    }
    finally {
        Pop-Location
    }
    if (Test-Path -LiteralPath $rarArchive) { $archive = $rarArchive }
    else { Write-Warning 'RAR не создан, переключаюсь на ZIP' }
}

if ($archive -eq $zipArchive) {
    $sources = @($items | ForEach-Object { Join-Path $root $_ })
    Compress-Archive -LiteralPath $sources -DestinationPath $zipArchive -CompressionLevel Optimal -Force
}

$sizeMb = [math]::Round((Get-Item -LiteralPath $archive).Length / 1MB, 2)
Write-Host ("Release: {0} ({1} MB)" -f $archive, $sizeMb) -ForegroundColor Green
