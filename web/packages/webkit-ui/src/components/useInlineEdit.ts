import { useRef, useState } from 'react';

interface EditingCell {
  rowId: string;
  colId: string;
  value: string;
}

/** Double-click cell editing: Enter or blur saves, Escape cancels. */
export function useInlineEdit<T>(onInlineEdit: ((row: T, columnId: string, value: string) => Promise<void>) | undefined) {
  const [editingCell, setEditingCell] = useState<EditingCell | null>(null);
  // Enter and the blur it triggers (or a second Enter) must not save twice; a failed save keeps the editor open.
  const inlineSaving = useRef(false);
  const cancelledInline = useRef(false);
  // Value the caller rejected: a later blur does not resend it unchanged (Enter is the explicit retry).
  const failedInline = useRef<{ rowId: string; colId: string; value: string } | null>(null);
  const commitInlineEdit = async (row: T, explicit = true) => {
    if (!editingCell || !onInlineEdit || inlineSaving.current) return;
    const failed = failedInline.current;
    if (!explicit && failed && failed.rowId === editingCell.rowId && failed.colId === editingCell.colId && failed.value === editingCell.value) return;
    inlineSaving.current = true;
    try {
      await onInlineEdit(row, editingCell.colId, editingCell.value);
      failedInline.current = null;
      setEditingCell(null);
    } catch {
      // The caller reports the error; stay in edit mode so the value is not lost.
      failedInline.current = { rowId: editingCell.rowId, colId: editingCell.colId, value: editingCell.value };
    } finally {
      inlineSaving.current = false;
    }
  };

  const startEdit = (cell: EditingCell) => {
    cancelledInline.current = false;
    setEditingCell(cell);
  };
  const cancelEdit = () => {
    cancelledInline.current = true;
    failedInline.current = null;
    setEditingCell(null);
  };
  const blurEdit = (row: T) => {
    if (cancelledInline.current) {
      cancelledInline.current = false;
      return;
    }
    void commitInlineEdit(row, false);
  };

  return { editingCell, setEditingCell, startEdit, cancelEdit, blurEdit, commitInlineEdit };
}

export type InlineEdit<T> = ReturnType<typeof useInlineEdit<T>>;
