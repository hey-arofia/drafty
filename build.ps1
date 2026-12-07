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
$tarExe = Join-Path $env:SystemRoot "System32\tar.exe"
$previousGOOS = $env:GOOS
$previousGOARCH = $env:GOARCH
$previousCGO_ENABLED = $env:CGO_ENABLED

$targets = @(
    [pscustomobject]@{ GOOS = "windows"; GOARCH = "amd64"; Platform = "windows-amd64"; BinaryExtension = ".exe"; ArchiveExtension = ".zip" },
    [pscustomobject]@{ GOOS = "darwin";  GOARCH = "arm64"; Platform = "macos-arm64";   BinaryExtension = "";     ArchiveExtension = ".tar.gz" },
    [pscustomobject]@{ GOOS = "darwin";  GOARCH = "amd64"; Platform = "macos-amd64";   BinaryExtension = "";     ArchiveExtension = ".tar.gz" },
    [pscustomobject]@{ GOOS = "linux";   GOARCH = "amd64"; Platform = "linux-amd64";   BinaryExtension = "";     ArchiveExtension = ".tar.gz" }
)

$tools = @(
    [pscustomobject]@{ Name = "drafty"; Package = "./cmd/drafty" },
    [pscustomobject]@{ Name = "breeze"; Package = "./cmd/breeze" }
)

if (-not (Test-Path $tarExe)) {
    throw ("Windows tar was not found at {0}" -f $tarExe)
}

New-Item -ItemType Directory -Force -Path $distDir | Out-Null
$builds = @()
foreach ($tool in $tools) {
    foreach ($target in $targets) {
        $binary = $tool.Name + "-" + $target.Platform + $target.BinaryExtension
        $archive = $tool.Name + "-" + $target.Platform + $target.ArchiveExtension
        $builds += [pscustomobject]@{
            Tool = $tool.Name
            Package = $tool.Package
            GOOS = $target.GOOS
            GOARCH = $target.GOARCH
            Binary = $binary
            Archive = $archive
        }
        Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir $binary)
        Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir $archive)
    }
}
Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir "drafty.exe")
Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir "breeze.exe")
Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $distDir "checksums.txt")

$locationPushed = $false
try {
    Push-Location $projectRoot
    $locationPushed = $true
    foreach ($build in $builds) {
        $env:GOOS = $build.GOOS
        $env:GOARCH = $build.GOARCH
        $env:CGO_ENABLED = "0"
        $binaryPath = Join-Path $distDir $build.Binary
        Write-Host ("Building {0} {1}/{2} -> {3}" -f $build.Tool, $build.GOOS, $build.GOARCH, $build.Binary)
        & go build -trimpath -ldflags "-s -w" -o $binaryPath $build.Package
        if ($LASTEXITCODE -ne 0) {
            throw ("go build failed for {0} {1}/{2}" -f $build.Tool, $build.GOOS, $build.GOARCH)
        }

        if ($build.GOOS -eq "windows") {
            Copy-Item -Force $binaryPath (Join-Path $distDir ($build.Tool + ".exe"))
        }
    }

    Pop-Location
    $locationPushed = $false

    foreach ($build in $builds) {
        $binaryPath = Join-Path $distDir $build.Binary
        $archivePath = Join-Path $distDir $build.Archive

        if ($build.Archive.EndsWith(".zip")) {
            Compress-Archive -Path $binaryPath -DestinationPath $archivePath -Force
        }
        else {
            & $tarExe -czf $archivePath -C $distDir $build.Binary
            if ($LASTEXITCODE -ne 0) {
                throw ("tar failed for {0}" -f $build.Archive)
            }
            Set-TarExecutableMode -ArchivePath $archivePath
        }

        $sizeKB = [math]::Round((Get-Item $archivePath).Length / 1KB, 1)
        Write-Host ("  Packed {0} ({1} KB)" -f $build.Archive, $sizeKB)
    }

    $lines = foreach ($build in $builds) {
        $archivePath = Join-Path $distDir $build.Archive
        $hash = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
        "{0}  {1}" -f $hash, $build.Archive
    }

    $checksumPath = Join-Path $distDir "checksums.txt"
    [System.IO.File]::WriteAllText($checksumPath, (($lines -join "`n") + "`n"), [System.Text.Encoding]::ASCII)
    Write-Host ""
    Write-Host ("Wrote {0}" -f $checksumPath)
}
finally {
    if ($locationPushed) {
        Pop-Location
    }
    $env:GOOS = $previousGOOS
    $env:GOARCH = $previousGOARCH
    $env:CGO_ENABLED = $previousCGO_ENABLED
}
