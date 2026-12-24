import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { axe } from 'vitest-axe';
import { I18nextProvider } from 'react-i18next';
import { ApiError, createWebkitI18n } from '@hieunyit/webkit-core';
import { UploadField, type UploadFn } from './index';

const withI18n = (ui: React.ReactNode) => <I18nextProvider i18n={createWebkitI18n('en')}>{ui}</I18nextProvider>;
const file = (name = 'a.png', size = 10) => new File([new Uint8Array(size)], name, { type: 'image/png' });

async function choose(f: File) {
  const input = (await screen.findByLabelText('Drop a file here or choose one')) as HTMLInputElement;
  fireEvent.change(input, { target: { files: [f] } });
}

describe('R3 UploadField', () => {
  it('uploads with progress and reports success', async () => {
    const onUploaded = vi.fn();
    const upload: UploadFn<{ id: string }> = async (_f, o) => {
      o.onProgress({ percent: 40 });
      return { id: 'x' };
    };
    const { container } = render(withI18n(<UploadField upload={upload} onUploaded={onUploaded} />));
    await choose(file());
    await waitFor(() => expect(onUploaded).toHaveBeenCalledWith({ id: 'x' }, expect.any(File)));
    expect(await screen.findByText('a.png uploaded')).toBeInTheDocument();
    expect((await axe(container)).violations).toEqual([]);
  });

  it('shows the problem code text and retries with the same idempotency key', async () => {
    const keys: string[] = [];
    let n = 0;
    const upload: UploadFn<unknown> = async (_f, o) => {
      keys.push(o.idempotencyKey);
      n += 1;
      if (n === 1) {
        throw new ApiError({ status: 415, problem: { type: 'about:blank', title: 'x', status: 415, code: 'file_type_not_allowed', request_id: '' } });
      }
      return {};
    };
    // The English core bundle loads lazily and the error text is resolved once, when the upload fails: wait for the
    // bundle first, otherwise a slow import leaves the Vietnamese fallback on screen.
    const i18n = createWebkitI18n('en');
    await waitFor(() => expect(i18n.hasResourceBundle('en', 'core')).toBe(true));
    render(<I18nextProvider i18n={i18n}><UploadField upload={upload} /></I18nextProvider>);
    await choose(file());
    expect(await screen.findByRole('alert')).toHaveTextContent('This file type is not allowed.');
    fireEvent.click(screen.getByRole('button', { name: 'Retry upload of a.png' }));
    await waitFor(() => expect(n).toBe(2));
    expect(keys[0]).toBe(keys[1]);
  });

  it('cancels an upload in flight', async () => {
    const upload: UploadFn<unknown> = (_f, o) =>
      new Promise((_res, rej) => o.signal.addEventListener('abort', () => rej(new DOMException('Aborted', 'AbortError'))));
    render(withI18n(<UploadField upload={upload} />));
    await choose(file());
    expect(screen.getByRole('progressbar', { name: 'Upload progress of a.png' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel upload of a.png' }));
    expect(await screen.findByText('Cancelled')).toBeInTheDocument();
  });

  it('refuses a file over maxBytes without calling upload', async () => {
    const upload = vi.fn();
    render(withI18n(<UploadField upload={upload} maxBytes={5} />));
    await choose(file('big.png', 10));
    expect(await screen.findByRole('alert')).toHaveTextContent('The file is larger than 5 B.');
    expect(upload).not.toHaveBeenCalled();
  });

  /** Upload không bao giờ xong, ghi lại signal của từng lần gọi. */
  const hanging = () => {
    const signals: AbortSignal[] = [];
    const upload: UploadFn<unknown> = (_f, o) => {
      signals.push(o.signal);
      return new Promise((_res, rej) => o.signal.addEventListener('abort', () => rej(new DOMException('Aborted', 'AbortError'))));
    };
    return { signals, upload };
  };

  it('aborts the upload in flight on unmount (external review #7)', async () => {
    const { signals, upload } = hanging();
    const { unmount } = render(withI18n(<UploadField upload={upload} />));
    await choose(file());
    await waitFor(() => expect(signals).toHaveLength(1));
    expect(signals[0]!.aborted).toBe(false);
    unmount();
    expect(signals[0]!.aborted).toBe(true);
  });

  it('aborts the replaced upload when one file only, keeps both when multiple (external review #7)', async () => {
    const one = hanging();
    const { unmount } = render(withI18n(<UploadField upload={one.upload} />));
    await choose(file('a.png'));
    await choose(file('b.png'));
    await waitFor(() => expect(one.signals).toHaveLength(2));
    expect(one.signals.map((s) => s.aborted)).toEqual([true, false]);
    expect(screen.queryByText(/a\.png \(/)).not.toBeInTheDocument();
    unmount();

    const many = hanging();
    render(withI18n(<UploadField multiple upload={many.upload} />));
    await choose(file('a.png'));
    await choose(file('b.png'));
    await waitFor(() => expect(many.signals).toHaveLength(2));
    expect(many.signals.map((s) => s.aborted)).toEqual([false, false]);
  });
});
