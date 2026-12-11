/** CSV RFC 4180 tối thiểu: ô có dấu nháy, nháy đôi "" và xuống dòng trong ô. Bỏ BOM đầu file. */
export function parseCsv(text: string): string[][] {
  const src = text.replace(/^\uFEFF/, '');
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let inQuotes = false;
  for (let i = 0; i < src.length; i++) {
    const c = src[i]!;
    if (inQuotes) {
      if (c === '"') {
        if (src[i + 1] === '"') {
          cell += '"';
          i++;
        } else inQuotes = false;
      } else cell += c;
    } else if (c === '"') inQuotes = true;
    else if (c === ',') {
      row.push(cell);
      cell = '';
    } else if (c === '\n' || c === '\r') {
      if (c === '\r' && src[i + 1] === '\n') i++;
      row.push(cell);
      rows.push(row);
      row = [];
      cell = '';
    } else cell += c;
  }
  if (cell !== '' || row.length > 0) {
    row.push(cell);
    rows.push(row);
  }
  return rows.filter((r) => !(r.length === 1 && r[0] === ''));
}

export function serializeCsv(rows: string[][]): string {
  const esc = (v: string) => (/[",\r\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v);
  return rows.map((r) => r.map(esc).join(',')).join('\r\n') + '\r\n';
}

const norm = (s: string) => s.trim().toLowerCase().replace(/[\s\-.]+/g, '_');

/** Ghép tự động theo tên (không phân biệt hoa thường, khoảng trắng/gạch). Trả map trường đích -> chỉ số cột nguồn (-1: bỏ qua). */
export function autoMap(sourceHeaders: string[], targetFields: string[]): Record<string, number> {
  const src = sourceHeaders.map(norm);
  const out: Record<string, number> = {};
  const used = new Set<number>();
  for (const f of targetFields) {
    const idx = src.findIndex((h, i) => h === norm(f) && !used.has(i));
    out[f] = idx;
    if (idx >= 0) used.add(idx);
  }
  return out;
}

/** Dựng lại CSV theo tiêu đề chuẩn của máy chủ: chỉ giữ các trường đã ghép, đúng thứ tự trường đích. */
export function remapCsv(rows: string[][], mapping: Record<string, number>, targetFields: string[]): string {
  const fields = targetFields.filter((f) => (mapping[f] ?? -1) >= 0);
  const out: string[][] = [fields];
  for (const r of rows.slice(1)) out.push(fields.map((f) => r[mapping[f]!] ?? ''));
  return serializeCsv(out);
}

/** Đọc Blob/File thành chuỗi UTF-8 (FileReader làm dự phòng cho môi trường thiếu Blob.text). */
export function readText(blob: Blob): Promise<string> {
  if (typeof blob.text === 'function') return blob.text();
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result ?? ''));
    r.onerror = () => reject(r.error);
    r.readAsText(blob);
  });
}
