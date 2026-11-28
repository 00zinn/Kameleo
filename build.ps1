$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

# Locate Go & Inno Setup even if installed in the current session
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

Write-Host "==> [1/5] Tạo placeholder icon ban đầu & tải thư viện Go..." -ForegroundColor Cyan
if (-not (Test-Path "assets\kameleo.ico")) { [IO.File]::WriteAllBytes("$PSScriptRoot\assets\kameleo.ico", @(0)) }
if (-not (Test-Path "assets\kameleo.png")) { [IO.File]::WriteAllBytes("$PSScriptRoot\assets\kameleo.png", @(0)) }

if (-not (Test-Path "go.mod")) {
    go mod init kameleo
}
go get golang.org/x/sys/windows@latest
go get golang.org/x/image@latest
go get github.com/Microsoft/go-winio@latest
go get github.com/energye/systray@latest
go get github.com/go-toast/toast@latest
go get github.com/go-pdf/fpdf@latest
go mod tidy

Write-Host "==> [2/5] Kết xuất assets/kameleo.svg -> kameleo.png & kameleo.ico đa độ phân giải..." -ForegroundColor Cyan
go run ./cmd/genicon

Write-Host "==> [3/5] Nhúng Icon & Manifest vào PE Resource (.syso)..." -ForegroundColor Cyan
go install github.com/akavel/rsrc@latest
rsrc -arch amd64 -ico assets\kameleo.ico -manifest assets\kameleo.manifest -o cmd\kameleo\rsrc_windows_amd64.syso

Write-Host "==> [4/5] Biên dịch Kameleo.exe siêu nhẹ (-H windowsgui -s -w, CGO_ENABLED=0)..." -ForegroundColor Cyan
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
New-Item -ItemType Directory -Force -Path "dist" | Out-Null
go build -trimpath -ldflags="-H windowsgui -s -w" -o dist\Kameleo.exe ./cmd/kameleo

$exeSizeMB = [math]::Round((Get-Item "dist\Kameleo.exe").Length / 1MB, 2)
Write-Host "    -> Đã tạo dist\Kameleo.exe ($exeSizeMB MB)" -ForegroundColor Green

Write-Host "==> [5/5] Đóng gói bộ cài đặt dist\Kameleo_Setup.exe bằng Inno Setup 6..." -ForegroundColor Cyan
$isccPaths = @(
    "iscc.exe",
    "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
    "C:\Program Files\Inno Setup 6\ISCC.exe",
    "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe"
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
if (-not (Test-Path "bin\ffmpeg.exe")) {
    throw "Chưa có tệp bin\ffmpeg.exe để đóng gói!"
}
& $iscc "installer\Kameleo.iss"
$setupSizeMB = [math]::Round((Get-Item "dist\Kameleo_Setup.exe").Length / 1MB, 2)
Write-Host "    -> HOÀN TẤT! Bộ cài đặt dist\Kameleo_Setup.exe ($setupSizeMB MB)" -ForegroundColor Green
