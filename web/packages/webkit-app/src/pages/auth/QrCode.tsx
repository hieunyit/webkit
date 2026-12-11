import React, { useEffect, useState } from 'react';

/** Vẽ mã QR (SVG) cho `value`. Thư viện qrcode-generator chỉ nạp khi component này mount (trang enroll). */
export function QrCode({ value, label, size = 160 }: { value: string; label: string; size?: number }) {
  const [svg, setSvg] = useState<{ n: number; d: string } | null>(null);

  useEffect(() => {
    let active = true;
    if (!value) return;
    void import('qrcode-generator').then((m) => {
      if (!active) return;
      const qr = m.default(0, 'M');
      qr.addData(value);
      qr.make();
      const n = qr.getModuleCount();
      let d = '';
      for (let r = 0; r < n; r++) for (let c = 0; c < n; c++) if (qr.isDark(r, c)) d += `M${c} ${r}h1v1h-1z`;
      setSvg({ n, d });
    });
    return () => {
      active = false;
    };
  }, [value]);

  return (
    <div
      role="img"
      aria-label={label}
      className="flex shrink-0 items-center justify-center rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-white p-2"
      style={{ width: size, height: size }}
    >
      {svg && (
        <svg
          data-testid="qr-svg"
          viewBox={`-2 -2 ${svg.n + 4} ${svg.n + 4}`}
          width="100%"
          height="100%"
          shapeRendering="crispEdges"
          aria-hidden="true"
        >
          <rect x="-2" y="-2" width={svg.n + 4} height={svg.n + 4} fill="#fff" />
          <path d={svg.d} fill="#000" />
        </svg>
      )}
    </div>
  );
}
