param(
    [ValidateSet("lite", "pro", "all")]
    [string]$Edition = "all"
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$Edition = $Edition.ToLower()
$buildLite = ($Edition -eq "lite") -or ($Edition -eq "all")
$buildPro  = ($Edition -eq "pro")  -or ($Edition -eq "all")

# Locate Go & Inno Setup in PATH
$goCandidates = @("C:\Program Files\Go\bin", "$env:LOCALAPPDATA\Programs\Go\bin")
foreach ($p in $goCandidates) {
    if ((Test-Path "$p\go.exe") -and ($env:PATH -notlike "*$p*")) {
        $env:PATH = "$p;$env:PATH"
    }
}
$gopathBin = Join-Path (go env GOPATH) "bin"
if ($env:PATH -notlike "*$gopathBin*") {
    $env:PATH = "$gopathBin;$env:PATH"
}

New-Item -ItemType Directory -Force -Path "bin", "build\lite", "build\pro", "Output", "installer" | Out-Null

Write-Host "==> [1/6] Kiểm tra/tải công cụ Portable đi kèm cho Edition='$Edition'..." -ForegroundColor Cyan
if (-not (Test-Path "bin\ffmpeg.exe")) {
    Write-Host "    -> Đang tải FFmpeg Essentials..." -ForegroundColor Yellow
    $ffZip = "$env:TEMP\ffmpeg-release-essentials.zip"
    curl.exe -L --retry 3 -o $ffZip "https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip"
    $ffTmp = "$env:TEMP\kameleo_ff_extract"
    if (Test-Path $ffTmp) { Remove-Item -Recurse -Force $ffTmp }
    Expand-Archive -Path $ffZip -DestinationPath $ffTmp -Force
    $ffBin = Get-ChildItem -Path $ffTmp -Recurse -Filter "ffmpeg.exe" | Select-Object -First 1
    Copy-Item $ffBin.FullName "bin\ffmpeg.exe" -Force
    Remove-Item -Force $ffZip -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $ffTmp -ErrorAction SilentlyContinue
}

if ($buildPro -and (-not (Test-Path "bin\magick.exe"))) {
    Write-Host "    -> Đang tải ImageMagick Q16-HDRI Portable (x64) cho bản Pro..." -ForegroundColor Yellow
    $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/ImageMagick/ImageMagick/releases/latest"
    $asset = $rel.assets | Where-Object { $_.name -match "^ImageMagick-.*-portable-Q16-HDRI-x64\.7z$" } | Select-Object -First 1
    if (-not $asset) { throw "Không tìm thấy gói ImageMagick Q16-HDRI Portable trên GitHub Releases!" }
    $im7z = "$env:TEMP\im_portable.7z"
    $imTmp = "$env:TEMP\kameleo_im_extract"
    if (Test-Path $imTmp) { Remove-Item -Recurse -Force $imTmp }
    New-Item -ItemType Directory -Force -Path $imTmp | Out-Null
    curl.exe -L --retry 3 -o $im7z $asset.browser_download_url
    tar.exe -xf $im7z -C $imTmp
    Copy-Item "$imTmp\magick.exe" "bin\magick.exe" -Force
    Get-ChildItem -Path "$imTmp\*" -Include "*.xml", "*.icc" -File | Copy-Item -Destination "bin\" -Force
    Remove-Item -Force $im7z -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $imTmp -ErrorAction SilentlyContinue
}

Write-Host "==> [2/6] Đồng bộ thư viện Go & Kết xuất Icon đa độ phân giải..." -ForegroundColor Cyan
if (-not (Test-Path "assets\kameleo.ico")) { [IO.File]::WriteAllBytes("$PSScriptRoot\assets\kameleo.ico", @(0)) }
if (-not (Test-Path "assets\kameleo.png")) { [IO.File]::WriteAllBytes("$PSScriptRoot\assets\kameleo.png", @(0)) }
go mod tidy
go run ./cmd/genicon

Write-Host "==> [3/6] Sinh tự động installer_lite.iss & installer_pro.iss..." -ForegroundColor Cyan
go run ./cmd/geniss

Write-Host "==> [4/6] Nhúng PE Resource (.syso) & Chạy kiểm thử tự động (Lite & Pro)..." -ForegroundColor Cyan
if (-not (Get-Command rsrc -ErrorAction SilentlyContinue)) {
    go install github.com/akavel/rsrc@latest
}
rsrc -arch amd64 -ico assets\kameleo.ico -manifest assets\kameleo.manifest -o cmd\kameleo\rsrc_windows_amd64.syso
go test ./...
if ($buildPro) {
    go test -tags pro ./...
}

$isccPaths = @(
    "iscc.exe",
    "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe",
    "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
    "C:\Program Files\Inno Setup 6\ISCC.exe"
)
$iscc = $null
foreach ($candidate in $isccPaths) {
    $cmd = Get-Command $candidate -ErrorAction SilentlyContinue
    if ($cmd) { $iscc = $cmd.Source; break }
    if (Test-Path $candidate) { $iscc = $candidate; break }
}
if (-not $iscc) {
    throw "Không tìm thấy ISCC.exe (Inno Setup 6)!"
}

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

if ($buildLite) {
    Write-Host "==> [5/6] Biên dịch & Đóng gói KAMELEO LITE..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-H windowsgui -s -w -X main.Edition=lite" -o build\lite\Kameleo.exe ./cmd/kameleo
    $liteExeMB = [math]::Round((Get-Item "build\lite\Kameleo.exe").Length / 1MB, 2)
    Write-Host "    -> build\lite\Kameleo.exe: $liteExeMB MB" -ForegroundColor Green
    & $iscc /Q "installer\installer_lite.iss"
    $liteSetupMB = [math]::Round((Get-Item "Output\Kameleo_Lite_Setup.exe").Length / 1MB, 2)
    Write-Host "    -> Đã xuất Output\Kameleo_Lite_Setup.exe ($liteSetupMB MB)" -ForegroundColor Green
}

if ($buildPro) {
    Write-Host "==> [6/6] Biên dịch & Đóng gói KAMELEO PRO..." -ForegroundColor Cyan
    go build -tags pro -trimpath -ldflags="-H windowsgui -s -w -X main.Edition=pro" -o build\pro\Kameleo.exe ./cmd/kameleo
    $proExeMB = [math]::Round((Get-Item "build\pro\Kameleo.exe").Length / 1MB, 2)
    Write-Host "    -> build\pro\Kameleo.exe: $proExeMB MB" -ForegroundColor Green
    & $iscc /Q "installer\installer_pro.iss"
    $proSetupMB = [math]::Round((Get-Item "Output\Kameleo_Pro_Setup.exe").Length / 1MB, 2)
    Write-Host "    -> Đã xuất Output\Kameleo_Pro_Setup.exe ($proSetupMB MB)" -ForegroundColor Green
}

Write-Host "`n==> HOÀN TẤT QUY TRÌNH BUILD ($Edition)!" -ForegroundColor Green
