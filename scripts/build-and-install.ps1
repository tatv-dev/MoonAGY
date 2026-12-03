$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
$GatewayDir = Join-Path $Root "gateway"
$ExtRoot = Join-Path $Root "ide-extension"
$BinDir = Join-Path $env:LOCALAPPDATA "moonagy\bin"
$BinPath = Join-Path $BinDir "moonagy.exe"
$StartupVbs = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\Startup\moonagy.vbs"
$StartMenuLnk = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\MoonAGY Gateway.lnk"
$VsixPath = Join-Path $ExtRoot "moonagy-1.0.0.vsix"
$IdeCli = Join-Path $env:LOCALAPPDATA "Programs\Antigravity IDE\bin\antigravity-ide.cmd"

Write-Host "==> 1. Building moonagy.exe from source..."
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
Push-Location $GatewayDir
try {
    go build -trimpath -ldflags "-s -w" -o $BinPath ./cmd/moonagy
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}
Write-Host "Built: $BinPath"

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$Parts = ($UserPath -split ";") | Where-Object { $_ -and $_.Trim() -ne "" }
if ($Parts -notcontains $BinDir) {
    [Environment]::SetEnvironmentVariable("Path", (($Parts + $BinDir) -join ";"), "User")
    Write-Host "Added $BinDir to User PATH"
}

Write-Host "==> 2. Creating Windows Startup & Start Menu launcher..."
$VbsContent = @"
Set WshShell = CreateObject("WScript.Shell")
WshShell.Run """$BinPath"" serve", 0, False
"@
Set-Content -Path $StartupVbs -Value $VbsContent -Encoding ASCII

$Ws = New-Object -ComObject WScript.Shell
$Sc = $Ws.CreateShortcut($StartMenuLnk)
$Sc.TargetPath = "$env:SystemRoot\System32\wscript.exe"
$Sc.Arguments = "`"$StartupVbs`""
$Sc.WorkingDirectory = $BinDir
$Sc.Description = "Start MoonAGY local gateway (127.0.0.1:24180)"
$Sc.Save()

Write-Host "==> 3. Configuring Windows User Env & syncing Antigravity..."
$GatewayUrl = "http://127.0.0.1:24180"
foreach ($k in @("CLOUD_CODE_URL", "GOOGLE_GEMINI_BASE_URL", "AICODE_ENDPOINT_URL")) {
    [Environment]::SetEnvironmentVariable($k, $GatewayUrl, "User")
}
if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable("GEMINI_API_KEY", "User"))) {
    [Environment]::SetEnvironmentVariable("GEMINI_API_KEY", "moonagy-local", "User")
}
& $BinPath sync-antigravity
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

if (-not (Get-Process -Name moonagy -ErrorAction SilentlyContinue)) {
    Start-Process -FilePath "$env:SystemRoot\System32\wscript.exe" -ArgumentList "`"$StartupVbs`"" -WindowStyle Hidden
}

Write-Host "==> 4. Checking and packaging MoonAGY IDE extension..."
node --check (Join-Path $ExtRoot "extension\extension.js")
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

if (Test-Path $VsixPath) { Remove-Item -Force $VsixPath }
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$Zip = [System.IO.Compression.ZipFile]::Open($VsixPath, [System.IO.Compression.ZipArchiveMode]::Create)
try {
    Get-ChildItem -Path $ExtRoot -Recurse -File | Where-Object { $_.Extension -ne ".vsix" } | ForEach-Object {
        $Rel = $_.FullName.Substring($ExtRoot.Length + 1).Replace('\', '/')
        [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($Zip, $_.FullName, $Rel) | Out-Null
    }
} finally {
    $Zip.Dispose()
}
Write-Host "Packaged: $VsixPath"

Write-Host "==> 5. Installing extension into Antigravity IDE..."
if (Test-Path $IdeCli) {
    & $IdeCli --install-extension $VsixPath --force
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} else {
    Write-Warning "Antigravity IDE CLI not found at $IdeCli"
}

Write-Host "==> Done! Reload Antigravity IDE (Ctrl+Shift+P -> Developer: Reload Window) to open MoonAGY."
