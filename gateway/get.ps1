# moonagy one-liner installer (Windows PowerShell).
#
#   irm https://raw.githubusercontent.com/moonio.vn/moonagy/main/get.ps1 | iex
#
# Downloads the latest release binary (no Go needed), installs the background
# service + Antigravity integration and the MoonAGY Studio plugin.
#
# Env overrides:
#   $env:MOONAGY_VERSION         pin a tag (default: latest)
#   $env:MOONAGY_SKIP_CHECKSUM=1 skip SHA-256 verification (NOT recommended)

$ErrorActionPreference = "Stop"
$Repo = "moonio.vn/moonagy"
$BinDir = Join-Path $env:LOCALAPPDATA "moonagy\bin"
$BinPath = Join-Path $BinDir "moonagy.exe"

$Arch = if ([Environment]::Is64BitOperatingSystem) {
    if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
} else { throw "32-bit Windows is not supported." }

if ($env:MOONAGY_VERSION) {
    $BaseUrl = "https://github.com/$Repo/releases/download/$($env:MOONAGY_VERSION)"
    $Tag = $env:MOONAGY_VERSION
} else {
    $BaseUrl = "https://github.com/$Repo/releases/latest/download"
    $Tag = "latest"
}
$Asset = "moonagy-windows-$Arch.exe"

Write-Host "==> Installing moonagy ($Tag, windows/$Arch)..."
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
$Tmp = Join-Path $env:TEMP "moonagy-download.exe"

try {
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $Tmp -UseBasicParsing
} catch {
    Remove-Item -Force $Tmp -ErrorAction SilentlyContinue
    throw "Could not download $Asset. If no release exists yet, clone the repo and run install.ps1 (requires Go 1.26+). Original error: $_"
}

# Verify SHA-256 checksum. Fail closed: a missing/unreadable SHA256SUMS.txt or
# a missing entry for this asset aborts the install, unless the user explicitly
# opts out with $env:MOONAGY_SKIP_CHECKSUM = "1".
try {
    if ($env:MOONAGY_SKIP_CHECKSUM -eq "1") {
        Write-Warning "MOONAGY_SKIP_CHECKSUM=1 - skipping SHA-256 verification."
        Write-Warning "The downloaded binary will be installed WITHOUT integrity checks."
    } else {
        try {
            $Sums = (Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS.txt" -UseBasicParsing).Content
        } catch {
            throw "Could not download $BaseUrl/SHA256SUMS.txt - refusing to install an unverified binary. Set `$env:MOONAGY_SKIP_CHECKSUM = '1' to skip verification (not recommended). Original error: $_"
        }
        # Match the exact asset name in field 2 (same semantics as get.sh).
        $Line = ($Sums -split "`n") |
            ForEach-Object { $_.Trim() } |
            Where-Object {
                $Fields = $_ -split "\s+", 2
                if ($Fields.Count -lt 2) { return $false }
                $Name = $Fields[1].TrimStart("*").Trim()
                ($Name -eq $Asset) -or ($Name -eq "*$Asset")
            } | Select-Object -First 1
        if (-not $Line) {
            throw "No checksum entry for $Asset in SHA256SUMS.txt - refusing to install an unverified binary. Set `$env:MOONAGY_SKIP_CHECKSUM = '1' to skip verification (not recommended)."
        }
        $Expected = ($Line -split "\s+")[0].Trim().ToLower()
        $Actual = (Get-FileHash $Tmp -Algorithm SHA256).Hash.ToLower()
        if ($Actual -ne $Expected) { throw "Checksum mismatch for $Asset - aborting." }
        Write-Host "Checksum verified"
    }
    Move-Item -Force $Tmp $BinPath
    Write-Host "Downloaded release binary: $BinPath"
} catch {
    Remove-Item -Force $Tmp -ErrorAction SilentlyContinue
    throw
}

# Add BinDir to User PATH if missing
$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (($UserPath -split ";") -notcontains $BinDir) {
    [Environment]::SetEnvironmentVariable("Path", "$UserPath;$BinDir", "User")
    $env:Path = "$env:Path;$BinDir"
    Write-Host "Added $BinDir to user PATH (restart terminals to pick it up)"
}

Write-Host "==> Installing background service & Antigravity integration..."
& $BinPath install --sync
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "==> Installing MoonAGY Studio plugin..."
& $BinPath install-plugin
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "==> Running diagnostics..."
& $BinPath doctor

Write-Host ""
Write-Host "Ready!"
Write-Host "  1. Open Antigravity (App 2.0 or IDE) -> MoonAGY Studio sidecar"
Write-Host "  2. Pick a provider preset, click Detect Local (Ollama/LM Studio), or Sign in with ChatGPT."
Write-Host "  3. Save & Apply and restart Antigravity once - your models appear in the picker, Orchestrator, and Executor."