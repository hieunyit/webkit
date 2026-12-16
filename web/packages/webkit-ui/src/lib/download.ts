/** Download a browser-created Blob through a same-origin object URL. */
export function downloadBlob(blob: Blob, filename: string): void {
  const safeName = [...filename]
    .map((char) => {
      const code = char.codePointAt(0) ?? 0;
      return char === '/' || char === '\\' || code < 32 || code === 127 ? '_' : char;
    })
    .join('')
    .slice(0, 180) || 'download';
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = safeName;
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
