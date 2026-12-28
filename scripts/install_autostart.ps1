#Requires -Version 5.1
<#
.SYNOPSIS
    Реєструє автозапуск Farm Workbench у Windows (AtLogOn, HeadlessS4U або Service).
.DESCRIPTION
    Режими:
      - AtLogOn (типово): інтерактивне завдання Планувальника з autostart_loop.ps1
        (затримка 30 с після входу). Потрібне для Camoufox, AMD AMF та LM Studio.
      - HeadlessS4U: завдання Планувальника -AtStartup з LogonType S4U без пароля.
        Запускає лише headless-ядро (factory.exe daemon). Без сесії робочого столу,
        інтерактивного браузера й GPU-енкодерів, що потребують desktop-сесії.
      - Service: служба Windows FarmWorkbench через sc.exe (потрібні права адміністратора).
        Також headless-only: factory.exe daemon --root ... сам працює за протоколом служби Windows,
        без GUI, Camoufox та AMF. Служба працює від віртуального облікового запису
        NT SERVICE\FarmWorkbench без прав адміністратора й без пароля: читає теку проєкту,
        змінює лише data, temp, logs, outbox, backups і кеш uv.
        Причина невдалого старту — logs\service.log.
    Жодні паролі Windows не запитуються і не зберігаються в скриптах, .env, БД чи логах.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\install_autostart.ps1 -Mode AtLogOn -WhatIf
    powershell -ExecutionPolicy Bypass -File scripts\install_autostart.ps1 -Mode HeadlessS4U -WhatIf
    powershell -ExecutionPolicy Bypass -File scripts\install_autostart.ps1 -Mode Service -WhatIf
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [ValidateSet('AtLogOn', 'HeadlessS4U', 'Service')]
    [string]$Mode = 'AtLogOn',
    [ValidateNotNullOrEmpty()]
    [string]$TaskName = 'Farm Workbench',
    [ValidateNotNullOrEmpty()]
    [string]$ServiceName = 'FarmWorkbench'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Test-IsAdministrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

$root = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).ProviderPath
$exe = Join-Path $root 'bin\factory.exe'
$envFile = Join-Path $root '.env'
$loop = Join-Path $PSScriptRoot 'autostart_loop.ps1'

$required = @($exe, $envFile)
if ($Mode -eq 'AtLogOn') {
    $required += $loop
}
foreach ($file in $required) {
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
        throw "Не знайдено $file. Спершу запустіть start_factory.bat та перевірте Workbench."
    }
}

$user = [Security.Principal.WindowsIdentity]::GetCurrent().Name

# Ядро без вашого сеансу не може відкрити ключі, зашифровані для вас. Воно отримує окрему копію, доступну
# лише службі, вам та адміністраторам. Вимкнути: «Налаштування → Підключення → Захист ключів».
function Grant-ServiceKeys {
    & $exe secrets service-on --root $root | Out-Host
    if ($LASTEXITCODE -ne 0) {
        Write-Warning "Фонове ядро не отримало ключів. Відкрийте Workbench і дозвольте доступ у «Налаштування → Підключення → Захист ключів»."
    }
}

switch ($Mode) {
    'AtLogOn' {
        $shell = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
        $arguments = '-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "{0}"' -f $loop
        $action = New-ScheduledTaskAction -Execute $shell -Argument $arguments -WorkingDirectory $root
        $trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
        $trigger.Delay = 'PT30S'
        # Camoufox, відеокодер AMD AMF та LM Studio потребують інтерактивного сеансу користувача.
        $principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
        $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
            -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) `
            -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)

        if ($PSCmdlet.ShouldProcess("$TaskName ($user, AtLogOn)", 'Зареєструвати інтерактивне завдання Планувальника')) {
            Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings `
                -Description "Farm Workbench (AtLogOn). Проєкт $root" -Force | Out-Null
            Write-Output "Готово (AtLogOn). Workbench запуститься через 30 с після входу в Windows."
            Write-Output "Примітка: Camoufox та AMD AMF працюють лише в інтерактивній сесії користувача."
            Write-Output "Запустити зараз: Start-ScheduledTask -TaskName '$TaskName'"
        }
    }
    'HeadlessS4U' {
        $daemonArgs = 'daemon --root "{0}"' -f $root
        $action = New-ScheduledTaskAction -Execute $exe -Argument $daemonArgs -WorkingDirectory $root
        $trigger = New-ScheduledTaskTrigger -AtStartup
        # S4U не потребує збереження пароля Windows і працює без інтерактивного робочого столу.
        $principal = New-ScheduledTaskPrincipal -UserId $user -LogonType S4U -RunLevel Limited
        $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
            -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) `
            -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)

        Write-Warning "Режим HeadlessS4U працює без інтерактивної сесії: Camoufox та GPU-кодери (AMD AMF), що потребують робочого столу, недоступні."
        if ($PSCmdlet.ShouldProcess("$TaskName ($user, HeadlessS4U)", 'Зареєструвати headless-завдання Планувальника (AtStartup + S4U, без пароля)')) {
            Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings `
                -Description "Farm Workbench Headless S4U (factory.exe daemon). Проєкт $root" -Force | Out-Null
            Grant-ServiceKeys
            Write-Output "Готово (HeadlessS4U). Headless-демон стартуватиме при завантаженні Windows без збереження пароля."
            Write-Output "Запустити зараз: Start-ScheduledTask -TaskName '$TaskName'"
        }
    }
    'Service' {
        $isAdmin = Test-IsAdministrator
        if (-not $isAdmin) {
            $msg = "Режим Service потребує прав адміністратора (запустіть PowerShell від імені адміністратора)."
            if ($WhatIfPreference) {
                Write-Warning $msg
            } else {
                throw $msg
            }
        }
        $binPath = '"{0}" daemon --root "{1}"' -f $exe, $root
        # PowerShell 5.1 не екранує внутрішні лапки для native-команд, а без них шлях із пробілом зламає службу.
        $binPathArg = $binPath.Replace('"', '\"')
        $exists = $false
        $null = & sc.exe query $ServiceName 2>&1
        if ($LASTEXITCODE -eq 0) {
            $exists = $true
        }
        $account = "NT SERVICE\$ServiceName"
        $verb = if ($exists) { 'Оновити' } else { 'Створити' }
        Write-Warning "Режим Service є headless-only: інтерактивний браузер Camoufox, GUI та апаратний кодер AMD AMF недоступні в Session 0."
        if ($PSCmdlet.ShouldProcess("$ServiceName ($binPath, $account)", "$verb службу Windows")) {
            if ($exists) {
                & sc.exe config $ServiceName binPath= $binPathArg obj= $account start= auto DisplayName= "Farm Workbench (Headless)" | Out-Host
            } else {
                & sc.exe create $ServiceName binPath= $binPathArg obj= $account start= auto DisplayName= "Farm Workbench (Headless)" | Out-Host
            }
            if ($LASTEXITCODE -ne 0) {
                throw "Не вдалося налаштувати службу '$ServiceName' (код sc.exe: $LASTEXITCODE)."
            }
            # Обліковий запис служби з'являється разом із нею. Права успадковують усі файли тек.
            & icacls.exe $root /grant:r "${account}:(OI)(CI)RX" /q | Out-Host
            if ($LASTEXITCODE -ne 0) { throw "Не вдалося надати службі доступ до $root (код icacls: $LASTEXITCODE)." }
            foreach ($name in @('data', 'temp', 'logs', 'outbox', 'backups', 'tools\python-cache')) {
                $dir = Join-Path $root $name
                New-Item -ItemType Directory -Force -Path $dir | Out-Null
                & icacls.exe $dir /grant:r "${account}:(OI)(CI)M" /q | Out-Host
                if ($LASTEXITCODE -ne 0) { throw "Не вдалося надати службі запис у $dir (код icacls: $LASTEXITCODE)." }
            }
            # Перезапуск після збою. failureflag потрібен, бо демон сам повідомляє код помилки, а не падає.
            & sc.exe failure $ServiceName reset= 86400 actions= restart/5000/restart/60000/restart/300000 | Out-Host
            if ($LASTEXITCODE -eq 0) { & sc.exe failureflag $ServiceName 1 | Out-Host }
            if ($LASTEXITCODE -ne 0) {
                Write-Warning "Автоперезапуск служби після збою не налаштовано (код sc.exe: $LASTEXITCODE)."
            }
            & sc.exe description $ServiceName "Farm Workbench headless daemon (no GUI, Camoufox, or AMD AMF). Root: $root" | Out-Host
            Grant-ServiceKeys
            Write-Output "Готово (Service). Службу '$ServiceName' налаштовано (автоматичний запуск, headless-only)."
            Write-Output "Керування: sc.exe start $ServiceName | sc.exe stop $ServiceName"
        }
    }
}
