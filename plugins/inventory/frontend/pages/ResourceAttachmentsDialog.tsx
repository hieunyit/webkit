import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { errorText, useAuth } from '@hieunyit/webkit-core';
import { Button, ConfirmDialog, Dialog, UploadField, formDataOf, useToast } from '@hieunyit/webkit-ui';
import { useInventoryApi, type Resource } from '../api/client';
import type { components } from '../api/schema';

type Attachment = components['schemas']['Attachment'];

/** Giới hạn của route POST /resources/{id}/attachments (server kiểm lại; đây chỉ để báo sớm). */
const MAX_BYTES = 10 * 1024 * 1024;
const ACCEPT = 'image/png,image/jpeg,image/gif,image/webp,application/pdf,text/plain,text/csv,.docx,.xlsx';

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/** Chỉ cho phép link tải cùng origin (GET /api/v1/files/{token}), chặn javascript: và link ngoài (kể cả "//x", "/\x"). */
function safeDownloadUrl(raw: string | undefined): string | null {
  try {
    return raw && new URL(raw, window.location.origin).origin === window.location.origin ? raw : null;
  } catch {
    return null;
  }
}

/**
 * Tệp đính kèm của một tài nguyên (R3): danh sách với link tải ký sẵn (GET /api/v1/files/{token} của lõi), tải lên có
 * tiến độ/huỷ/thử lại qua `api.upload` + `UploadField`, xoá (object được dọn bất đồng bộ qua sự kiện).
 */
export function ResourceAttachmentsDialog({
  resource,
  canWrite,
  onClose,
}: {
  resource: Resource | null;
  canWrite: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation('inventory');
  const { api } = useAuth();
  const inventoryApi = useInventoryApi();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [confirmDelete, setConfirmDelete] = useState<Attachment | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const rid = resource?.id ?? '';
  const key = ['inventory', 'attachments', rid];
  const query = useQuery({
    queryKey: key,
    enabled: Boolean(resource),
    queryFn: () => inventoryApi.GET('/resources/{resource_id}/attachments', { path: { resource_id: rid } }),
  });
  const remove = async (a: Attachment) => {
    setDeletingId(a.id);
    setDeleteError(null);
    try {
      await inventoryApi.DELETE('/resources/{resource_id}/attachments/{attachment_id}', {
        path: { resource_id: rid, attachment_id: a.id },
      });
      setConfirmDelete(null);
      toast({ title: t('attachments.deleted', { name: a.filename }), tone: 'success' });
      await qc.invalidateQueries({ queryKey: key });
    } catch (err) {
      setDeleteError(errorText(err)); // hiện trong hộp xác nhận
    } finally {
      setDeletingId(null);
    }
  };
  const items = query.data?.items ?? [];
  return (
    <>
      <Dialog open={Boolean(resource)} onClose={onClose} title={t('attachments.title', { name: resource?.name ?? '' })} maxWidthClass="max-w-xl">
        <div className="space-y-4" data-testid="inventory-attachments">
          {query.isLoading ? (
            <p className="text-[var(--wk-muted-fg)]">{t('attachments.loading')}</p>
          ) : query.error ? (
            <p role="alert" className="text-[var(--wk-danger)]">
              {errorText(query.error)}
            </p>
          ) : items.length === 0 ? (
            <p className="text-[var(--wk-muted-fg)]">{t('attachments.empty')}</p>
          ) : (
            <ul className="divide-y divide-[var(--wk-border)]" aria-label={t('attachments.listLabel')}>
              {items.map((a) => {
                const href = safeDownloadUrl(a.download_url);
                return (
                  <li key={a.id} className="flex items-center justify-between gap-2 py-2">
                    {href ? (
                      <a
                        className="min-w-0 truncate text-[var(--wk-primary)] underline"
                        href={href}
                        download={a.filename}
                        rel="noopener noreferrer"
                      >
                        {a.filename || a.id}
                      </a>
                    ) : (
                      <span className="min-w-0 truncate text-[var(--wk-muted-fg)]">{a.filename || a.id}</span>
                    )}
                    <span className="flex shrink-0 items-center gap-2 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
                      {a.content_type} · {formatBytes(a.size)}
                      {canWrite && (
                        <Button
                          size="sm"
                          variant="ghost"
                          disabled={deletingId === a.id}
                          onClick={() => {
                            setDeleteError(null);
                            setConfirmDelete(a);
                          }}
                          aria-label={t('attachments.delete', { name: a.filename })}
                        >
                          {t('attachments.deleteShort')}
                        </Button>
                      )}
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
          {canWrite && resource && (
            <UploadField
              key={rid}
              label={t('attachments.upload')}
              hint={t('attachments.hint')}
              accept={ACCEPT}
              maxBytes={MAX_BYTES}
              multiple
              upload={(file, o) => api.upload<Attachment>(`/resources/${rid}/attachments`, formDataOf(file), o)}
              onUploaded={() => void qc.invalidateQueries({ queryKey: key })}
            />
          )}
        </div>
      </Dialog>
      <ConfirmDialog
        open={Boolean(confirmDelete)}
        onClose={() => {
          if (!deletingId) {
            setConfirmDelete(null);
            setDeleteError(null);
          }
        }}
        onConfirm={() => {
          if (confirmDelete) void remove(confirmDelete);
        }}
        title={t('attachments.deleteConfirmTitle', { name: confirmDelete?.filename ?? '' })}
        description={t('attachments.deleteConfirmDesc')}
        confirmLabel={t('attachments.deleteShort')}
        danger
        loading={Boolean(deletingId)}
        error={deleteError}
      />
    </>
  );
}
