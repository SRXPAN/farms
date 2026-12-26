param(
    [string[]]$Master = @(),
    [string]$MasterDir = "",
    [int]$Count = 10,
    [string]$Encoders = "libx264,h264_amf",
    [string]$FactoryBin = "bin\factory.exe",
    [switch]$GenerateSynthetic
)

$ErrorActionPreference = "Stop"

function Resolve-Tool([string]$Name) {
    $local = Join-Path $PSScriptRoot "..\tools\ffmpeg\$Name.exe"
    if (Test-Path $local) {
        return (Resolve-Path $local).Path
    }
    $cmd = Get-Command $Name -ErrorAction SilentlyContinue
    if ($cmd) {
        return $cmd.Source
    }
    throw "$Name not found in tools\ffmpeg or PATH"
}

if ($Count -lt 1) {
    throw "-Count must be >= 1 (got $Count)"
}

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$binPath = if ([System.IO.Path]::IsPathRooted($FactoryBin)) { $FactoryBin } else { Join-Path $repoRoot $FactoryBin }
if (-not (Test-Path $binPath)) {
    throw "Factory binary not found: $binPath"
}

$ffmpeg = Resolve-Tool "ffmpeg"
$ffprobe = Resolve-Tool "ffprobe"

if ($GenerateSynthetic) {
    $workDir = Join-Path $repoRoot "temp\vmaf"
    New-Item -ItemType Directory -Force -Path $workDir | Out-Null
    $colors = @("0x1e293b", "0x334155", "0x0f766e", "0x1d4ed8", "0x7c2d12",
                "0x3f6212", "0x4c1d95", "0x831843", "0x164e63", "0x374151")
    Write-Host "Generating $Count different synthetic 9:16 montages (1080x1920, 30 fps)..."
    for ($m = 0; $m -lt $Count; $m++) {
        # Shot order, noise and motion change with every montage: each one is a different encoding task.
        $inputs = @()
        $labels = ""
        for ($i = 0; $i -lt 5; $i++) {
            $color = $colors[($i * 3 + $m) % $colors.Count]
            $inputs += @("-f", "lavfi", "-i", "color=c=$($color):s=1080x1920:d=1:r=30")
            $labels += "[$($i):v]"
        }
        $speed = [string]::Format([Globalization.CultureInfo]::InvariantCulture, "{0:0.0}", 0.5 + 0.2 * $m)
        $fc = "$labels" + "concat=n=5:v=1:a=0,noise=alls=$(2 + 3 * $m):allf=t:all_seed=$($m + 1)," +
              "drawbox=x='100+700*mod(t*$speed,1)':y='300+1100*mod(t*0.7*$speed,1)':w=180:h=180:c=white:t=fill,format=yuv420p[v]"
        $file = Join-Path $workDir ("synthetic_master_{0:00}.mp4" -f ($m + 1))
        $ffArgs = @("-y", "-hide_banner", "-loglevel", "error") + $inputs + @(
            "-filter_complex", $fc, "-map", "[v]",
            "-c:v", "libx264", "-preset", "veryfast", "-crf", "12",
            "-fps_mode", "cfr", "-r", "30", "-pix_fmt", "yuv420p", $file
        )
        & $ffmpeg @ffArgs
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path $file)) {
            throw "Failed to generate synthetic 9:16 master (exit $LASTEXITCODE)"
        }
        $Master += $file
    }
}

if ($MasterDir) {
    $Master += @(Get-ChildItem -LiteralPath $MasterDir -Filter *.mp4 -File -Recurse | Sort-Object LastWriteTime -Descending |
        ForEach-Object { $_.FullName })
}
if ($Master.Count -eq 0) {
    throw "Specify -Master <path>[,<path>], -MasterDir <folder> or -GenerateSynthetic"
}

# Different montages only: measuring one file N times says nothing about the spread between videos.
$seen = @{}
$masters = @()
foreach ($path in $Master) {
    if ($masters.Count -ge $Count) { break }
    $full = (Resolve-Path -LiteralPath $path -ErrorAction Stop).Path
    $hash = (Get-FileHash -LiteralPath $full -Algorithm SHA256).Hash
    if ($seen.ContainsKey($hash)) {
        Write-Host "Skipped duplicate: $full"
        continue
    }
    $seen[$hash] = $true
    $dims = @(& $ffprobe -v error -select_streams v:0 -show_entries stream=width,height -of csv=p=0:s=x $full)[0]
    if ($LASTEXITCODE -ne 0 -or [string]$dims -ne "1080x1920") {
        if (-not $MasterDir) {
            throw "Refusing VMAF comparison: master must be vertical 9:16 (1080x1920), got $dims ($full)"
        }
        Write-Host "Skipped ${dims}: $full"
        continue
    }
    $masters += $full
}
if ($masters.Count -eq 0) {
    throw "No vertical 1080x1920 montages found"
}
if ($masters.Count -lt $Count) {
    Write-Warning "Only $($masters.Count) different montages of the requested $Count"
}
$Count = $masters.Count
Write-Host "Encoders: $Encoders | Montages: $Count"

$stats = @{}
for ($pass = 1; $pass -le $Count; $pass++) {
    $masterPath = $masters[$pass - 1]
    Write-Host "Montage $pass/$Count -> $masterPath"
    $jsonLines = & $binPath report vmaf --root $repoRoot --encoders $Encoders --json $masterPath
    if ($LASTEXITCODE -ne 0) {
        throw "factory report vmaf failed on montage $pass (exit $LASTEXITCODE)"
    }
    $results = ($jsonLines -join "`n") | ConvertFrom-Json
    foreach ($row in $results) {
        $enc = [string]$row.encoder
        if (-not $stats.ContainsKey($enc)) {
            $stats[$enc] = @{ Vmaf = @(); Sec = @(); Kb = @(); Errors = @() }
        }
        if ($row.error) {
            $stats[$enc].Errors += [string]$row.error
            continue
        }
        $stats[$enc].Vmaf += [double]$row.vmaf
        $stats[$enc].Sec += [double]$row.seconds
        $stats[$enc].Kb += ([double]$row.bytes / 1024.0)
    }
}

Write-Host ""
Write-Host ("{0,-12} {1,10} {2,10} {3,10} {4,10} {5,12} {6,6}" -f "Encoder", "VMAF avg", "VMAF min", "VMAF max", "Avg sec", "Avg KB", "OK/N")
Write-Host ("-" * 76)
foreach ($enc in $stats.Keys | Sort-Object) {
    $s = $stats[$enc]
    if ($s.Vmaf.Count -eq 0) {
        $errMsg = if ($s.Errors.Count -gt 0) { $s.Errors[0] } else { "no samples" }
        Write-Host ("{0,-12} ERROR: {1}" -f $enc, $errMsg)
        continue
    }
    $vAvg = ($s.Vmaf | Measure-Object -Average).Average
    $vMin = ($s.Vmaf | Measure-Object -Minimum).Minimum
    $vMax = ($s.Vmaf | Measure-Object -Maximum).Maximum
    $secAvg = ($s.Sec | Measure-Object -Average).Average
    $kbAvg = ($s.Kb | Measure-Object -Average).Average
    Write-Host ("{0,-12} {1,10:F2} {2,10:F2} {3,10:F2} {4,10:F2} {5,12:F0} {6,6}" -f `
        $enc, $vAvg, $vMin, $vMax, $secAvg, $kbAvg, "$($s.Vmaf.Count)/$Count")
}

Write-Host ""
Write-Host "Note: reference is the master itself; without a true reference master this script never auto-rejects videos."
