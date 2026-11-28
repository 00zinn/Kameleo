<div align="center">
  <img src="assets/kameleo.svg" alt="Kameleo Logo" width="112" height="112" />
  <h1>Kameleo</h1>
  <p><strong>Công cụ chuyển đổi định dạng tệp siêu nhẹ cho Windows 10/11 — bấm chuột phải là xong.</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Platform-Windows%2010%20%7C%2011%20(x64)-0284C7?style=flat-square" alt="Platform" />
    <img src="https://img.shields.io/badge/Go-Pure%20Golang%20(CGO__ENABLED%3D0)-10B981?style=flat-square" alt="Go" />
    <img src="https://img.shields.io/badge/Idle%20RAM-~2.2%20MB-success?style=flat-square" alt="RAM" />
  </p>
</div>

---

## Giới thiệu

**Kameleo** là tiện ích chuyển đổi định dạng tệp viết bằng **Go (Golang)** thuần, loại bỏ hoàn toàn giao diện cửa sổ nặng nề để tích hợp trực tiếp vào **Menu ngữ cảnh chuột phải của Windows Explorer** và chạy thường trực siêu nhẹ tại **System Tray**.

### Điểm nổi bật
- **Siêu nhẹ & Tối ưu RAM/CPU:** Biên dịch với `-ldflags="-H windowsgui -s -w"`, tiến trình System Tray chỉ tiêu thụ **~2–3 MB RAM** khi nghỉ; tiến trình chuyển đổi chạy ngầm xong sẽ **tự thoát ngay để trả lại 100% RAM**.
- **Ẩn tuyệt đối cửa sổ đen CMD:** Mọi tác vụ ngoại vi (`ffmpeg`, `LibreOffice`, `PowerShell COM`) đều khởi chạy ngầm qua `CREATE_NO_WINDOW` — không bao giờ nháy cửa sổ dòng lệnh.
- **Điều phối gom lô thông minh (Batch Coalescing):** Khi bôi đen hàng chục tệp cùng lúc trong Explorer, Kameleo tự gom lô qua **Windows Named Pipe**, giới hạn luồng an toàn (`2–4` luồng Media/Ảnh song song, `1` luồng tuần tự cho Office), tự động thêm hậu tố `_1`, `_2` nếu trùng tên và hiển thị **1 thông báo Toast duy nhất** kèm nút **"Mở thư mục"** (tự tô sáng tệp đích).
- **Thân thiện với cả Windows 10 & Windows 11:** Menu phân tầng theo đúng từng đuôi tệp (`SystemFileAssociations`), kèm nút bật/tắt nhanh **"Menu chuột phải nhanh Win11"** ngay trên System Tray.

---

## Định dạng hỗ trợ

| Nhóm tệp | Định dạng đầu vào | Định dạng đầu ra & Chất lượng |
| :--- | :--- | :--- |
| **Video** | `.mp4`, `.mkv`, `.avi`, `.mov`, `.webm` | `mp4` *(H.264 CRF 18 + AAC 320kbps)*, `mp3` *(320kbps)*, `wav` *(Lossless)*, `gif` *(24fps giữ độ phân giải gốc, bảng màu 2 lớp)* |
| **Audio** | `.mp3`, `.wav`, `.flac`, `.m4a`, `.ogg` | Chuyển đổi qua lại 2 chiều: `mp3` *(320kbps)*, `wav`, `flac` *(Level 8)*, `m4a` *(AAC 320kbps)*, `ogg` *(Vorbis Q9)* |
| **Hình ảnh** | `.png`, `.jpg`, `.jpeg`, `.webp`, `.heic`, `.bmp`, `.ico` | `png`, `jpg` *(95%, tự xoay chiều EXIF)*, `webp` *(95%)*, `bmp`, `ico` *(đa kích thước 16–256px)*, **PDF từng tệp** & **Gộp nhiều ảnh thành 1 PDF** *(giữ 100% độ phân giải gốc)* |
| **Tài liệu** | `.docx`, `.xlsx`, `.pptx` | `pdf` *(tự động gọi LibreOffice headless hoặc MS Office COM ẩn có sẵn trên máy)* |

---

## Cài đặt nhanh (Dành cho người dùng)

Bạn không cần cài đặt thêm bất kỳ phần mềm phụ trợ nào (FFmpeg đã được đóng gói sẵn bên trong bộ cài):

1. Truy cập mục [**Releases**](../../releases) ở thanh bên phải kho mã nguồn này.
2. Tải tệp **`Kameleo_Setup.exe`** ở phiên bản mới nhất.
3. Chạy `Kameleo_Setup.exe` để hoàn tất cài đặt.
4. Bấm **chuột phải** vào bất kỳ tệp Video, Audio, Hình ảnh hoặc Tài liệu Office nào ➔ chọn **Kameleo — Chuyển đổi sang** ➔ chọn định dạng mong muốn.

> **Mẹo trên Windows 11:** Nhấp chuột phải vào biểu tượng **Kameleo** ở khay hệ thống (System Tray) và bật **"Menu chuột phải nhanh Win11"** nếu bạn muốn menu Kameleo hiện ngay ở tầng đầu tiên mà không cần bấm *Show more options* (`Shift + F10`).

---

## Tự biên dịch từ mã nguồn (Build from Source)

### 1. Yêu cầu môi trường
- **Hệ điều hành:** Windows 10 / Windows 11 (64-bit)
- **Go:** Phiên bản `1.22+` ([go.dev/dl](https://go.dev/dl/))
- **Inno Setup 6:** Dùng để đóng gói bộ cài `Kameleo_Setup.exe` ([jrsoftware.org](https://jrsoftware.org/isdl.php))
- **FFmpeg Essentials:** Tải `ffmpeg-release-essentials.zip` từ [gyan.dev](https://www.gyan.dev/ffmpeg/builds/), giải nén lấy tệp `ffmpeg.exe` và đặt vào thư mục `bin/ffmpeg.exe`.

### 2. Các bước biên dịch

```powershell
# 1. Clone kho mã nguồn
git clone https://github.com/00zinn/Kameleo.git
cd Kameleo

# 2. Đặt tệp ffmpeg.exe vào thư mục bin/
#    Đường dẫn yêu cầu: .\bin\ffmpeg.exe

# 3. Chạy kịch bản tự động tạo Icon, nhúng PE Resource (.syso), build .exe và đóng gói Setup
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

Sau khi hoàn tất, sản phẩm nằm trong thư mục `dist/`:
- `dist\Kameleo.exe` — Tệp thực thi chính siêu nhẹ.
- `dist\Kameleo_Setup.exe` — Bộ cài đặt Offline hoàn chỉnh.

### 3. Sử dụng qua dòng lệnh (CLI)

```powershell
# Chạy biểu tượng ở khay hệ thống (mặc định khi mở không tham số)
Kameleo.exe --tray

# Chuyển đổi tệp ngầm từ CLI
Kameleo.exe --input "D:\Media\video.mkv" --to mp4

# Quản lý Menu ngữ cảnh chuột phải Windows
Kameleo.exe --register-menu
Kameleo.exe --unregister-menu
```

---

## Cấu trúc thư mục

```text
Kameleo/
├── assets/                 # Biểu tượng gốc kameleo.svg, icon đa cỡ, manifest DPI & go:embed
├── bin/                    # Nơi đặt ffmpeg.exe khi đóng gói (được loại trừ khỏi Git)
├── cmd/
│   ├── genicon/            # Công cụ kết xuất vector kameleo.svg -> .png & .ico đa độ phân giải
│   └── kameleo/            # Điểm vào chính của ứng dụng (CLI & System Tray)
├── installer/
│   └── Kameleo.iss         # Kịch bản đóng gói bộ cài Inno Setup 6 (LZMA2/ultra64)
├── internal/
│   ├── batch/              # Điều phối gom lô đa tệp qua Windows Named Pipe
│   ├── converter/          # Lõi chuyển đổi Media, Ảnh, ICO, EXIF, PDF & Office COM/LibreOffice
│   ├── formats/            # Định nghĩa ma trận định dạng & nhãn Menu chuột phải
│   ├── logger/             # Ghi nhận nhật ký xoay vòng tại %LOCALAPPDATA%\Kameleo
│   ├── notify/             # Thông báo Windows Toast kèm callback mở thư mục chọn sẵn tệp
│   ├── tray/               # Tiến trình System Tray siêu nhẹ (< 3 MB Private Working Set)
│   └── winreg/             # Quản lý Registry Context Menu, Autostart, URL Protocol & Win11 Menu
└── build.ps1               # Kịch bản tự động hóa toàn bộ quy trình Build & Packaging
```

## Giấy phép

Phân phối theo giấy phép **MIT License**.
