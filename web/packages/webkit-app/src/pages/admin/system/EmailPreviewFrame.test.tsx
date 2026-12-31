import React from 'react';
import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { EmailPreviewFrame } from './EmailPreviewFrame';

it('giữ nội dung email và tách CSS trước khi chuyển mẫu vào iframe sandbox', () => {
  const html = '<!doctype html><html lang="vi"><head><style>p { color: blue }</style></head>' +
    '<body><p data-wk-style="old" STYLE="color:red">A &amp; B</p><p>style="text"</p></body></html>';
  render(<EmailPreviewFrame title="Mẫu thư" html={html} />);
  const frame = screen.getByTitle('Mẫu thư');
  expect(frame.getAttribute('sandbox')).toBe('allow-same-origin');
  const doc = new DOMParser().parseFromString(frame.getAttribute('srcdoc') ?? '', 'text/html');
  expect(doc.documentElement.lang).toBe('vi');
  expect(doc.querySelector('style, [style]')).toBeNull();
  expect(doc.querySelector('p')?.getAttribute('data-wk-style')).toBe('color:red');
  expect(doc.querySelector('p')?.textContent).toBe('A & B');
  expect(doc.querySelector('p + p')?.textContent).toBe('style="text"');
});
