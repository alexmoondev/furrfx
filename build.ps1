#requires -Version 7.4
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$oldOS, $oldArch, $oldCgo = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location -LiteralPath $PSScriptRoot
try {
    $env:CGO_ENABLED = '0'
    $env:GOARCH = 'amd64'
    $env:GOOS = 'windows'
    go test ./...
    go vet ./...
    go build -trimpath -ldflags '-H=windowsgui -s -w' -o bin/FurrFX.exe .
    $env:GOOS = 'linux'
    go vet ./...
    go build -trimpath -ldflags '-s -w' -o bin/furrfx-linux-amd64 .

    # Keep local edits to the installed example intact on subsequent builds.
    New-Item -ItemType Directory -Force -Path 'bin/chibis' | Out-Null
    foreach ($demo in 'wing','wing-grid') {
        if (-not (Test-Path -LiteralPath "bin/chibis/$demo")) {
            Copy-Item -Recurse -LiteralPath "chibis/$demo" -Destination "bin/chibis/$demo"
        }
    }
    $files = @('bin/furrfx-linux-amd64','README.md','BUILD.md','CHIBIS.md','LICENSE','LICENSE-CODE','LICENSE-ART.md','ui/assets/OFL.txt','FurrFX_1rRS3WyVnQ.png')
    $files += Get-ChildItem -LiteralPath 'chibis/wing','chibis/wing-grid' -Recurse -File | ForEach-Object {
        [IO.Path]::GetRelativePath($PSScriptRoot, $_.FullName).Replace('\','/')
    }

    $out = [IO.File]::Create((Join-Path $PSScriptRoot 'bin/FurrFX-linux-amd64.tar.gz'))
    $zip = [IO.Compression.GZipStream]::new($out, [IO.Compression.CompressionLevel]::Optimal)
    $tar = [System.Formats.Tar.TarWriter]::new($zip)
    try {
        foreach ($file in $files) {
            $dest = if ($file.StartsWith('chibis/')) { "bin/$file" } else { $file }
            $entry = [System.Formats.Tar.UstarTarEntry]::new([System.Formats.Tar.TarEntryType]::RegularFile, "FurrFX/$dest")
            $entry.Mode = if ($file.StartsWith('bin/')) { 493 } else { 420 } # 0755 / 0644
            $stream = [IO.File]::OpenRead((Join-Path $PSScriptRoot $file))
            try {
                $entry.DataStream = $stream
                $tar.WriteEntry($entry)
            } finally { $stream.Dispose() }
        }
    } finally { $tar.Dispose(); $zip.Dispose(); $out.Dispose() }
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCgo
    Pop-Location
}
