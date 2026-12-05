$ErrorActionPreference = "Stop"

function Set-TarExecutableMode {
    param([string]$ArchivePath)

    $compressed = [System.IO.File]::ReadAllBytes($ArchivePath)
    $compressedStream = New-Object System.IO.MemoryStream(, $compressed)
    $gzipIn = New-Object System.IO.Compression.GZipStream($compressedStream, [System.IO.Compression.CompressionMode]::Decompress)
    $plainStream = New-Object System.IO.MemoryStream
    $gzipIn.CopyTo($plainStream)
    $gzipIn.Dispose()
    $compressedStream.Dispose()

    $tar = $plainStream.ToArray()
    $plainStream.Dispose()
    if ($tar.Length -lt 512) {
        throw ("{0} is too small to be a tar archive" -f $ArchivePath)
    }

    $mode = [System.Text.Encoding]::ASCII.GetBytes("0000755")
    [System.Array]::Copy($mode, 0, $tar, 100, 7)
    $tar[107] = 0

    for ($i = 148; $i -le 155; $i++) {
        $tar[$i] = 0x20
    }

    $sum = 0
    for ($i = 0; $i -lt 512; $i++) {
        $sum += $tar[$i]
    }

    $checksum = [System.Convert]::ToString($sum, 8).PadLeft(6, "0")
    $checksumBytes = [System.Text.Encoding]::ASCII.GetBytes($checksum)
    [System.Array]::Copy($checksumBytes, 0, $tar, 148, 6)
    $tar[154] = 0
    $tar[155] = 0x20

    $outputStream = New-Object System.IO.MemoryStream
    $gzipOut = New-Object System.IO.Compression.GZipStream($outputStream, [System.IO.Compression.CompressionLevel]::Optimal)
    $gzipOut.Write($tar, 0, $tar.Length)
    $gzipOut.Dispose()
    [System.IO.File]::WriteAllBytes($ArchivePath, $outputStream.ToArray())
    $outputStream.Dispose()
}

$projectRoot = $PSScriptRoot
$distDir = Join-Path $projectRoot "dist"
$stageDir = Join-Path ([System.IO.Path]::GetTempPath()) ("drafty-build-" + [guid]::NewGuid().ToString("N"))
$tarExe = Join-Path $env:SystemRoot "System32\tar.exe"
$previousGOOS = $env:GOOS
$previousGOARCH = $env:GOARCH

$targets = @(
    [pscustomobject]@{ GOOS = "windows"; GOARCH = "amd64"; Binary = "drafty-windows-amd64.exe"; Archive = "drafty-windows-amd64.zip" },
    [pscustomobject]@{ GOOS = "darwin";  GOARCH = "arm64"; Binary = "drafty-macos-arm64";       Archive = "drafty-macos-arm64.tar.gz" },
    [pscustomobject]@{ GOOS = "darwin";  GOARCH = "amd64"; Binary = "drafty-macos-amd64";       Archive = "drafty-macos-amd64.tar.gz" },
    [pscustomobject]@{ GOOS = "linux";   GOARCH = "amd64"; Binary = "drafty-linux-amd64";       Archive = "drafty-linux-amd64.tar.gz" }
)

if (-not (Test-Path $tarExe)) {
    throw ("Windows tar was not found at {0}" -f $tarExe)
}

New-Item -ItemType Directory -Force -Path $distDir | Out-Null
New-Item -ItemType Directory -Force -Path $stageDir | Out-Null

foreach ($target in $targets) {
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir $target.Archive)
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir $target.Binary)
}
Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir "checksums.txt")

Push-Location $projectRoot
try {
    foreach ($target in $targets) {
        $env:GOOS = $target.GOOS
        $env:GOARCH = $target.GOARCH
        $binaryPath = Join-Path $stageDir $target.Binary
        Write-Host ("Building {0}/{1} -> {2}" -f $target.GOOS, $target.GOARCH, $target.Archive)
        & go build -trimpath -ldflags "-s -w" -o $binaryPath .
        if ($LASTEXITCODE -ne 0) {
            throw ("go build failed for {0}/{1}" -f $target.GOOS, $target.GOARCH)
        }
    }
}
finally {
    Pop-Location
    $env:GOOS = $previousGOOS
    $env:GOARCH = $previousGOARCH
}

try {
    foreach ($target in $targets) {
        $binaryPath = Join-Path $stageDir $target.Binary
        $archivePath = Join-Path $distDir $target.Archive

        if ($target.Archive.EndsWith(".zip")) {
            Compress-Archive -Path $binaryPath -DestinationPath $archivePath -Force
        }
        else {
            & $tarExe -czf $archivePath -C $stageDir $target.Binary
            if ($LASTEXITCODE -ne 0) {
                throw ("tar failed for {0}" -f $target.Archive)
            }
            Set-TarExecutableMode -ArchivePath $archivePath
        }

        $sizeKB = [math]::Round((Get-Item $archivePath).Length / 1KB, 1)
        Write-Host ("  Packed {0} ({1} KB)" -f $target.Archive, $sizeKB)
    }

    $lines = foreach ($target in $targets) {
        $archivePath = Join-Path $distDir $target.Archive
        $hash = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
        "{0}  {1}" -f $hash, $target.Archive
    }

    $checksumPath = Join-Path $distDir "checksums.txt"
    [System.IO.File]::WriteAllText($checksumPath, (($lines -join "`n") + "`n"), [System.Text.Encoding]::ASCII)
    Write-Host ""
    Write-Host ("Wrote {0}" -f $checksumPath)
}
finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $stageDir
}
