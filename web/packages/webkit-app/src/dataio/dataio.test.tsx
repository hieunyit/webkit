import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { AuthProvider, createApiClient, createWebkitI18n } from '@hieunyit/webkit-core';
import { ImportWizard } from './ImportWizard';
import { ExportDialog } from './ExportDialog';
import { autoMap, parseCsv, readText, remapCsv, serializeCsv } from './csv';

const json = (b: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(b), { status, headers: { 'Content-Type': 'application/json', ...headers } });

function mount(ui: React.ReactNode, fetchImpl: typeof fetch) {
  const api = createApiClient({ fetchImpl });
  const i18n = createWebkitI18n('en');
  return render(
    <I18nextProvider i18n={i18n}>
      <AuthProvider api={api} skipInitialFetch initialSession={{ id: 's', status: 'active', csrf_token: 'c' }}>
        {ui}
      </AuthProvider>
    </I18nextProvider>,
  );
}

describe('CSV-01: csv helpers', () => {
  it('parse/serialize có nháy, xuống dòng trong ô và BOM', () => {
    const rows = parseCsv('﻿name,note\r\n"a, b","x ""y""\nz"\r\nc,d\r\n');
    expect(rows).toEqual([['name', 'note'], ['a, b', 'x "y"\nz'], ['c', 'd']]);
    expect(parseCsv(serializeCsv(rows))).toEqual(rows);
  });
  it('autoMap và remapCsv dựng lại tiêu đề chuẩn', () => {
    const rows = parseCsv('IP Address,Name,extra\n10.0.0.1,db,x\n');
    const m = autoMap(rows[0]!, ['name', 'ip_address', 'env']);
    expect(m).toEqual({ name: 1, ip_address: 0, env: -1 });
    expect(remapCsv(rows, m, ['name', 'ip_address', 'env'])).toBe('name,ip_address\r\ndb,10.0.0.1\r\n');
  });
});

describe('UI-03/CSV-01: ImportWizard', () => {
  it('tải file, ghép cột, validate, commit và hiện kết quả', async () => {
    const calls: { url: string; method: string; body?: unknown; headers: Record<string, string> }[] = [];
    let getImportCount = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? 'GET';
      calls.push({ url, method, body: init?.body, headers: (init?.headers ?? {}) as Record<string, string> });
      if (url.includes('/import-kinds/')) {
        return new Response('name,ip_address,env\n', { headers: { 'Content-Type': 'text/csv' } });
      }
      if (url.endsWith('/imports') && method === 'POST') {
        return json({ id: 'imp1', kind: 'k', mode: 'create_only', status: 'validating', created_at: 'x', expires_at: 'y' }, 202);
      }
      if (url.endsWith('/imports/imp1') && method === 'GET') {
        getImportCount++;
        const done = getImportCount >= 2;
        return json(
          { id: 'imp1', status: done ? 'succeeded' : 'ready', summary: { to_create: 2, to_update: 0, unchanged: 0, errors: 1 } },
          200,
          { ETag: '"v1"' },
        );
      }
      if (url.includes('/imports/imp1/rows')) {
        return json({ items: [{ line: 3, status: 'error', changes: [], errors: [{ pointer: '/ip', code: 'invalid_format', message: 'ip invalid' }] }] });
      }
      if (url.endsWith('/imports/imp1:commit')) {
        return json({ id: 'imp1', status: 'committing' }, 202);
      }
      return json({});
    });
    const onDone = vi.fn();
    mount(<ImportWizard kind="inventory.resources" title="Import" onClose={() => {}} onDone={onDone} />, fetchMock as never);

    // Chờ tiêu đề chuẩn được nạp trước khi chọn file
    await waitFor(() => expect(calls.some((c) => c.url.includes('/import-kinds/'))).toBe(true));
    const file = new File(['IP Address,Name\n10.0.0.1,db1\n10.0.0.2,db2\n10.0.0.x,db3\n'], 'r.csv', { type: 'text/csv' });
    // jsdom File.text có sẵn
    const input = document.querySelector('input[type=file]') as HTMLInputElement;
    await waitFor(() => expect(input).toBeTruthy());
    await new Promise((r) => setTimeout(r, 20));
    fireEvent.change(input, { target: { files: [file] } });
    await screen.findByText(/3 data rows/);

    fireEvent.click(screen.getByRole('button', { name: /next/i }));
    // Ghép cột tự động: name <- cột 2, ip_address <- cột 1
    const nameSel = (await screen.findByLabelText('Column for field name')) as HTMLSelectElement;
    expect(nameSel.value).toBe('1');
    expect((screen.getByLabelText('Column for field ip_address') as HTMLSelectElement).value).toBe('0');
    expect(screen.getByTestId('import-preview')).toHaveTextContent('db1');

    fireEvent.click(screen.getByRole('button', { name: /next/i }));
    // validate: upload multipart
    expect(await screen.findByText('1 errors')).toBeInTheDocument();
    expect(screen.getByText('2 to create')).toBeInTheDocument();
    expect(screen.getByTestId('import-errors')).toHaveTextContent('ip: Invalid format.');
    const upload = calls.find((c) => c.url.endsWith('/imports') && c.method === 'POST')!;
    expect(upload.body).toBeInstanceOf(FormData);
    const fd = upload.body as FormData;
    expect(fd.get('kind')).toBe('inventory.resources');
    expect(fd.get('mode')).toBe('create_only');
    const sent = await readText(fd.get('file') as Blob);
    expect(sent.split('\r\n')[0]).toBe('name,ip_address');

    // có lỗi thì phải bật "bỏ qua dòng lỗi" mới đi tiếp
    const next = screen.getByRole('button', { name: /next/i });
    expect(next).toBeDisabled();
    fireEvent.click(screen.getByLabelText('Skip rows with errors'));
    fireEvent.click(screen.getByRole('button', { name: /next/i }));
    fireEvent.click(await screen.findByRole('button', { name: /finish/i }));

    expect(await screen.findByTestId('import-result')).toHaveTextContent('2 created');
    const commit = calls.find((c) => c.url.endsWith(':commit'))!;
    expect(commit.headers['If-Match']).toBe('"v1"');
    expect(JSON.parse(String(commit.body))).toEqual({ skip_errors: true });
    expect(onDone).toHaveBeenCalled();
  });
});

describe('CSV-01: ExportDialog', () => {
  it('tạo job, theo dõi tiến độ rồi tải file', async () => {
    let polls = 0;
    const urls: string[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      urls.push(`${init?.method ?? 'GET'} ${url}`);
      if (url.endsWith('/exports') && init?.method === 'POST') {
        expect(JSON.parse(String(init.body))).toEqual({ kind: 'inventory.resources', format: 'csv', filter: { env: 'prod' } });
        return json({ id: 'e1', kind: 'inventory.resources', format: 'csv', status: 'queued', created_at: 'x', expires_at: 'y' }, 202);
      }
      if (url.endsWith('/exports/e1')) {
        polls++;
        return json({ id: 'e1', kind: 'inventory.resources', format: 'csv', status: polls < 2 ? 'running' : 'succeeded', row_count: 7 });
      }
      if (url.endsWith('/exports/e1/file')) {
        return new Response('a,b\n', { headers: { 'Content-Type': 'text/csv', 'Content-Disposition': 'attachment; filename="res.csv"' } });
      }
      return json({});
    });
    const created = vi.fn(() => 'blob:x');
    (URL as unknown as { createObjectURL: unknown }).createObjectURL = created;
    (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = () => {};
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    mount(<ExportDialog open onClose={() => {}} kind="inventory.resources" filter={{ env: 'prod' }} title="Export" />, fetchMock as never);
    // English core strings load on demand (webkit-core i18n): wait for them.
    fireEvent.click(await screen.findByRole('button', { name: 'Start export' }));
    expect(await screen.findByText('Running', {}, { timeout: 3000 })).toBeInTheDocument();
    expect(await screen.findByText('Export complete', {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.getByText('7 rows')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Download' }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(created).toHaveBeenCalled();
    expect(urls.some((u) => u.endsWith('/exports/e1/file'))).toBe(true);
  }, 15000);
});
