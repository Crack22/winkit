# WinKit Windows 冒烟测试：只动 HKCU 临时测试键，验证 apply -> revert 完全还原。
# 用法: pwsh scripts/smoke.ps1 -Exe .\winkit.exe
param([string]$Exe = ".\winkit.exe")
$ErrorActionPreference = "Stop"

$key = "HKCU:\Software\WinKitTest"
$backupDir = Join-Path $env:RUNNER_TEMP "winkit-backups"
if (-not $env:RUNNER_TEMP) { $backupDir = Join-Path $env:TEMP "winkit-backups" }
$profilePath = Join-Path $env:TEMP "winkit-smoke.yaml"

# 预置：Probe=1 已存在，NewVal 不存在
New-Item -Path $key -Force | Out-Null
Set-ItemProperty -Path $key -Name Probe -Value 1 -Type DWord
Remove-ItemProperty -Path $key -Name NewVal -ErrorAction SilentlyContinue

@"
name: smoke
description: {zh: 冒烟测试, en: smoke test}
tweaks:
  - id: probe
    kind: registry
    risk: low
    description: {zh: 测试键 Probe, en: test value Probe}
    hive: HKCU
    path: Software\WinKitTest
    name: Probe
    value_type: dword
    value: "42"
  - id: newval
    kind: registry
    risk: low
    description: {zh: 测试键 NewVal, en: test value NewVal}
    hive: HKCU
    path: Software\WinKitTest
    name: NewVal
    value_type: dword
    value: "7"
"@ | Set-Content -Path $profilePath -Encoding UTF8

try {
    & $Exe apply $profilePath --dry-run
    if ($LASTEXITCODE -ne 0) { throw "dry-run 失败" }
    if ((Get-ItemProperty -Path $key -Name Probe).Probe -ne 1) { throw "dry-run 不应有副作用" }

    & $Exe apply $profilePath --yes -backup-dir $backupDir
    if ($LASTEXITCODE -ne 0) { throw "apply 失败" }
    if ((Get-ItemProperty -Path $key -Name Probe).Probe -ne 42) { throw "apply 后 Probe 应为 42" }
    if ((Get-ItemProperty -Path $key -Name NewVal).NewVal -ne 7) { throw "apply 后 NewVal 应为 7" }

    & $Exe revert last -backup-dir $backupDir
    if ($LASTEXITCODE -ne 0) { throw "revert 失败" }
    if ((Get-ItemProperty -Path $key -Name Probe).Probe -ne 1) { throw "revert 后 Probe 应还原为 1" }
    $props = (Get-Item -Path $key).Property
    if ($props -contains "NewVal") { throw "revert 后 NewVal 应被删除（原本不存在）" }

    Write-Host "SMOKE OK: apply -> revert 完全还原"
} finally {
    Remove-Item -Path $key -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item -Path $profilePath -Force -ErrorAction SilentlyContinue
}
