# Goon Studio

Ứng dụng desktop tiếng Việt cho Goon. Bản Windows có launcher riêng, mở cửa sổ ứng dụng qua Microsoft Edge nếu có; nếu không, mở giao diện trong trình duyệt mặc định. Giao diện, biểu tượng và phông hệ thống nằm trên máy. Không cần Electron, Node hay CDN.

## Bắt đầu

1. Giải nén gói Windows vào **một thư mục riêng đáng tin cậy**, giữ nguyên cặp **Goon-Studio.exe** và **goon.exe**. Không đặt launcher cạnh một tệp goon.exe lạ. Mở Goon-Studio.exe.
2. Bấm **Chọn thư mục**. Chế độ mặc định là **Ngoại tuyến**: thử **Tổng quan dự án**, **Tìm điểm bắt đầu** hoặc **Tìm kiểm thử**. Những tác vụ này chỉ xem tên thư mục/tệp và phân loại theo phần mở rộng; không mở nội dung tệp, chạy mã dự án hay gọi AI.
3. Muốn hỏi về mã nguồn? Cấu hình CLI bằng **goon setup** trong terminal với URL và model của **nhà cung cấp bạn chọn**, sau đó mở lại Studio từ terminal có biến **GOON_API_KEY** dành cho đúng endpoint đó. Mở **Cấu hình kết nối**, kiểm tra thư mục, đích API, model và chọn **Dùng API chỉ đọc**. Không có endpoint hoặc model rõ ràng thì Studio không gửi. Chế độ này chỉ nhận GOON_API_KEY, không lấy key đã lưu trong credentials.json của CLI. Không nhập key vào cuộc hội thoại.
4. **Enter** gửi, **Shift+Enter** xuống dòng; nút hình vuông dừng lượt. **Ctrl/Cmd+K** mở **Bảng lệnh** để tìm lối tắt hoặc chuyển phiên trong cửa sổ. **↑/↓** chọn, **Enter** mở, **Esc** quay lại. Dùng **Alt+N** hoặc nút **Phiên mới** để bắt đầu phiên mới. Dùng nút **Lưu bản chép .txt** để xuất ra tệp riêng. Các phiên và bản nháp của giao diện nằm trong bộ nhớ của cửa sổ, không tự phục hồi sau khi tải lại/thoát. Bấm **×** cạnh số phiên bản để đóng dịch vụ ngay.

### Windows: đặt key cho riêng lần chạy này (không lưu key trong lịch sử)

Mở PowerShell từ thư mục đã giải nén. Thay URL và model dưới đây bằng giá trị **chính xác** từ nhà cung cấp bạn chọn; có thể bỏ hai dòng đầu nếu đã đặt trong cấu hình CLI. Hộp nhập key không hiển thị ký tự.

```powershell
$env:GOON_BASE_URL = 'https://YOUR-PROVIDER.example/v1'
$env:GOON_MODEL = 'YOUR-MODEL'
$env:GOON_API_KEY = [System.Net.NetworkCredential]::new('', (Read-Host 'Goon API key' -AsSecureString)).Password
Start-Process -FilePath '.\Goon-Studio.exe'
Remove-Item Env:GOON_API_KEY
```

### Phạm vi dữ liệu

- Ngoại tuyến khảo sát tối đa ba cấp, 650 mục, tối đa 150 mục mỗi thư mục. Bỏ qua mục ẩn, thư mục phụ thuộc/build, tệp đặc biệt và liên kết. Kết quả không phải cây đầy đủ hoặc xác nhận test đã chạy. Thư mục mạng do hệ điều hành gắn có thể tự thực hiện I/O; trên Windows, đường dẫn UNC và ổ mạng đã ánh xạ bị từ chối.
- Chế độ API có thể gửi **câu hỏi, tối đa sáu lượt API trước đã hoàn tất của phiên này** (được giới hạn kích thước), đường dẫn thư mục và **nội dung tệp CLI đọc trong đó** tới nhà cung cấp bạn chọn. Phụ thuộc quyền đọc của tài khoản và chính sách của nhà cung cấp; có thể mất phí. Tác vụ ngoại tuyến không được tự động gửi vào ngữ cảnh API.
- Studio không mở kho key. CLI chỉ nhận GOON_API_KEY từ môi trường của tiến trình Studio. Biến này không được gửi cho tiến trình trình duyệt, in ra log hoặc hiển thị trên giao diện. Chế độ API yêu cầu phiên bản CLI hỗ trợ cờ **--studio**; CLI cũ phải báo lỗi thay vì chuyển sang chế độ rộng hơn. Chạy qua stdin (không đưa câu hỏi vào danh sách lệnh hệ điều hành), chỉ đọc, không MCP/subagent/verify, không chuyển quyền phê duyệt. Không tái sử dụng lịch sử CLI của người dùng. Mỗi lượt chạy có thư mục dữ liệu tạm riêng được xóa khi tiến trình kết thúc bình thường. Nếu tiến trình hệ điều hành bị buộc tắt bất thường, thư mục tạm có thể còn lại.
- Máy chủ chỉ lắng nghe **127.0.0.1** ở cổng ngẫu nhiên. Danh tính origin/host và token ngẫu nhiên theo lần mở được kiểm tra trên mọi API. Không chia sẻ URL khởi động. Sau 15 phút không có giao diện hoạt động và không có lượt chạy, launcher tự thoát. Nếu cửa sổ cũ mất kết nối, mở lại launcher.

## Build (Go 1.24+)

Chỉ dùng thư viện chuẩn Go. CLI Rust là gói riêng, không thêm Go vào quá trình build CLI, không thêm phụ thuộc vào CLI.

```sh
cd desktop
go test ./...
go build -trimpath -o goon-studio .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o Goon-Studio.exe .
```

Khi chạy từ source, chỉ rõ **đường dẫn tuyệt đối** tới CLI đã kiểm tra; mặc định launcher chỉ tìm goon/goon.exe cạnh **chính launcher**, không tìm qua PATH hay thư mục dự án bạn chọn:

```sh
./goon-studio --workspace /absolute/project --cli /absolute/trusted/goon
```

## Kiểm tra tích hợp không dùng dịch vụ thật

```sh
# Kiểm tra hai lượt qua Rust CLI thật & nhà cung cấp SSE giả lập trên máy:
GOON_TEST_CLI=/abs/path/to/goon go test -count=1 -v ./...
# Kiểm tra bằng trình duyệt thật, Linux/máy CI cần Python 3 + Playwright + Chromium:
python tests/browser_smoke.py --studio /abs/path/to/goon-studio --cli /abs/path/to/goon \
  --chromium /abs/path/to/chromium --screenshots /tmp/studio-previews
```

Bỏ --cli để chỉ chạy smoke ngoại tuyến. Mọi test tạo dự án và dữ liệu giả trong thư mục tạm, không gửi API key thật. Bài test trình duyệt chạy qua launcher, kiểm tra chọn thư mục, lối tắt, phiên mới, xuất bản chép, theme, kích thước di động, và nếu có CLI thì kiểm tra luồng trả lời và nút dừng.
