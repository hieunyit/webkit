import React, { useMemo, useRef } from 'react';

const STYLE_ATTR = 'data-wk-style';

/**
 * Tách CSS nội tuyến của e-mail khỏi HTML. srcdoc thừa kế CSP của trang (`style-src 'self'`) nên trình duyệt bỏ qua
 * mọi `style="…"` và `<style>` trong khung xem trước; CSS được giữ riêng để áp lại qua CSSOM, thứ CSP cho phép.
 */
function splitInlineStyles(html: string): { srcDoc: string; css: string } {
  const doc = new DOMParser().parseFromString(html, 'text/html');
  const css = [...doc.querySelectorAll('style')].map((s) => s.textContent ?? '').join('\n');
  doc.querySelectorAll('style, script, base, meta[http-equiv]').forEach((el) => el.remove());
  doc.querySelectorAll('[style]').forEach((el) => {
    el.setAttribute(STYLE_ATTR, el.getAttribute('style') ?? '');
    el.removeAttribute('style');
  });
  return { srcDoc: `<!doctype html>${doc.documentElement.outerHTML}`, css };
}

function applyInlineStyles(doc: Document, css: string): void {
  doc.querySelectorAll<HTMLElement>(`[${STYLE_ATTR}]`).forEach((el) => {
    el.style.cssText = el.getAttribute(STYLE_ATTR) ?? '';
  });
  // Stylesheet phải tạo từ chính window của khung thì mới gắn được vào tài liệu đó.
  const Sheet = (doc.defaultView as (Window & typeof globalThis) | null)?.CSSStyleSheet;
  if (!css || !Sheet || !('replaceSync' in Sheet.prototype)) return;
  const sheet = new Sheet();
  sheet.replaceSync(css);
  doc.adoptedStyleSheets = [sheet];
}

/**
 * Khung xem trước HTML của e-mail. `allow-same-origin` để trang áp CSS qua CSSOM; KHÔNG có `allow-scripts`, nên nội
 * dung mẫu không chạy được script (không bao giờ thêm hai cờ này cùng nhau).
 */
export function EmailPreviewFrame({ title, html }: { title: string; html: string }) {
  const ref = useRef<HTMLIFrameElement>(null);
  const { srcDoc, css } = useMemo(() => splitInlineStyles(html), [html]);
  return (
    <iframe
      ref={ref}
      title={title}
      sandbox="allow-same-origin"
      srcDoc={srcDoc}
      onLoad={() => ref.current?.contentDocument && applyInlineStyles(ref.current.contentDocument, css)}
      className="h-64 w-full bg-[var(--wk-email-canvas)]"
    />
  );
}
