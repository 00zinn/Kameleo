<div align="center">
  <img src="assets/kameleo.svg" alt="Kameleo Logo" width="112" height="112" />
  <h1>Kameleo (Lite & Pro)</h1>
  <p><strong>Công cụ chuyển đổi định dạng tệp & AI nhận diện giọng nói siêu nhẹ trên Menu chuột phải Windows 10/11.</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Editions-Lite%20%7C%20Pro-0284C7?style=flat-square" alt="Editions" />
    <img src="https://img.shields.io/badge/Formats-Up%20to%20103%20Supported-0EA5E9?style=flat-square" alt="Formats" />
    <img src="https://img.shields.io/badge/AI%20Speech--to--Text-whisper.cpp%20Offline-8B5CF6?style=flat-square" alt="Whisper AI" />
    <img src="https://img.shields.io/badge/Go-Pure%20Golang%20(CGO__ENABLED%3D0)-10B981?style=flat-square" alt="Go" />
  </p>
</div>

---

## Giới thiệu

**Kameleo** được viết bằng **Go (Golang)** thuần tối ưu tài nguyên, không mở cửa sổ giao diện nặng nề, tích hợp trực tiếp vào **Menu ngữ cảnh chuột phải của Windows Explorer** và chạy ngầm siêu nhẹ (**~2–6 MB RAM**) tại **System Tray**.

Từ **1 mã nguồn duy nhất**, Kameleo phát hành **2 phiên bản** phù hợp từng nhu cầu sử dụng (dùng chung `AppId` tại `%LOCALAPPDATA%\Kameleo`, không đòi quyền Admin UAC, cho phép cài đè nâng cấp/hạ cấp `Lite ⇄ Pro` mượt mà và tự động dọn sạch Registry cũ):

---

## So sánh Kameleo Lite vs. Kameleo Pro

| Tiêu chí | ⚡ Kameleo Lite (`Kameleo_Lite_Setup.exe`) | 🚀 Kameleo Pro (`Kameleo_Pro_Setup.exe`) |
| :--- | :--- | :--- |
| **Đối tượng phù hợp** | Người dùng phổ thông cần gọn nhẹ tối đa, nhu cầu hằng ngày | Designer, Editor, Dân văn phòng, Sáng tạo nội dung chuyên sâu |
| **Thành phần đi kèm** | `Kameleo.exe` (~6 MB) + `ffmpeg.exe` | `Kameleo.exe` + `ffmpeg.exe` + `magick.exe` (ImageMagick Q16-HDRI) |
| **Cấu trúc Menu chuột phải** | **1 tầng** siêu gọn, bấm 1 chạm là chạy | **2 tầng** (Cơ bản bên ngoài + **`Xem thêm...`** bên trong) |
| **Số đuôi tệp hỗ trợ** | **21 định dạng** phổ biến nhất | **103 định dạng** đồ sộ tương đương `file-converter.io` |
| **Hình ảnh** | `.png`, `.jpg`, `.jpeg`, `.webp`, `.heic`, `.bmp`, `.ico` ➔ `JPG, PNG, WebP, PDF, Gộp PDF, Nén nhẹ` | **39 đuôi:** Thêm `.psd`, `.svg`, `.avif`, `.tiff`, `.tga`, `.exr`, `.hdr`, `.dds` & **12 chuẩn RAW máy ảnh** (`.cr2`, `.cr3`, `.nef`, `.arw`, `.dng`, `.orf`, `.rw2`, `.raf`...) + *Xoay 90°, Thu nhỏ 50%* |
| **Video & Audio** | **10 đuôi** phổ thông ➔ `MP4, MP3, WAV, M4A, GIF, Nén nhẹ` | **42 đuôi** chuyên sâu ➔ Thêm `MKV, WebM, MOV, AVI, WMV, MPEG, FLAC, OGG, AAC, Opus, WMA, AIFF, AC3`, nhạc chuông iPhone `.m4r`, *Tách ảnh bìa, Tắt tiếng video, Nén 720p* |
| **PDF & Tài liệu** | `.pdf` ➔ **`Word (DOCX)`**; `.docx`, `.xlsx`, `.pptx` ➔ `PDF` | `.pdf` ➔ **`Word (DOCX)`** & **Ảnh** (`PNG, JPG, WebP, TIFF` 200 DPI không cần Ghostscript); `.doc, .rtf, .odt, .xls, .ods, .ppt, .odp`, **Markdown GFM** (`.md`), `.html`, `.csv ⇄ .xlsx`, *Xuất slide sang ảnh* |
| **Phụ đề phim** | — | `.srt`, `.vtt`, `.ass`, `.ssa`, `.sub` ➔ đổi qua lại & *Lọc lấy lời thoại `.txt`* |
| **AI Nhận diện giọng nói (`whisper.cpp` Offline)** | — | **Có sẵn** (tự tải model ở lần dùng đầu tiên):<br>• `Tạo phụ đề có mốc thời gian (SRT)` (`--to srt`)<br>• `Ghi chép toàn bộ lời thoại (TXT)` (`--to txt`, văn bản liền mạch chuẩn UTF-8)<br>• Đổi model `Base / Small Q5 / Turbo Q5` ngay trên System Tray |
| **Cài đặt sâu & Custom Presets** | **Có đầy đủ** (Web UI nhúng sẵn mở qua `msedge --app`, chỉnh CRF/Bitrate/Chất lượng ảnh & tự tạo nút Preset riêng trên Menu chuột phải) | **Có đầy đủ** (Mở khóa toàn bộ định dạng chuyên sâu AVIF, MKV, WebM, Opus, M4R... trong trình tạo Preset) |
| **Chuyển đổi hàng loạt đa định dạng (`Batch Convert UI`)** | **Có đầy đủ** (Chọn cùng lúc nhiều tệp khác đuôi ➔ chọn nhanh theo nhóm, kéo thả thêm tệp & theo dõi thanh tiến trình thời gian thực) | **Có đầy đủ** (Hỗ trợ đầy đủ hơn 100 định dạng ảnh RAW/PSD, Video/Audio, PDF, Tài liệu & Phụ đề trên cùng 1 danh sách) |

---

## Chuyển đổi hàng loạt đa định dạng (Mixed-Format Batch Convert UI)

Khi bạn bôi đen cùng lúc nhiều tệp **khác đuôi định dạng** trong Windows Explorer (ví dụ vừa có `.mp4`, vừa có `.png`, `.pdf`, `.docx`), chỉ cần nhấp chuột phải ➔ chọn **"Chuyển đổi hàng loạt với Kameleo..."** (hoặc mở từ System Tray):
- **IPC Debounce thông minh:** Kameleo Tray tự động gom toàn bộ tệp được chọn và mở cửa sổ **Batch Convert Web UI** chuẩn Dark/Light mode.
- **Chọn nhanh theo nhóm & Kéo thả:** Hỗ trợ thanh áp dụng nhanh trên đầu (*"Tất cả Video → MP4"*, *"Tất cả Hình ảnh → WebP"*...), kéo thả thêm tệp mới hoặc xóa bớt từng dòng trước khi chạy.
- **Tiến trình thời gian thực (SSE):** Đẩy danh sách vào Worker Pool đa luồng và cập nhật trực tiếp trạng thái từng dòng (*Đang chờ ➔ Đang xử lý ➔ Thành công / Lỗi*) kèm nút **"Mở thư mục kết quả"**.

---

## Cài đặt sâu & Tạo Preset riêng (Custom Presets)

Nhấp chuột phải vào biểu tượng **Kameleo** ở khay hệ thống (System Tray) ➔ chọn **"Cài đặt & Tùy chỉnh..."** (hoặc chạy `Kameleo.exe --settings`):
- Mở giao diện chuẩn **Windows 11 Dark/Light mode** ngay trong cửa sổ ứng dụng (`msedge --app`), tự động tắt server nội bộ để giải phóng 100% RAM ngay khi đóng cửa sổ.
- **Tab 1 — Thông số mặc định:** Tùy chỉnh thanh kéo CRF Video (`18–32`), độ phân giải tối đa (`Giữ nguyên / 1080p / 720p`), Bitrate MP3 (`128 / 192 / 320 kbps`), chất lượng & khổ ảnh tối đa, thư mục lưu cố định và tùy chọn đưa tệp gốc vào Thùng rác sau khi chuyển đổi.
- **Tab 2 — Preset tùy chỉnh:** Tự tạo các nút chuyển đổi riêng (ví dụ: *"Video gửi Zalo 720p"*, *"Ảnh đăng web 1080px WebP"*) và bấm **Lưu & Áp dụng** để cập nhật tức thì lên Menu chuột phải Windows (`--preset "<tên_preset>"`) lưu tại `%LOCALAPPDATA%\Kameleo\config.json`.

---

## Cài đặt nhanh (Dành cho người dùng)

1. Truy cập mục [**Releases**](../../releases) của kho mã nguồn này.
2. Tải phiên bản phù hợp nhu cầu:
   - **`Kameleo_Lite_Setup.exe`** — Gọn nhẹ cho nhu cầu cơ bản hằng ngày.
   - **`Kameleo_Pro_Setup.exe`** — Trọn bộ 100+ định dạng, ảnh RAW/PSD/PDF & AI tạo phụ đề.
3. Mở tệp Setup để cài đặt vào `%LOCALAPPDATA%\Kameleo` (không cần quyền Admin).
4. Nhấp **chuột phải** vào tệp bất kỳ trong Windows Explorer ➔ **Kameleo** ➔ chọn định dạng đích.

> **Mẹo cho Windows 11:** Nhấp chuột phải vào biểu tượng **Kameleo** ở khay hệ thống (System Tray) và tích chọn **"Menu chuột phải nhanh Win11"** để menu hiện ngay lập tức ở tầng đầu tiên.

---

## Tự biên dịch từ mã nguồn (Build from Source)

### Yêu cầu môi trường
- **Hệ điều hành:** Windows 10 / Windows 11 (64-bit)
- **Go:** `1.22+` ([go.dev/dl](https://go.dev/dl/))
- **Inno Setup 6:** ([jrsoftware.org](https://jrsoftware.org/isdl.php))

### Các lệnh Build theo từng phiên bản (`build.ps1`)
Kịch bản `build.ps1` tự động kiểm tra/tải công cụ Portable cần thiết vào `bin/`, tự sinh cả `installer_lite.iss` và `installer_pro.iss`, chạy kiểm thử `go test ./...` và xuất bộ cài vào thư mục `Output/`:

```powershell
# Build đồng thời cả 2 bản Lite & Pro (mặc định)
powershell -ExecutionPolicy Bypass -File .\build.ps1 -Edition all

# Chỉ build bản Lite -> Output\Kameleo_Lite_Setup.exe
powershell -ExecutionPolicy Bypass -File .\build.ps1 -Edition lite

# Chỉ build bản Pro  -> Output\Kameleo_Pro_Setup.exe
powershell -ExecutionPolicy Bypass -File .\build.ps1 -Edition pro
```

---

## Cấu trúc thư mục

```text
Kameleo/
├── assets/                 # Biểu tượng gốc kameleo.svg, icon đa cỡ, manifest DPI & go:embed
├── bin/                    # Chứa ffmpeg.exe & magick.exe Portable (được loại trừ khỏi Git)
├── cmd/
│   ├── genicon/            # Kết xuất vector kameleo.svg -> kameleo.png & kameleo.ico
│   ├── geniss/             # Tự động sinh installer_lite.iss & installer_pro.iss (dùng chung AppId)
│   └── kameleo/            # Điểm vào chính (nhận cờ biên dịch -X main.Edition=lite|pro)
├── installer/
│   ├── installer_lite.iss  # Kịch bản Inno Setup bản Lite (20 đuôi tệp, Menu 1 tầng)
│   └── installer_pro.iss   # Kịch bản Inno Setup bản Pro (103 đuôi tệp, Menu 2 tầng + AI)
├── internal/
│   ├── batch/              # Điều phối gom lô đa tệp qua Windows Named Pipe
│   ├── converter/          # Lõi chuyển đổi Media, Ảnh/RAW/PSD, PDF->Ảnh, Phụ đề, Tài liệu & AI STT
│   ├── formats/            # Định nghĩa ma trận định dạng theo từng Edition (Lite & Pro)
│   ├── logger/             # Nhật ký xoay vòng tại %LOCALAPPDATA%\Kameleo
│   ├── notify/             # Thông báo Windows Toast kèm nút mở thư mục tô sáng tệp đích
│   ├── tray/               # Tiến trình System Tray siêu nhẹ (nhận diện Lite / Pro)
│   ├── whisper/            # Tải tự động lần đầu & quản lý mô hình whisper.cpp offline
│   └── winreg/             # Quản lý Registry đồng bộ, tự dọn sạch khi chuyển đổi Lite <-> Pro
└── build.ps1               # Kịch bản tự động hóa Build (-Edition lite | pro | all)
```

## Giấy phép

Phân phối theo giấy phép **MIT License**.
