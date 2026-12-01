$ErrorActionPreference = "Stop"

$Repo = "Zenit-Hosting-de/zenit-ops"
$Asset = "zenit-ops-windows-amd64.exe"
$BaseUrl = "https://github.com/$Repo/releases/latest/download"
$InstallDir = if ($env:ZENIT_OPS_INSTALL_DIR) { $env:ZENIT_OPS_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "ZenitOps\bin" }

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("zenit-ops-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

try {
    $BinTmp = Join-Path $TmpDir $Asset
    $SumsTmp = Join-Path $TmpDir "checksums.txt"

    Write-Host "Lade neuestes Zenit Ops Release ($Asset) herunter..."
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $BinTmp -UseBasicParsing
    Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $SumsTmp -UseBasicParsing

    Write-Host "Prüfe SHA256-Prüfsumme..."
    $Expected = $null
    foreach ($line in Get-Content $SumsTmp) {
        $parts = $line -split "\s+"
        if ($parts.Length -ge 2 -and ($parts[1] -eq $Asset -or $parts[1] -eq "*$Asset")) {
            $Expected = $parts[0].ToLowerInvariant()
            break
        }
    }
    if (-not $Expected) {
        throw "Kein SHA256-Eintrag für $Asset in checksums.txt gefunden."
    }

    $Actual = (Get-FileHash -Path $BinTmp -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($Actual -ne $Expected) {
        throw "SHA256-Prüfung fehlgeschlagen! Erwartet: $Expected, Erhalten: $Actual"
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Target = Join-Path $InstallDir "zenit-ops.exe"
    if (Test-Path $Target) {
        $Old = "$Target.old"
        if (Test-Path $Old) { Remove-Item -Force $Old -ErrorAction SilentlyContinue }
        Move-Item -Force $Target $Old -ErrorAction SilentlyContinue
    }
    Move-Item -Force $BinTmp $Target

    # Add install directory to user PATH if missing
    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (-not $UserPath) { $UserPath = "" }
    $PathItems = $UserPath -split ";" | Where-Object { $_ -ne "" }
    if ($PathItems -notcontains $InstallDir) {
        $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        $env:Path = "$env:Path;$InstallDir"
        Write-Host "PATH erweitert um: $InstallDir (neues Terminal öffnet 'zenit-ops' direkt)"
    }

    Write-Host ""
    Write-Host "Zenit Ops erfolgreich installiert: $Target"
    Write-Host "Direkt starten:      zenit-ops"
    Write-Host "Im Hintergrund:      zenit-ops --daemon"
    Write-Host "Autostart aktivieren: zenit-ops --install-autostart"
    Write-Host "Updates:             zenit-ops --update  (oder 1-Klick in der WebUI)"
} finally {
    Remove-Item -Recurse -Force $TmpDir -ErrorAction SilentlyContinue
}
