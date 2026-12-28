#Requires -Version 5.1
<#
.SYNOPSIS
    Збирає настільний застосунок Frankenstein (Tauri) та інсталятор NSIS.
.DESCRIPTION
    Скрипт збирає ядро bin\factory.exe, готує ресурси в desktop\src-tauri\resources командою
    «go run ./cmd/release pack» (config, код базових адаптерів, шрифти, ліцензії, package.json зі списком
    файлів версії) і зупиняється, якщо в переліку компонентів бракує залежності чи підпису. Далі записує desktop\src-tauri\target\bundle.override.json
    з bundle.resources та запускає cargo tauri build. Готові файли копіюються в dist\desktop\:
    Frankenstein.exe і Frankenstein-Setup.exe (встановлення для поточного користувача без UAC).
    Коли задано FRANKENSTEIN_RELEASE_KEY, у dist\desktop\update\ з'являється підписане оновлення тієї самої версії.
    Cargo та Tauri CLI беруться з %USERPROFILE%\.cargo\bin, навіть якщо його немає в PATH.
.PARAMETER SkipGo
    Не збирати ядро, а взяти наявний bin\factory.exe.
.PARAMETER StageOnly
    Лише зібрати ядро, підготувати ресурси й конфіг, без збірки Rust.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\build_desktop.ps1
    Повна збірка: ядро, ресурси, застосунок та інсталятор у dist\desktop\.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\build_desktop.ps1 -SkipGo -StageOnly
    Перевіряє підготовку ресурсів за кілька секунд, без збірки Go та Rust.
#>
[CmdletBinding()]
param(
    [switch]$SkipGo,
    [switch]$StageOnly
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$tauriDir = Join-Path $root 'desktop\src-tauri'
$factoryExe = Join-Path $root 'bin\factory.exe'
$resourcesDir = Join-Path $tauriDir 'resources'
$targetDir = Join-Path $tauriDir 'target'
$overridePath = Join-Path $targetDir 'bundle.override.json'
$nsisDir = Join-Path $targetDir 'release\bundle\nsis'
$distDir = Join-Path $root 'dist\desktop'
# Шляхи відносно desktop\src-tauri. Файл стає вказаним ім'ям, тека копіюється рекурсивно зі структурою.
$overrideJson = '{"bundle":{"resources":{"resources/factory.exe":"factory.exe","resources/package.json":"package.json",' +
    '"resources/.env.example":".env.example","resources/config":"config","resources/adapters":"adapters",' +
    '"resources/data/assets/fonts":"data/assets/fonts","resources/licenses":"licenses"}}}'

function Write-Step([string]$Text) {
    Write-Host "==> $Text" -ForegroundColor Cyan
}

# PowerShell 5.1 може перетворювати stderr нативних програм на помилки, тому успіх визначає лише код виходу.
function Invoke-Native([string]$What, [scriptblock]$Command) {
    $saved = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & $Command
    } finally {
        $ErrorActionPreference = $saved
    }
    if ($LASTEXITCODE -ne 0) {
        throw "$What завершився з кодом $LASTEXITCODE."
    }
}

function Assert-Command([string]$Name, [string]$Hint) {
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "Не знайдено $Name. $Hint"
    }
}

function Reset-Directory([string]$Path) {
    if (Test-Path -LiteralPath $Path) {
        Remove-Item -LiteralPath $Path -Recurse -Force
    }
    New-Item -ItemType Directory -Path $Path | Out-Null
}

function Invoke-GoBuild {
    Write-Step 'Ядро: go build -trimpath -o bin\factory.exe .\cmd\factory'
    Assert-Command 'go' 'Встановіть Go 1.23+ або запустіть скрипт з -SkipGo.'
    Push-Location -LiteralPath $root
    try {
        Invoke-Native 'go build (якщо bin\factory.exe запущено, зупиніть Workbench або додайте -SkipGo)' {
            go build -trimpath -o bin\factory.exe .\cmd\factory
        }
    } finally {
        Pop-Location
    }
}

function Show-CoreRevision {
    if (-not (Get-Command 'go' -ErrorAction SilentlyContinue)) {
        Write-Warning 'Go не знайдено: не можу показати, з якого коміту зібрано factory.exe.'
        return
    }
    $info = @(Invoke-Native 'go version -m' { go version -m $factoryExe })
    $revision = ''
    $modified = ''
    foreach ($line in $info) {
        if ("$line" -match 'vcs\.revision=(\S+)') { $revision = $Matches[1] }
        if ("$line" -match 'vcs\.modified=(\S+)') { $modified = $Matches[1] }
    }
    if ($revision -eq '') {
        Write-Warning 'У factory.exe немає vcs.revision: невідомо, який коміт потрапить в інсталятор.'
        return
    }
    Write-Host "    vcs.revision=$revision"
    Write-Host "    vcs.modified=$modified"
    if ($modified -eq 'true') {
        Write-Warning 'factory.exe зібрано з незакомічених змін (vcs.modified=true). Для релізу зберіть з чистого дерева.'
    }
}

function Add-CargoToPath {
    $cargoBin = Join-Path $env:USERPROFILE '.cargo\bin'
    if ((Test-Path -LiteralPath $cargoBin -PathType Container) -and -not $env:Path.StartsWith("$cargoBin;")) {
        $env:Path = "$cargoBin;$env:Path"
    }
}

function Copy-Resources {
    Write-Step "Ресурси: $resourcesDir"
    Assert-Command 'go' 'Пакет складає cmd\release, для нього потрібен Go 1.23+.'
    Add-CargoToPath
    $version = (Get-Content -LiteralPath (Join-Path $tauriDir 'tauri.conf.json') -Raw -Encoding UTF8 | ConvertFrom-Json).version
    Reset-Directory $resourcesDir
    Push-Location -LiteralPath $root
    try {
        Invoke-Native 'Перевірка пакета (go run ./cmd/release pack)' { go run ./cmd/release pack -dir $resourcesDir -version $version }
    } finally {
        Pop-Location
    }
    Copy-Item -LiteralPath $factoryExe -Destination (Join-Path $resourcesDir 'factory.exe')
    $count = @(Get-ChildItem -LiteralPath $resourcesDir -Recurse -File -Force).Count
    Write-Host "    Файлів підготовлено: $count"
}

function Write-BundleOverride {
    Write-Step "Конфіг ресурсів: $overridePath"
    if (-not (Test-Path -LiteralPath $targetDir -PathType Container)) {
        New-Item -ItemType Directory -Path $targetDir | Out-Null
    }
    [IO.File]::WriteAllText($overridePath, $overrideJson, (New-Object Text.UTF8Encoding $false))
}

function Invoke-TauriBuild {
    Add-CargoToPath
    Assert-Command 'cargo' 'Встановіть Rust stable (MSVC) через rustup.'
    Assert-Command 'cargo-tauri' 'Виконайте: cargo install tauri-cli --version "^2" --locked'
    # Старі інсталятори прибираються, щоб після збірки в теці лишився рівно один *-setup.exe.
    if (Test-Path -LiteralPath $nsisDir) {
        Remove-Item -LiteralPath $nsisDir -Recurse -Force
    }
    Write-Step 'Застосунок: cargo tauri build --bundles nsis (перша збірка триває кілька хвилин)'
    Push-Location -LiteralPath $tauriDir
    try {
        Invoke-Native 'cargo tauri build' {
            cargo tauri build --bundles nsis --config target\bundle.override.json
        }
    } finally {
        Pop-Location
    }
    Assert-Bootstrapper
}

# Інсталятор несе завантажувач WebView2, отриманий під час збірки: чужий або змінений файл не випускається.
function Assert-Bootstrapper {
    $nsi = Join-Path $targetDir 'release\nsis\x64\installer.nsi'
    $line = Select-String -LiteralPath $nsi -Pattern '^!define WEBVIEW2BOOTSTRAPPERPATH "(.+)"' -Encoding UTF8 | Select-Object -First 1
    if (-not $line) { throw 'В інсталяторі немає завантажувача WebView2.' }
    $file = $line.Matches[0].Groups[1].Value
    $sign = Get-AuthenticodeSignature -LiteralPath $file
    if ($sign.Status -ne 'Valid' -or $sign.SignerCertificate.Subject -notmatch 'O=Microsoft Corporation') {
        throw "Підпис завантажувача WebView2 не підтверджено: $($sign.Status)."
    }
}

function Copy-Artifacts {
    Write-Step "Артефакти: $distDir"
    $appExe = Join-Path $targetDir 'release\Frankenstein.exe'
    if (-not (Test-Path -LiteralPath $appExe -PathType Leaf)) {
        throw "Після збірки не знайдено $appExe."
    }
    $setups = @()
    if (Test-Path -LiteralPath $nsisDir -PathType Container) {
        $setups = @(Get-ChildItem -LiteralPath $nsisDir -Filter '*-setup.exe' -File)
    }
    if ($setups.Count -ne 1) {
        throw "Очікувався один *-setup.exe у $nsisDir, знайдено: $($setups.Count)."
    }
    if (-not (Test-Path -LiteralPath $distDir -PathType Container)) {
        New-Item -ItemType Directory -Path $distDir | Out-Null
    }
    $distApp = Join-Path $distDir 'Frankenstein.exe'
    $distSetup = Join-Path $distDir 'Frankenstein-Setup.exe'
    # Запущений exe не можна перезаписати, але можна перейменувати: старі файли відсуваються вбік.
    foreach ($pair in @(@($appExe, $distApp), @($setups[0].FullName, $distSetup))) {
        if (Test-Path -LiteralPath $pair[1]) {
            Rename-Item -LiteralPath $pair[1] -NewName ('{0}.old-{1}' -f (Split-Path -Leaf $pair[1]), [DateTime]::UtcNow.Ticks)
        }
        Copy-Item -LiteralPath $pair[0] -Destination $pair[1]
    }
    Get-ChildItem -LiteralPath $distDir -Filter '*.old-*' -File | ForEach-Object {
        try { Remove-Item -LiteralPath $_.FullName -Force -ErrorAction Stop } catch { Write-Verbose "Зайнятий файл лишається: $($_.Exception.Message)" }
    }
    $table = foreach ($file in @($distApp, $distSetup)) {
        $item = Get-Item -LiteralPath $file
        [pscustomobject]@{ 'Файл' = $item.FullName; 'Розмір, МБ' = [math]::Round($item.Length / 1MB, 1) }
    }
    $table | Format-Table -AutoSize | Out-String -Width 200 | Write-Host
}

# Те саме, що в Setup, одним підписаним комплектом для кнопки «Перевірити оновлення». Ключ лишається поза репозиторієм.
function Write-Update {
    $out = Join-Path $distDir 'update'
    if (-not $env:FRANKENSTEIN_RELEASE_KEY) {
        Write-Warning 'Оновлення для вже встановлених копій не зібрано: задайте FRANKENSTEIN_RELEASE_KEY (docs\DESKTOP_BUILD.md).'
        return
    }
    Write-Step "Оновлення: $out"
    $version = (Get-Content -LiteralPath (Join-Path $tauriDir 'tauri.conf.json') -Raw -Encoding UTF8 | ConvertFrom-Json).version
    Reset-Directory $out
    Push-Location -LiteralPath $root
    try {
        Invoke-Native 'Комплект оновлення (go run ./cmd/release kit)' {
            go run ./cmd/release kit -dir $resourcesDir -shell (Join-Path $distDir 'Frankenstein.exe') -version $version -out $out
        }
    } finally {
        Pop-Location
    }
}

if (-not (Test-Path -LiteralPath $tauriDir -PathType Container)) {
    throw "Не знайдено проєкт Tauri: $tauriDir."
}

# Змінні процесу відновлюються наприкінці, щоб запуск із відкритої консолі не змінював її середовище.
$envNames = @('GOCACHE', 'GOMODCACHE', 'GOPATH', 'GOTOOLCHAIN', 'Path')
$savedEnv = @{}
foreach ($name in $envNames) {
    $savedEnv[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
try {
    $env:GOCACHE = Join-Path $root '.cache\go-build'
    $env:GOMODCACHE = Join-Path $root '.cache\gomod'
    $env:GOPATH = Join-Path $root '.cache\gopath'
    $env:GOTOOLCHAIN = 'local'

    if ($SkipGo) {
        Write-Step 'Ядро: наявний bin\factory.exe (-SkipGo)'
        if (-not (Test-Path -LiteralPath $factoryExe -PathType Leaf)) {
            throw "Не знайдено $factoryExe. Запустіть скрипт без -SkipGo."
        }
    } else {
        Invoke-GoBuild
    }
    Show-CoreRevision
    Copy-Resources
    Write-BundleOverride

    if ($StageOnly) {
        Write-Host ''
        Write-Host "Готово (-StageOnly): ресурси в $resourcesDir, конфіг $overridePath."
        Write-Host 'Повна збірка: powershell -ExecutionPolicy Bypass -File scripts\build_desktop.ps1 -SkipGo'
    } else {
        Invoke-TauriBuild
        Copy-Artifacts
        Write-Update
        Write-Host 'Готово. Інсталятор встановлює застосунок у %LOCALAPPDATA%\Frankenstein без прав адміністратора.'
    }
} finally {
    foreach ($name in $envNames) {
        [Environment]::SetEnvironmentVariable($name, $savedEnv[$name], 'Process')
    }
}
