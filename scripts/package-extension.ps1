# Offline build: write diagnostics to the host and return only the verified VSIX path.
$ErrorActionPreference = 'Stop'
$root = Join-Path (Split-Path -Parent $PSScriptRoot) 'ide-extension'
$package = Get-Content -LiteralPath "$root\extension\package.json" -Raw -Encoding UTF8 | ConvertFrom-Json
$manifest = [xml](Get-Content -LiteralPath "$root\extension.vsixmanifest" -Raw -Encoding UTF8)
$identity = $manifest.PackageManifest.Metadata.Identity
if ($package.publisher -cne 'moonagy' -or $package.name -cne 'moonagy-ide' -or
    $identity.Publisher -cne $package.publisher -or $identity.Id -cne $package.name -or
    $package.version -notmatch '^\d+\.\d+\.\d+$' -or $identity.Version -cne $package.version -or
    $package.main -cne './extension.js') {
    throw 'Unexpected extension identity, version mismatch or invalid entry point.'
}

# Ship only runtime files, never tests, other builds or local configuration.
$files = @(
    '[Content_Types].xml', 'extension.vsixmanifest', 'extension/package.json',
    'extension/extension.js', 'extension/custom_provider.js', 'extension/claude_provider.js',
    'extension/gemini_provider.js', 'extension/search_ai_provider.js', 'extension/media/icon.svg'
)
foreach ($name in $files) {
    $source = Join-Path $root $name
    if (!(Test-Path -LiteralPath $source -PathType Leaf)) { throw "Missing $source" }
    if ($name.EndsWith('.js')) {
        node --check $source | Out-Host
        if ($LASTEXITCODE) { throw "Syntax check failed: $name" }
    }
}
$tests = @(Get-ChildItem -LiteralPath "$root\extension" -Filter '*.test.js' -File | ForEach-Object FullName)
if (!$tests.Count) { throw 'No extension tests found.' }
node --test @tests | Out-Host
if ($LASTEXITCODE) { throw 'Extension tests failed.' }

Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$output = Join-Path $root "moonagy-$($package.version).vsix"
$temp = "$output.$([guid]::NewGuid()).tmp"
try {
    $zip = [IO.Compression.ZipFile]::Open($temp, 'Create')
    try {
        foreach ($name in $files) {
            $entry = $zip.CreateEntry($name)
            $entry.LastWriteTime = [DateTimeOffset]'2000-01-01T00:00:00Z'
            $bytes = [IO.File]::ReadAllBytes((Join-Path $root $name))
            $stream = $entry.Open()
            try { $stream.Write($bytes, 0, $bytes.Length) }
            finally { $stream.Dispose() }
        }
    } finally { $zip.Dispose() }

    $zip = [IO.Compression.ZipFile]::OpenRead($temp)
    try {
        if ($zip.Entries.Count -ne $files.Count) { throw 'Unexpected VSIX contents.' }
        foreach ($name in $files) {
            $stream = $zip.GetEntry($name).Open()
            try { $actual = Get-FileHash -InputStream $stream -Algorithm SHA256 }
            finally { $stream.Dispose() }
            $expected = Get-FileHash -LiteralPath (Join-Path $root $name) -Algorithm SHA256
            if ($actual.Hash -ne $expected.Hash) { throw "VSIX verification failed: $name" }
        }
    } finally { $zip.Dispose() }
    Move-Item -LiteralPath $temp -Destination $output -Force
} finally {
    if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
}
Write-Host "Verified: $output"
$output
