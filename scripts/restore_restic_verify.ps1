#Requires -Version 5.1
<#
.SYNOPSIS
    Відновлює останній знімок SQLite із restic у нову теку та перевіряє PRAGMA quick_check.
.DESCRIPTION
    Використовує RESTIC_REPOSITORY і RESTIC_PASSWORD_FILE (--password-file).
    Пароль ніколи не передається в аргументах командного рядка чи логах.
    ПРИМІТКА: знімок бази даних НЕ містить відео, обкладинок, медіа або файлу .env.
#>
[CmdletBinding(SupportsShouldProcess = $true)]
param(
    [string]$TargetDir,
    [string]$Repository = $env:RESTIC_REPOSITORY,
    [string]$PasswordFile = $env:RESTIC_PASSWORD_FILE,
    [string]$Snapshot = 'latest'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if ([string]::IsNullOrWhiteSpace($Repository)) {
    throw 'RESTIC_REPOSITORY не задано.'
}
if ([string]::IsNullOrWhiteSpace($PasswordFile)) {
    throw 'RESTIC_PASSWORD_FILE не задано.'
}
if (-not (Test-Path -LiteralPath $PasswordFile -PathType Leaf)) {
    throw "Файл пароля restic не знайдено: $PasswordFile"
}
$pwItem = Get-Item -LiteralPath $PasswordFile
if ($pwItem.Length -le 0) {
    throw 'Файл пароля restic порожній.'
}

if ([string]::IsNullOrWhiteSpace($TargetDir)) {
    $stamp = (Get-Date).ToUniversalTime().ToString('yyyyMMdd_HHmmss')
    $TargetDir = Join-Path ([System.IO.Path]::GetTempPath()) "factory_restic_verify_$stamp"
}

if (Test-Path -LiteralPath $TargetDir) {
    $existing = @(Get-ChildItem -LiteralPath $TargetDir -Force -ErrorAction Stop)
    if ($existing.Count -gt 0) {
        throw "Цільова тека відновлення не порожня: $TargetDir"
    }
}

Write-Output 'Примітка: знімок бази даних НЕ містить відео, обкладинок, медіа або файлу .env.'

$resolvedPwFile = (Resolve-Path -LiteralPath $PasswordFile).Path
if ($PSCmdlet.ShouldProcess($TargetDir, "restic restore $Snapshot --password-file <redacted> --repo $Repository")) {
    if (-not (Test-Path -LiteralPath $TargetDir)) {
        New-Item -ItemType Directory -Path $TargetDir -Force | Out-Null
    }
    $restic = Get-Command restic -ErrorAction SilentlyContinue
    if (-not $restic) {
        throw 'Команду restic не знайдено в PATH. Встановіть restic перед перевіркою відновлення.'
    }
    & $restic.Source restore $Snapshot --password-file $resolvedPwFile --repo $Repository --target $TargetDir
    if ($LASTEXITCODE -ne 0) {
        throw "restic restore завершився з кодом $LASTEXITCODE"
    }

    $dbs = @(Get-ChildItem -LiteralPath $TargetDir -Filter 'factory_*.db' -File -Recurse | Sort-Object Name)
    if ($dbs.Count -eq 0) {
        throw "У відновленій теці не знайдено файлів factory_*.db: $TargetDir"
    }

    $python = Get-Command python -ErrorAction SilentlyContinue
    if (-not $python) {
        throw 'python не знайдено в PATH для перевірки PRAGMA quick_check.'
    }

    $latestDb = $dbs[$dbs.Count - 1]
    $pyCode = 'import sqlite3, sys; con = sqlite3.connect("file:" + sys.argv[1].replace("\\", "/") + "?mode=ro&immutable=1", uri=True); row = con.execute("PRAGMA quick_check").fetchone(); con.close(); print(row[0] if row else "error"); sys.exit(0 if row and row[0] == "ok" else 1)'
    $checkOut = (& $python.Source -c $pyCode $latestDb.FullName 2>&1) -join ' '
    if ($LASTEXITCODE -ne 0 -or $checkOut.Trim() -ne 'ok') {
        throw "PRAGMA quick_check не пройдено для $($latestDb.Name): $checkOut"
    }

    Write-Output "OK: відновлено $($latestDb.Name) у $TargetDir (PRAGMA quick_check=ok)"
}
