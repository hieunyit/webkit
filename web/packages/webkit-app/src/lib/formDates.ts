/** `YYYY-MM-DDTHH:mm` (datetime-local) hoặc `YYYY-MM-DD` -> ISO UTC; rỗng/sai -> undefined. */
export function toIso(local: string, endOfDay = false): string | undefined {
  if (!local) return undefined;
  const v = endOfDay && local.length === 10 ? `${local}T23:59:59` : local;
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

/** ISO -> giá trị cho input datetime-local (giờ địa phương). */
export function toLocalInput(iso?: string | null): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** Ngày hôm nay cộng `days`, dạng `YYYY-MM-DD` (mặc định cho input date). */
export function datePlus(days: number): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return d.toISOString().slice(0, 10);
}
