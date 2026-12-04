# MoonAGY

Giải pháp trọn gói (Local Gateway + Antigravity IDE Extension) do **moonio.vn** phát triển và tùy biến, giúp bạn chạy các model AI riêng (**ChatGPT Subscription**, **API Keys** như OpenRouter / OpenAI / Anthropic / DeepSeek / Qwen..., và **Local LLM** như Ollama / LM Studio) trực tiếp ngay bên trong **Antigravity IDE** trên Windows.

---

## Demo giao diện

| Bảng điều khiển MoonAGY trong Antigravity IDE | Danh sách Model hiển thị trong bộ chọn |
| :---: | :---: |
| ![Bảng điều khiển MoonAGY](./docs/images/moonagy-panel.png) | ![Bộ chọn Model với các model từ MoonAGY](./docs/images/moonagy-model-picker.png) |

---

## Tính năng nổi bật

- **Tích hợp trực tiếp vào Antigravity IDE**: Có icon **MoonAGY** ngay trên thanh sidebar bên trái (Activity Bar) và nút trạng thái `MoonAGY: ON/OFF` ở góc dưới bên phải.
- **Điều khiển Gateway 1 bấm**: `Start`, `Restart`, `Stop`, `Sync`, và `Restart Antigravity` ngay trong panel.
- **Tự động nhận model trên Windows**: Gán 3 biến môi trường User (`CLOUD_CODE_URL`, `GOOGLE_GEMINI_BASE_URL`, `AICODE_ENDPOINT_URL`) trỏ về `http://127.0.0.1:24180`, giúp mở Antigravity bình thường là nhận model ngay.
- **Tự động đồng bộ & làm mới**: Panel tự cập nhật trạng thái mỗi 5 giây khi đang mở; tự động lấy & đồng bộ model ngay sau khi đăng nhập ChatGPT OAuth xong.
- **An toàn cục bộ**: Mọi lưu lượng đi qua `127.0.0.1:24180`; thông tin tài khoản và key lưu cục bộ trong `%APPDATA%\moonagy\config.json`, không can thiệp file gốc của Antigravity.

---

## Yêu cầu hệ thống

- **Windows 10 / 11** (64-bit)
- **Go 1.26+** (để biên dịch `moonagy.exe`)
- **Node.js** (để kiểm tra cú pháp extension khi đóng gói)
- **Antigravity IDE**

---

## Cài đặt nhanh (1 lệnh)

Mở PowerShell và chạy:

```powershell
cd <thư_mục_moonagy>
powershell -ExecutionPolicy Bypass -File .\scripts\build-and-install.ps1
```

Script sẽ tự động:
1. Biên dịch `moonagy.exe` từ `gateway/` vào `%LOCALAPPDATA%\moonagy\bin\moonagy.exe` và thêm vào User `PATH`.
2. Tạo file tự chạy khi khởi động Windows (`Startup\moonagy.vbs`) và shortcut Start Menu (`MoonAGY Gateway`).
3. Đồng bộ cấu hình tích hợp Antigravity (`moonagy sync-antigravity`).
4. Đóng gói `ide-extension\moonagy-1.0.0.vsix` và cài extension `moonagy.moonagy-ide` vào Antigravity IDE.

Sau khi cài xong, vào Antigravity IDE nhấn **`Ctrl+Shift+P`** → **`Developer: Reload Window`** → **Enter** để hiện icon **MoonAGY** ở sidebar bên trái.

---

## Hướng dẫn sử dụng

### 1. Tab `Tổng quan`
- Bấm **Start** để khởi chạy Gateway local (`127.0.0.1:24180`).
- Bấm **Bật tự động** ở mục *Tự động nhận model (Windows Env)* để gán 3 biến môi trường User trên Windows.
- Bấm **Restart Antigravity** để tải lại cửa sổ IDE (lần đầu bật Windows Env nên đóng hẳn Antigravity rồi mở lại 1 lần).
- Mỗi khi vừa thêm tài khoản hoặc API key mới, bấm **Restart** để Gateway nạp danh sách model mới vào RAM.

### 2. Tab `Models`
- Hiển thị toàn bộ provider và danh sách model đang chạy.
- Tích chọn / bỏ chọn checkbox cạnh từng model để bật/tắt nhanh và tự động đồng bộ lại với Antigravity.

### Kết nối trong tab `Overview`
- **ChatGPT Subscription (Free / Plus / Pro)**:
  1. Bấm **Đăng nhập ChatGPT** → đăng nhập trên trình duyệt vừa mở.
  2. MoonAGY tự theo dõi đăng nhập; khi hoàn tất sẽ tự kéo danh sách model (`gpt-6.2-sol`, `gpt-6.2-astra`, `gpt-6.1-terra`, ...) và khởi động lại Gateway. (Hoặc bấm **Lấy & thêm models** bất cứ lúc nào.)
- **Local LLM (Ollama / LM Studio / vLLM / llama.cpp)**:
  - Bật sẵn server local rồi bấm **Quét & thêm Local LLM**.
- **API Provider (OpenRouter, OpenAI, Anthropic, DeepSeek, Gemini, Qwen, ...)**:
  - Chọn **Preset**, nhập **Model ID** và **API Key**, rồi bấm **Thêm & Sync**.

---

## Các lệnh CLI thường dùng

| Lệnh | Công dụng |
|---|---|
| `moonagy serve` | Chạy local gateway tại `127.0.0.1:24180` |
| `moonagy doctor --json` | Kiểm tra cấu hình, trạng thái sync và probe các model |
| `moonagy chatgpt login` | Đăng nhập tài khoản ChatGPT OAuth qua CLI |
| `moonagy chatgpt models --add --sync` | Kéo toàn bộ model ChatGPT vào cấu hình và sync |
| `moonagy detect-local --add --sync` | Quét Ollama / LM Studio / vLLM trên localhost |
| `moonagy sync-antigravity` | Đồng bộ danh sách model sang Antigravity |

---

## Gỡ cài đặt hoàn toàn

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\uninstall.ps1
```

Lệnh này sẽ dừng `moonagy.exe`, xóa cấu hình trong `%APPDATA%\moonagy`, gỡ extension `moonagy.moonagy-ide`, xóa Startup/Start Menu shortcut, dọn `PATH` và xóa 3 biến môi trường Windows.

---

## Cấu trúc thư mục

- `gateway/` — Mã nguồn Go của local gateway (`./cmd/moonagy`).
- `ide-extension/` — Mã nguồn extension **MoonAGY** (`moonagy.moonagy-ide`) cho Antigravity IDE.
- `docs/images/` — Ảnh chụp màn hình demo giao diện.
- `scripts/build-and-install.ps1` — Script build & cài đặt trọn gói.
- `scripts/uninstall.ps1` — Script gỡ cài đặt sạch sẽ.

---

## Tác giả & Bản quyền

- **Phát triển & tùy biến MoonAGY**: [moonio.vn](https://moonio.vn)
- **Giấy phép**: [MIT](LICENSE)
