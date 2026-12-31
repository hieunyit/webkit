import React, { useMemo, useRef } from 'react';
import { parse, serialize, type DefaultTreeAdapterTypes } from 'parse5';

const STYLE_ATTR = 'data-wk-style';

/**
 * Tách CSS nội tuyến của e-mail khỏi HTML. srcdoc thừa kế CSP của trang (`style-src 'self'`) nên trình duyệt bỏ qua
 * mọi `style="…"` và `<style>` trong khung xem trước; CSS được giữ riêng để áp lại qua CSSOM, thứ CSP cho phép.
 */
function splitInlineStyles(html: string): { srcDoc: string; css: string } {
  // WebKit kiểm tra CSP ngay khi DOMParser đọc thuộc tính style, trước khi ta có thể gỡ nó.
  const doc = parse(html, { scriptingEnabled: false });
  const css: string[] = [];
  function prepare(parent: DefaultTreeAdapterTypes.ParentNode) {
    parent.childNodes = parent.childNodes.filter((node) => {
      if (!('tagName' in node)) return node.nodeName !== '#documentType';
      if (node.tagName === 'style') {
        css.push(serialize(node));
        return false;
      }
      if (['script', 'base'].includes(node.tagName) ||
          (node.tagName === 'meta' && node.attrs.some((attr) => attr.name === 'http-equiv'))) return false;
      node.attrs = node.attrs.filter((attr) => attr.name !== STYLE_ATTR);
      const style = node.attrs.find((attr) => attr.name === 'style');
      if (style) style.name = STYLE_ATTR;
      prepare(node);
      return true;
    });
  }
  prepare(doc);
  return { srcDoc: `<!doctype html>${serialize(doc, { scriptingEnabled: false })}`, css: css.join('\n') };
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
