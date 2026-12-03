$ErrorActionPreference = "SilentlyContinue"

$BinDir = Join-Path $env:LOCALAPPDATA "moonagy\bin"
$BinPath = Join-Path $BinDir "moonagy.exe"
$StartupVbs = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\Startup\moonagy.vbs"
$StartMenuLnk = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\MoonAGY Gateway.lnk"
$IdeCli = Join-Path $env:LOCALAPPDATA "Programs\Antigravity IDE\bin\antigravity-ide.cmd"

Write-Host "==> Stopping moonagy.exe..."
Stop-Process -Name moonagy -Force

if (Test-Path $BinPath) {
    & $BinPath uninstall --purge
}

if (Test-Path $IdeCli) {
    & $IdeCli --uninstall-extension moonagy.moonagy-ide
}

Remove-Item -Force $StartupVbs, $StartMenuLnk
Remove-Item -Recurse -Force (Join-Path $env:LOCALAPPDATA "moonagy")
Remove-Item -Recurse -Force (Join-Path $env:APPDATA "moonagy")

foreach ($k in @("CLOUD_CODE_URL", "GOOGLE_GEMINI_BASE_URL", "AICODE_ENDPOINT_URL")) {
    [Environment]::SetEnvironmentVariable($k, $null, "User")
}
if ([Environment]::GetEnvironmentVariable("GEMINI_API_KEY", "User") -eq "moonagy-local") {
    [Environment]::SetEnvironmentVariable("GEMINI_API_KEY", $null, "User")
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$Cleaned = (($UserPath -split ";") | Where-Object { $_ -and ($_ -ne $BinDir) }) -join ";"
[Environment]::SetEnvironmentVariable("Path", $Cleaned, "User")

Write-Host "Uninstalled MoonAGY completely."
