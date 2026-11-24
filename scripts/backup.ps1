#Requires -Version 5.1
<#
.SYNOPSIS
    Резервная копия проекта в backups\backup-<дата-время>.zip.

.DESCRIPTION
    Снимает рабочее дерево целиком (включая незакоммиченные и неотслеживаемые
    файлы), исключая .git, backups и артефакты сборки. Хранит последние -Keep копий.

.EXAMPLE
    .\scripts\backup.ps1
    .\scripts\backup.ps1 -Destination D:\backups -Keep 5
#>
[CmdletBinding()]
param(
    [string]$Destination,
    [ValidateRange(1, 365)]
    [int]$Keep = 10
)

$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
if (-not $Destination) { $Destination = Join-Path $root 'backups' }

$excludeDirs = @('.git', 'backups', 'bin', 'dist', 'node_modules', '.idea', '.vscode', 'tmp')

if (-not (Test-Path -LiteralPath $Destination)) {
    New-Item -ItemType Directory -Path $Destination -Force | Out-Null
}

$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$archive = Join-Path $Destination ("backup-{0}.zip" -f $stamp)
$staging = Join-Path ([System.IO.Path]::GetTempPath()) ("backup-{0}" -f $stamp)

New-Item -ItemType Directory -Path $staging -Force | Out-Null
try {
    Get-ChildItem -LiteralPath $root -Force |
        Where-Object { $excludeDirs -notcontains $_.Name -and $_.Name -notlike '*.zip' } |
        ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination $staging -Recurse -Force }

    $head = $null
    if (Test-Path -LiteralPath (Join-Path $root '.git')) {
        $head = (git -C $root rev-parse --short HEAD 2>$null)
    }
    $manifest = if ($head) { "commit: $head`ncreated: $stamp" } else { "commit: (no commits)`ncreated: $stamp" }
    Set-Content -LiteralPath (Join-Path $staging 'BACKUP-INFO.txt') -Value $manifest -Encoding UTF8

    Compress-Archive -Path (Join-Path $staging '*') -DestinationPath $archive -CompressionLevel Optimal -Force
}
finally {
    if (Test-Path -LiteralPath $staging) {
        Remove-Item -LiteralPath $staging -Recurse -Force -ErrorAction SilentlyContinue
    }
}

$old = @(Get-ChildItem -LiteralPath $Destination -Filter 'backup-*.zip' |
    Sort-Object LastWriteTime -Descending |
    Select-Object -Skip $Keep)
if ($old.Count -gt 0) { $old | Remove-Item -Force }

$sizeMb = [math]::Round((Get-Item -LiteralPath $archive).Length / 1MB, 2)
Write-Host ("Backup: {0} ({1} MB)" -f $archive, $sizeMb) -ForegroundColor Green
if ($old.Count -gt 0) { Write-Host ("Removed old backups: {0}" -f $old.Count) -ForegroundColor DarkGray }
