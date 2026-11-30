//go:build windows

package outlook

// listScript lists mailbox items without touching their bodies.
const listScript = `
$ErrorActionPreference = 'Stop'
$cfg = Get-Content -LiteralPath $env:OUTLOOK_CFG -Raw -Encoding UTF8 | ConvertFrom-Json
$outlook = [Runtime.InteropServices.Marshal]::GetActiveObject('Outlook.Application')
$ns = $outlook.GetNamespace('MAPI')
$folder = $ns.GetDefaultFolder(6)
$parts = @($cfg.Folder -split '[\\/]' | Where-Object { $_ -ne '' })
foreach ($part in $parts) {
  if ($part -eq 'Inbox' -or $part -eq 'Входящие') { continue }
  try { $next = $folder.Folders.Item($part) } catch { throw ("Outlook folder not found: " + $part) }
  $folder = $next
}
$cutoff = (Get-Date).Date.AddDays(-1 * [int]$cfg.Days)
$items = $folder.Items
$sorted = $true
try { $items.Sort('[ReceivedTime]', $true) } catch { $sorted = $false }
$result = New-Object System.Collections.ArrayList
foreach ($item in $items) {
  try {
    if ([int]$item.Class -ne 43) { continue }
    $received = $item.ReceivedTime
    $receivedText = ''
    if ($null -ne $received) { $receivedText = $received.ToString('yyyy-MM-dd HH:mm:ss') }
    if ($null -ne $received -and $received -lt $cutoff) {
      if ($sorted) { break } else { continue }
    }
    if ($cfg.Unread -and -not $item.UnRead) { continue }
    $cats = ''
    if ($null -ne $item.Categories) { $cats = [string]$item.Categories }
    if ($cats -match 'Dispatched') { continue }
    $atts = @()
    foreach ($att in $item.Attachments) { $atts += [string]$att.FileName }
    $null = $result.Add([pscustomobject]@{
      EntryID = [string]$item.EntryID
      Subject = [string]$item.Subject
      Received = $receivedText
      Attachments = $atts
    })
  } catch { continue }
}
if ($result.Count -eq 0) { Write-Output '[]' } else { Write-Output ($result | ConvertTo-Json -Depth 4 -Compress) }
`

// exportScript saves only the matched items as .msg (olMSG = 3) and tags them.
const exportScript = `
$ErrorActionPreference = 'Stop'
$cfg = Get-Content -LiteralPath $env:OUTLOOK_CFG -Raw -Encoding UTF8 | ConvertFrom-Json
$outlook = [Runtime.InteropServices.Marshal]::GetActiveObject('Outlook.Application')
$ns = $outlook.GetNamespace('MAPI')
$dest = [string]$cfg.Dest
if (-not (Test-Path -LiteralPath $dest)) { $null = New-Item -ItemType Directory -Path $dest -Force }
$saved = New-Object System.Collections.ArrayList
foreach ($entry in $cfg.Items) {
  try {
    $item = $ns.GetItemFromID([string]$entry.id)
    $name = [string]$entry.file
    $stem = [IO.Path]::GetFileNameWithoutExtension($name)
    $target = Join-Path $dest $name
    $counter = 1
    while (Test-Path -LiteralPath $target) {
      $target = Join-Path $dest ($stem + '_' + $counter + '.msg')
      $counter = $counter + 1
    }
    $item.SaveAs($target, 3)
    if (-not (Test-Path -LiteralPath $target)) { throw 'SaveAs did not produce output file' }
    $errMsg = ''
    $cats = ''
    if ($null -ne $item.Categories) { $cats = [string]$item.Categories }
    if ($cats -notmatch 'Dispatched') {
      if ($cats.Trim() -ne '') { $item.Categories = $cats + '; Dispatched' } else { $item.Categories = 'Dispatched' }
      try {
        $item.Save()
      } catch {
        $errMsg = 'Save category failed: ' + [string]$_.Exception.Message
      }
    }
    $null = $saved.Add([pscustomobject]@{ Id = [string]$entry.id; File = [IO.Path]::GetFileName($target); Error = $errMsg })
  } catch {
    $null = $saved.Add([pscustomobject]@{ Id = [string]$entry.id; File = ''; Error = [string]$_.Exception.Message })
  }
}
if ($saved.Count -eq 0) { Write-Output '[]' } else { Write-Output ($saved | ConvertTo-Json -Depth 3 -Compress) }
`
