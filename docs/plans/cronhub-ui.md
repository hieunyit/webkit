# CronHub · Bàn giao UI/UX

Tài liệu này phác thảo trải nghiệm quản lý lịch chạy an toàn cho plugin CronHub. Hợp đồng, phạm vi backend và ràng buộc bảo mật nằm trong [đề xuất plugin-cronhub](plugin-cronhub.md). Thiết kế giao diện phải bám theo các quyết định đó.

## Mô hình và điều hướng

Dùng một mục điều hướng “CronHub” với hub có các tab **Jobs**, **Executions** và **Runners**. URL phản ánh trạng thái có thể chia sẻ qua `/cronhub/jobs`, `/cronhub/jobs/:jobId`, `/cronhub/executions`, `/cronhub/executions/:executionId`, `/cronhub/runners`. Giữ bộ lọc, phân trang và tab trong query khi quay lại danh sách. Áp dụng `useUrlState`/`useUrlPagination` theo mẫu frontend.

Mô hình đọc phải giúp người vận hành hiểu chuỗi liên kết **Job → revision bất biến → execution → target → attempt**. Job là cấu hình và trạng thái lịch hiện hành. Revision là snapshot đã tạo, không sửa tại chỗ. Execution là một lần kích hoạt gắn revision cụ thể. Mỗi target có kết quả riêng. Attempt là lần thử gửi/chạy tới target. Chi tiết execution hiển thị revision và danh sách target, rồi mở attempt từ từng target. Không gộp các cấp này thành một bảng trạng thái duy nhất.

## Khám phá chỉ đọc trước

Mặc định vào danh sách Jobs chỉ đọc. Bảng có tên, trạng thái enable, lịch/múi giờ, revision đang dùng gần nhất, lần chạy kế tiếp, lần execution gần nhất và kết quả tổng hợp. Bộ lọc gồm trạng thái, tìm tên và thời gian. Trạng thái rỗng giải thích cách tạo job nếu người dùng có quyền. Hàng mở trang chi tiết. Hành động sửa, publish, run/cancel chỉ hiện khi quyền phù hợp.

Trang Job có phần tổng quan, revision hiện hành/lịch sử và execution gần đây. Revision hiển thị mã/phiên bản, thời điểm tạo, người tạo, nguồn nội dung đã duyệt và ghi chú. Revision cũ luôn chỉ đọc. Trang Executions tập trung thời gian, job, revision, trigger, trạng thái tổng thể và số target thành công/thất bại/chưa xác định. Trang Runners hiển thị UUID, tên, môi trường, lần liên lạc cuối, trạng thái quản trị và kết nối riêng, không phơi bày bí mật kết nối.

Ở CH04, dùng tab Lịch phát hiện để xem nguồn đã lọc, độ mới, chủ lịch, tình trạng tương thích và sai khác 10 mốc dự báo. Mục chưa nhập không có revision hoặc execution giả. Giấu mọi nút ghi trong chặng chỉ đọc. Bổ sung tab Executions khi có ledger. Trên trang Runners, phân biệt máy đăng ký với target là bản chụp của máy thuộc một execution.

## Tạo và phát hành thay đổi

Biểu mẫu tạo/sửa dùng `FormPage` hoặc `FormDialog` theo ngữ cảnh, chia phần thông tin, lịch/múi giờ, nội dung và targets. Nội dung chọn từ **danh mục tác vụ đã duyệt**. Không có ô nhập lệnh tự do. Hiển thị tên/phiên bản mục catalog và mô tả tác động. Targets chỉ chọn từ danh sách đã đăng ký, có phân trang/lọc và cảnh báo target offline hoặc chưa rõ khả năng.

Lưu tạo draft revision mới. Preview trước submit tóm tắt nội dung, lịch, phạm vi targets và khác biệt với revision đang publish. Publish yêu cầu quyền riêng, xác nhận revision đích và hiển thị rõ rằng revision mới bất biến. Thay đổi tiếp theo tạo revision mới. Không dùng nút “Save” mơ hồ cho cả lưu draft và phát hành. Thao tác run thủ công tạo execution tham chiếu revision đã publish. Cancel xác nhận execution cụ thể và giải thích chỉ ngăn phần việc còn có thể hủy.

## Trạng thái và an toàn vận hành

Phân biệt `policy_denied` là bị chính sách chặn. Hiển thị lý do có thể đọc được và không gán thành lỗi thực thi. Kết quả tổng thể có thể là partial khi targets cho kết quả khác nhau. Offline mô tả kết nối của máy. Chỉ hiển thị **unknown/chưa xác định** khi có thể đã bắt đầu nhưng thiếu bằng chứng kết quả sau hạn xác nhận. Giữ nguyên kết quả đã xác nhận khi máy về sau offline. Giải thích thời điểm cập nhật cuối. Không đánh dấu execution thành công chỉ vì một target thành công.

Trạng thái thu thập log độc lập với trạng thái thực thi. Các trạng thái gồm pending, available, unavailable/expired hoặc denied không được làm đổi kết quả job/attempt. Khu log có quyền riêng. Nút tải xuống chỉ xuất hiện khi có quyền, hiển thị thời hạn/khả dụng và không làm lộ nội dung log trong bảng tổng quan. Lỗi tải log có retry riêng.

Ở CH11, dùng [HubPage và các template trang](../../web/packages/webkit-ui/src/templates/PageTemplates.tsx). Calendar hiển thị lịch dự kiến theo múi giờ và bảo trì trùng lịch. Trang chi tiết thực thi có bộ chọn máy, từng attempt, timeline và log. Khi cuộn lên, tạm dừng tự cuộn. Hiển thị log dạng text, giới hạn số dòng render, đánh dấu khoảng thiếu dữ liệu. Không đưa nội dung log vào URL. Dùng chung bộ chọn ngày của Webkit.

Khi đổi đích hoặc rollback, hiển thị diff và yêu cầu duyệt lại. Nếu nhận 412, giữ thay đổi cục bộ để đối chiếu. Khi pause hoặc disable, hiển thị số máy đang chờ xác nhận. Ở CH12, liên kết tới dashboard Home và danh sách sự cố. Chỉ báo thành công một lần qua Toast. Dùng nội dung trong trang cho trạng thái dài hạn.

## Quyền, ngôn ngữ và khả năng tiếp cận

Kiểm tra từng thao tác theo scope. `cronhub:read` xem dữ liệu. `cronhub:logs` xem log. `cronhub:download` tải log. `cronhub:write` tạo/sửa draft. `cronhub:approve` phê duyệt độc lập với người viết. `cronhub:publish` phát hành revision. `cronhub:run` kích hoạt. `cronhub:cancel` hủy. `cronhub:manage` quản trị targets/chính sách. Ẩn hoặc vô hiệu hóa hành động theo quyền, nhưng API vẫn là nơi thực thi kiểm soát. Khi quyền đang tải, không báo “bị từ chối”. Khi lỗi quyền, nêu rõ hành động bị chặn.

Mọi chuỗi dùng i18n namespace `cronhub`, có khóa tương đương vi/en cho nhãn, trợ giúp, lỗi, trạng thái, xác nhận và aria-label. Định dạng lịch/mốc thời gian theo locale, đồng thời luôn cho biết timezone. Icon trạng thái đi kèm chữ và không chỉ dựa vào màu. Bảng có tiêu đề cột rõ, điều khiển keyboard/focus, vùng thông báo trạng thái cho kết quả thao tác và nhãn truy cập cho menu/nút biểu tượng.

Trên màn nhỏ, bảng chuyển thành thẻ có thứ tự thông tin và hành động rõ. Bộ lọc mở trong panel, nút chính luôn dễ tìm. Không yêu cầu hover, không cắt trạng thái hoặc revision quan trọng. Log dài và metadata có thể cuộn riêng.

## Kiểm chứng giao diện

Dùng template `ListPage`, `DetailPage`/`DetailPageFallback`, `FormPage`/`FormDialog` hiện có thay vì tạo mẫu mới. Test trạng thái tải, rỗng, lỗi/retry, 403, offline/unknown, partial, policy_denied, log status tách biệt, revision bất biến, quyền từng action, vi/en và điều hướng URL. Kiểm tra keyboard/focus và viewport hẹp. Xác nhận không có đường nhập/chạy raw command. Chạy test liên quan, `npm --prefix web run typecheck`, `npm --prefix web run lint` và `npm --prefix web run check:i18n` theo hướng dẫn repo.
