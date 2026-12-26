#Requires -Version 5.1
<#
.SYNOPSIS
    Надсилає перевірений знімок SQLite у зовнішній репозиторій restic.
.DESCRIPTION
    Читає FACTORY_BACKUP_FILE, RESTIC_REPOSITORY та RESTIC_PASSWORD_FILE зі змінних середовища
    (або параметрів). Пароль передається виключно через --password-file і ніколи не потрапляє
    в аргументи командного рядка чи логи.
    Примітка: знімок SQLite НЕ містить відео, обкладинок, інших медіа або файлу .env.
#>
[CmdletBinding(SupportsShouldProcess = $true)]
param(
    [string]$BackupFile = $env:FACTORY_BACKUP_FILE,
    [string]$Repository = $env:RESTIC_REPOSITORY,
    [string]$PasswordFile = $env:RESTIC_PASSWORD_FILE
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if ([string]::IsNullOrWhiteSpace($BackupFile)) {
    throw 'FACTORY_BACKUP_FILE не задано.'
}
if ([string]::IsNullOrWhiteSpace($Repository)) {
    throw 'RESTIC_REPOSITORY не задано.'
}
if ([string]::IsNullOrWhiteSpace($PasswordFile)) {
    throw 'RESTIC_PASSWORD_FILE не задано.'
}

if (-not (Test-Path -LiteralPath $BackupFile -PathType Leaf)) {
    throw "Файл бекапу не знайдено: $BackupFile"
}
if (-not (Test-Path -LiteralPath $PasswordFile -PathType Leaf)) {
    throw "Файл пароля restic не знайдено: $PasswordFile"
}

$pwItem = Get-Item -LiteralPath $PasswordFile
if ($pwItem.Length -le 0) {
    throw 'Файл пароля restic порожній.'
}
$pwText = [System.IO.File]::ReadAllText($PasswordFile)
if ([string]::IsNullOrWhiteSpace($pwText)) {
    throw 'Файл пароля restic містить лише пробіли.'
}
$pwText = $null

# Перевіряємо права доступу до файла пароля й попереджаємо, якщо доступ надто широкий.
try {
    $acl = Get-Acl -LiteralPath $PasswordFile
    $riskyIdentities = @('Everyone', 'BUILTIN\Users', 'Authenticated Users', 'NT AUTHORITY\Authenticated Users', 'S-1-1-0', 'S-1-5-11', 'S-1-5-32-545')
    foreach ($rule in $acl.Access) {
        if ($rule.AccessControlType -ne 'Allow') { continue }
        $idStr = $rule.IdentityReference.Value
        foreach ($risky in $riskyIdentities) {
            if ($idStr -ieq $risky) {
                Write-Warning "Надто широкі права на файл пароля restic ($idStr). Обмежте ACL лише до поточного користувача."
                break
            }
        }
    }
} catch {
    Write-Warning 'Не вдалося перевірити ACL файла пароля restic.'
}

$resolvedBackup = (Resolve-Path -LiteralPath $BackupFile).Path
$resolvedPwFile = (Resolve-Path -LiteralPath $PasswordFile).Path

if ($PSCmdlet.ShouldProcess($Repository, "restic backup --password-file <redacted> $resolvedBackup")) {
    # Встановлений у систему restic має перевагу, інакше — закріплена копія з tools\restic.
    $restic = @(Get-Command restic -ErrorAction SilentlyContinue)
    if ($restic.Count -eq 0) {
        $restic = @(Get-Command (Join-Path (Split-Path -Parent $PSScriptRoot) 'tools\restic\restic*.exe') -ErrorAction SilentlyContinue)
    }
    if ($restic.Count -eq 0) {
        throw 'restic не знайдено. Запустіть scripts\install_android_tools.ps1 -Download перед запуском бекапу.'
    }
    if (Test-Path -LiteralPath $Repository) { $Repository = (Resolve-Path -LiteralPath $Repository).ProviderPath }
    # Лише ім'я файла: з повним шляхом restic зберігає й права тек C:\Users..., а відновлення на них падає.
    Push-Location -LiteralPath (Split-Path -Parent $resolvedBackup)
    try {
        & $restic[0].Source backup --password-file $resolvedPwFile --repo $Repository (Split-Path -Leaf $resolvedBackup)
    } finally { Pop-Location }
    if ($LASTEXITCODE -ne 0) {
        throw "restic backup завершився з кодом $LASTEXITCODE"
    }
    Write-Output "restic backup виконано: $(Split-Path -Leaf $resolvedBackup)"
}
