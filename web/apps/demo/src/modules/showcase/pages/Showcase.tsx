import React, { useState } from 'react';
import { ApiError } from '@hieunyit/webkit-core';
import { Download, FileText, Upload, XCircle } from 'lucide-react';
import {
  Button,
  Card,
  CardContent,
  Conflict412Dialog,
  DataRegion,
  EmptyState,
  ErrorState,
  FormField,
  Input,
  Wizard,
} from '@hieunyit/webkit-ui';

/**
 * Trang demo chỉ để xem/chụp các trạng thái UI (Wizard CSV, lưới trạng thái dữ liệu, hộp thoại 412).
 * Route: /showcase?view=wizard|states|conflict
 */
function Stat({ label, value, tone }: { label: string; value: number; tone?: 'danger' }) {
  return (
    <div
      className={`rounded-[var(--wk-r-3)] border bg-[var(--wk-surface)] px-5 py-4 [box-shadow:var(--wk-shadow-1)] ${tone === 'danger' ? 'border-[var(--wk-danger)]' : 'border-[var(--wk-border)]'}`}
    >
      <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{label}</div>
      <div
        className={`text-[length:var(--wk-text-xl)] font-semibold tabular-nums leading-8 ${tone === 'danger' ? 'text-[var(--wk-danger)]' : 'text-[var(--wk-fg)]'}`}
      >
        {value}
      </div>
    </div>
  );
}

const rowsErr = [
  { line: 14, col: 'email', value: 'binh.tran@congty', msg: 'Email không hợp lệ' },
  { line: 57, col: 'groups', value: 'Doi van hanh', msg: 'Không có nhóm này', hint: 'Đội vận hành' },
  { line: 133, col: 'email', value: 'ha.vo@congty.vn', msg: 'Trùng với user đang hoạt động' },
];

function CsvWizard() {
  const [skip, setSkip] = useState(false);
  return (
    <Wizard
      title="Mời người dùng từ CSV"
      description="Kiểm tra chưa ghi gì vào hệ thống. Phiên nhập hết hạn sau 24 giờ."
      headerAction={
        <Button variant="ghost" size="sm" className="text-[var(--wk-primary)]">
          <Download className="h-3.5 w-3.5" aria-hidden="true" />
          Tải file mẫu
        </Button>
      }
      onFinish={() => undefined}
      steps={[
        { id: 'upload', title: 'Tải file', content: <p>Chọn file CSV.</p> },
        { id: 'map', title: 'Ánh xạ cột', content: <p>Ánh xạ 4 cột.</p> },
        {
          id: 'check',
          title: 'Kiểm tra',
          bare: true,
          nextLabel: 'Tiếp tục với 49 dòng',
          footerExtra: (
            <label className="flex items-center gap-2 text-[length:var(--wk-text-sm)]">
              <input type="checkbox" checked={skip} onChange={(e) => setSkip(e.target.checked)} />
              Bỏ qua 3 dòng lỗi
            </label>
          ),
          content: (
            <div className="space-y-4">
              <div className="flex items-center gap-3 rounded-[var(--wk-r-3)] border border-[var(--wk-border)] px-4 py-3">
                <FileText className="h-5 w-5 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                <div className="min-w-0 flex-1">
                  <div className="font-semibold [overflow-wrap:anywhere]">nhan-su-thang-12.csv</div>
                  <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                    172 dòng · 18 KB · UTF-8 · ánh xạ 4 cột
                  </div>
                </div>
                <Button variant="outline" size="sm">
                  <Upload className="h-3.5 w-3.5" aria-hidden="true" />
                  Đổi file
                </Button>
              </div>
              <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4">
                <Stat label="Mời mới" value={42} />
                <Stat label="Cập nhật nhóm" value={7} />
                <Stat label="Không đổi" value={120} />
                <Stat label="Lỗi" value={3} tone="danger" />
              </div>
              <div className="overflow-x-auto rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)]">
                <div className="flex items-center justify-between px-5 py-3">
                  <h2 className="text-[length:var(--wk-text-base)] font-semibold">3 dòng lỗi</h2>
                  <Button variant="outline" size="sm">
                    <Download className="h-3.5 w-3.5" aria-hidden="true" />
                    Tải file lỗi (CSV)
                  </Button>
                </div>
                <table className="w-full min-w-[580px] border-separate border-spacing-0 text-left text-[length:var(--wk-text-sm)]">
                  <thead>
                    <tr className="bg-[var(--wk-subtle)] text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {['Dòng', 'Cột', 'Giá trị', 'Lỗi'].map((h) => (
                        <th key={h} scope="col" className="border-y border-[var(--wk-border)] px-3 py-2 font-semibold">
                          {h}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {rowsErr.map((r) => (
                      <tr key={r.line}>
                        <td className="border-b border-[var(--wk-border)] px-3 py-3 font-mono">{r.line}</td>
                        <td className="border-b border-[var(--wk-border)] px-3 py-3 font-mono">{r.col}</td>
                        <td className="border-b border-[var(--wk-border)] px-3 py-3 font-mono">{r.value}</td>
                        <td className="border-b border-[var(--wk-border)] px-3 py-3 text-[var(--wk-danger)]">
                          <span className="flex items-center gap-1.5">
                            <XCircle className="h-3.5 w-3.5" aria-hidden="true" />
                            {r.msg}
                          </span>
                          {r.hint && (
                            <span className="block pl-5 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                              Gợi ý: {r.hint}
                            </span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ),
        },
        { id: 'confirm', title: 'Xác nhận', content: <p>Tiếp tục với 49 dòng.</p> },
      ]}
    />
  );
}

function StatesGrid() {
  const err = new ApiError({ status: 500, requestId: '01JF2Q8M4ZK9P7W3', problem: { type: 'about:blank', title: 'Lỗi máy chủ', status: 500, code: 'internal', detail: 'Lỗi máy chủ (500). Gửi mã sau cho đội vận hành nếu lỗi lặp lại.' } });
  const cell = (title: string, hint: string, node: React.ReactNode) => (
    <section className="min-w-0 space-y-2" key={title}>
      <div className="flex items-baseline justify-between gap-2">
        <h2 className="text-[length:var(--wk-text-sm)] font-semibold">{title}</h2>
        <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{hint}</span>
      </div>
      <div className="min-w-0 rounded-[var(--wk-r-3)] [&>*]:min-h-[300px]">{node}</div>
    </section>
  );
  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8">Trạng thái của mọi vùng dữ liệu</h1>
        <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          Bảng, thẻ, danh sách đều có đủ các trạng thái dưới đây.
        </p>
      </div>
      <div className="grid gap-6 lg:grid-cols-3">
        {cell('Đang tải', 'skeleton, không spinner che trang', <DataRegion isLoading>{null}</DataRegion>)}
        {cell(
          'Rỗng lần đầu',
          'kèm nút tạo',
          <EmptyState
            title="Chưa có nhóm nào"
            description="Nhóm giúp gán quyền cho nhiều người một lần."
            createLabel="Tạo nhóm"
            onCreate={() => undefined}
          />,
        )}
        {cell(
          'Rỗng do lọc',
          'kèm nút xoá lọc',
          <EmptyState filtered description="Không user nào khớp “Trạng thái: Bị khoá”." onClearFilters={() => undefined} />,
        )}
        {cell('Lỗi', 'kèm request_id và thử lại', <ErrorState error={err} title="Không tải được danh sách" onRetry={() => undefined} />)}
        {cell(
          'Không có quyền',
          'nói rõ thiếu quyền gì',
          <DataRegion isLoading={false} isForbidden requiredPermission="audit:read">
            {null}
          </DataRegion>,
        )}
        {cell(
          'Nút bị khoá',
          'disable kèm lý do',
          <Card>
            <CardContent className="space-y-3 p-5">
              <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
                Nút trong trang không bị ẩn mà bị khoá, kèm lý do đọc được bằng trình đọc màn hình.
              </p>
              <div>
                <Button disabledReason="Cần quyền user:manage" showDisabledReasonInline>
                  Mời người dùng
                </Button>
              </div>
              <div>
                <Button variant="outline" disabledReason="Không vô hiệu hoá được chính mình" showDisabledReasonInline>
                  Vô hiệu hoá
                </Button>
              </div>
              <div>
                <Button variant="outline" disabledReason="Phải giữ ít nhất một yếu tố MFA" showDisabledReasonInline>
                  Gỡ
                </Button>
              </div>
            </CardContent>
          </Card>,
        )}
      </div>
    </div>
  );
}

export default function Showcase() {
  const view = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('view') : null;
  const [open, setOpen] = useState(true);
  if (view === 'states') return <StatesGrid />;
  if (view === 'conflict') {
    return (
      <>
        <p className="text-[var(--wk-muted-fg)]">Trang chi tiết (nền của hộp thoại 412).</p>
        <Conflict412Dialog
          open={open}
          onClose={() => setOpen(false)}
          title="Sửa người dùng"
          localValues={{ name: 'Trần Văn Bình', locale: 'English' }}
          serverValues={{ name: 'Trần Bình', locale: 'Tiếng Việt' }}
          fieldLabels={{ name: 'Họ tên', locale: 'Ngôn ngữ' }}
          onReloadLatest={() => setOpen(false)}
          footer={
            <>
              <Button variant="outline" onClick={() => setOpen(false)}>
                Huỷ
              </Button>
              <Button variant="primary">Lưu</Button>
            </>
          }
        >
          <FormField label="Họ tên">
            <Input defaultValue="Trần Văn Bình" />
          </FormField>
          <FormField label="Email">
            <Input defaultValue="binh.tran@congty.vn" readOnly />
          </FormField>
        </Conflict412Dialog>
      </>
    );
  }
  return <CsvWizard />;
}
