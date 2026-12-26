#Requires -Version 5.1
<#
.SYNOPSIS
    Builds whisper-cli.exe with Vulkan (whisper.cpp, MIT) into tools\whisper-cpp\.
.DESCRIPTION
    whisper.cpp publishes no Windows Vulkan build. This script pins one commit of its source and one
    Vulkan SDK (SHA-256), unpacks the SDK into the work folder without registering it in Windows and
    links everything statically. Needs Visual Studio Build Tools with C++ and CMake, about 3 GB of
    temporary space and no administrator rights. The model: scripts\install_whisper_vulkan.ps1 -Download.
#>
[CmdletBinding()]
param(
    [string]$Root = '',
    [string]$WorkDir = '',
    [int]$Jobs = [Math]::Max(1, [Environment]::ProcessorCount - 2)
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$tag = 'v1.9.6'
$commit = '96ec4d9823e9d0211944172da35f9f29134af990'
$sdkVersion = '1.4.370.0'
$sdkSha = '05b984f7279c82b5e4cee9db326ade1f759230fa07a37f5f1f486f158f3a4102'

if (-not $Root) { $Root = Split-Path -Parent $PSScriptRoot }
if (-not $WorkDir) { $WorkDir = Join-Path ([IO.Path]::GetTempPath()) 'farms-whisper-build' }
New-Item -ItemType Directory -Force -Path $WorkDir | Out-Null

# PowerShell 5.1 turns redirected stderr of native tools into errors: only the exit code counts.
function Invoke-Native([string]$What, [scriptblock]$Command) {
    $saved = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try { & $Command | Out-Host } finally { $ErrorActionPreference = $saved }
    if ($LASTEXITCODE -ne 0) { throw "$What failed with code $LASTEXITCODE" }
}

$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
if (-not (Test-Path -LiteralPath $vswhere)) { throw 'Visual Studio Build Tools not found' }
$vs = & $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
$cmakeRoot = Join-Path $vs 'Common7\IDE\CommonExtensions\Microsoft\CMake'
$cmake = Join-Path $cmakeRoot 'CMake\bin\cmake.exe'
$ninja = Join-Path $cmakeRoot 'Ninja\ninja.exe'
if (-not (Test-Path -LiteralPath $cmake) -or -not (Test-Path -LiteralPath $ninja)) {
    throw 'Add the "C++ CMake tools for Windows" component to Visual Studio Build Tools'
}

$sdk = Join-Path $WorkDir "VulkanSDK-$sdkVersion"
if (-not (Test-Path -LiteralPath (Join-Path $sdk 'Bin\glslc.exe'))) {
    $setup = Join-Path $WorkDir "vulkansdk-$sdkVersion.exe"
    if (-not (Test-Path -LiteralPath $setup)) {
        Write-Output "==> Vulkan SDK $sdkVersion"
        Invoke-WebRequest -Uri "https://sdk.lunarg.com/sdk/download/$sdkVersion/windows/vulkansdk-windows-X64-$sdkVersion.exe" -OutFile $setup -UseBasicParsing
    }
    $got = (Get-FileHash -LiteralPath $setup -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($got -ne $sdkSha) {
        Remove-Item -LiteralPath $setup -Force
        throw "FAIL SHA256 Vulkan SDK: got $got expected $sdkSha"
    }
    # copy_only=1 only unpacks files: no registry, PATH or administrator rights.
    $saved = $env:__COMPAT_LAYER
    $env:__COMPAT_LAYER = 'RunAsInvoker'
    try {
        Invoke-Native 'Vulkan SDK unpacking' { & $setup --root $sdk --accept-licenses --default-answer --confirm-command install copy_only=1 }
    } finally { $env:__COMPAT_LAYER = $saved }
}

$src = Join-Path $WorkDir "whisper.cpp-$tag"
if (-not (Test-Path -LiteralPath (Join-Path $src '.git'))) {
    Invoke-Native 'git clone' { git -c advice.detachedHead=false clone --quiet --depth 1 --branch $tag https://github.com/ggml-org/whisper.cpp $src }
}
$head = (& git -C $src rev-parse HEAD).Trim()
if ($head -ne $commit) { throw "REFUSED: $tag is $head, expected $commit" }

# cl.exe, link.exe and the Windows SDK come from the environment of vcvars64.bat.
$vcvars = Join-Path $vs 'VC\Auxiliary\Build\vcvars64.bat'
foreach ($line in (& cmd.exe /d /c "`"$vcvars`" >nul && set")) {
    if ($line -match '^([^=]+)=(.*)$') { [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2], 'Process') }
}
$env:VULKAN_SDK = $sdk
$env:PATH = (Join-Path $sdk 'Bin') + ';' + $env:PATH
$out = Join-Path $WorkDir 'build'
Write-Output "==> whisper.cpp $tag ($commit)"
Invoke-Native 'cmake configure' {
    & $cmake -S $src -B $out -G Ninja "-DCMAKE_MAKE_PROGRAM=$ninja" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF `
        -DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreaded -DGGML_VULKAN=ON -DGGML_OPENMP=OFF -DGGML_NATIVE=OFF `
        -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF
}
Invoke-Native 'cmake build' { & $cmake --build $out --target whisper-cli --parallel $Jobs }

$cli = Join-Path $out 'bin\whisper-cli.exe'
if (-not (Test-Path -LiteralPath $cli)) { throw "whisper-cli.exe not found in $out" }
$dest = Join-Path $Root 'tools\whisper-cpp'
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item -LiteralPath $cli -Destination (Join-Path $dest 'whisper-cli.exe') -Force
Copy-Item -LiteralPath (Join-Path $src 'LICENSE') -Destination (Join-Path $dest 'LICENSE') -Force
$sha = (Get-FileHash -LiteralPath $cli -Algorithm SHA256).Hash.ToLowerInvariant()
Write-Output "OK whisper-cli.exe $tag Vulkan -> $dest"
Write-Output "SHA256 $sha"
Write-Output "The work folder can be deleted: $WorkDir"
