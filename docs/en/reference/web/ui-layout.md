# webkit-ui: page templates and layout

Use a template before you assemble a layout yourself: templates already have the title, states, shortcuts and the unsaved changes warning. Source: [PageTemplates.tsx](../../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx), [LayoutPrimitives.tsx](../../../../web/packages/webkit-ui/src/templates/LayoutPrimitives.tsx). Stories: [GoldenPatterns](../../../../web/packages/webkit-ui/src/stories/GoldenPatterns.stories.tsx), [HubPage](../../../../web/packages/webkit-ui/src/stories/HubPage.stories.tsx), [LayoutPrimitives](../../../../web/packages/webkit-ui/src/stories/LayoutPrimitives.stories.tsx).

| The page needs | Use |
|---|---|
| A list with filters, search, pagination | `ListPage` |
| One object | `DetailPage` |
| Editing on a full page | `FormPage` |
| Editing in a dialog | `FormDialog` |
| Several lists in tabs | `HubPage` |
| Several steps | `Wizard` |
| A settings area with a left menu | `SettingsLayout` |

## `ListPage<T extends {id: string}>`

| Prop | Meaning |
|---|---|
| `title?`, `description?`, `headingLevel?` (1\|2) | Page header |
| `primaryAction?`, `secondaryActions?` | Buttons in the header |
| `searchValue?`, `onSearchChange?`, `searchPlaceholder?`, `searchDebounceMs?` (0) | Search box; the `/` key focuses it |
| `filters?` (`ListFilter[]`) | Single-choice filters: `key`, `label`, `value` (`''` is off), `options` (`{value, label, group?}`), `onChange`, `valueLabel?` |
| `filterControls?`, `filterChips?` (`FilterChip[]`), `onClearAllFilters?` | Filters you render yourself |
| `savedFilters?`, `onApplySavedFilter?`, `onSaveFilter?(name)` | Saved filters |
| `clientSide?` (`false`) | Filters the loaded data; only when every row is loaded |
| `tableProps` (required) | Props of [`DataTable`](ui-data.md#datatable) |
| `hiddenCount?` | Number of rows hidden for lack of permission |

A full example with URL state, creation and bulk actions: [ResourceList.tsx](../../../../plugins/inventory/frontend/pages/ResourceList.tsx). A short version:

```tsx
import { useState } from 'react';
import { Button, ListPage } from '@hieunyit/webkit-ui';

type Note = { id: string; title: string };

export function NotesList({ rows, loading }: { rows: Note[]; loading: boolean }) {
  const [q, setQ] = useState('');
  return (
    <ListPage<Note>
      title="Notes"
      searchValue={q}
      onSearchChange={setQ}
      clientSide
      primaryAction={<Button>Add note</Button>}
      tableProps={{
        tableId: 'notes.list',
        data: rows,
        columns: [{ accessorKey: 'title', header: 'Title' }],
        isLoading: loading,
      }}
    />
  );
}
```

## `DetailPage`

Props: `title` (required), `subtitle?`, `onBack?`, `backLabel?`, `copyableId?`, `avatar?`, `statusBadge?`, `banner?`, `actions?`, `aside?`, `children?`, `tabs?` (`TabItem[]`) with `activeTab?`/`onTabChange?`, and `history?` (`{events, isLoading?, error?, onRetry?, actionLabel?}`, where `events` is `AuditEvent[]`).

`DetailPageFallback` (`isLoading`, `error?`, `onBack`, `backLabel?`, `onRetry?`) renders the loading or error state before the object is available. `BackButton` (`onClick`, `label?`).

```tsx
import { Button, DetailPage, DetailPageFallback, StatusDot } from '@hieunyit/webkit-ui';

export function NoteDetail(props: { title?: string; isLoading: boolean; error?: unknown; onBack: () => void }) {
  if (!props.title) return <DetailPageFallback isLoading={props.isLoading} error={props.error} onBack={props.onBack} />;
  return (
    <DetailPage
      title={props.title}
      onBack={props.onBack}
      statusBadge={<StatusDot tone="success">Active</StatusDot>}
      actions={<Button variant="outline">Edit</Button>}
    >
      <p>Content</p>
    </DetailPage>
  );
}
```

## `FormDialog` and `FormPage`

Both take `onSubmit` (a form event, usually `form.handleSubmit(...)`), `isSubmitting?`, `isDirty?`, `submitLabel?`, `submitDisabled?`, `conflict?` (the result of [`useConflict412`](ui-forms.md#version-conflicts-412)).

- `FormDialog` adds `open`, `onClose`, `title`, `description?`, `footerHint?`, `size?` (`md`), `maxWidthClass?`. Closing with unsaved changes asks for confirmation.
- `FormPage` adds `title`, `description?`, `headingLevel?`, `onCancel?`, `banner?`, `footerStart?`.

See the form example on [the Forms page](ui-forms.md#forms-with-zod-and-422-errors).

## `HubPage`

`title`, `description?`, `actions?`, `tabs` (`HubTab[]`: `TabItem` plus `actions?`), `activeTab`, `onTabChange`, `detail?`. Keep `activeTab` in the URL with [`useUrlState`](webkit-app.md#url-state).

```tsx
import { useState } from 'react';
import { HubPage } from '@hieunyit/webkit-ui';

export function AccessHub() {
  const [tab, setTab] = useState('users');
  return (
    <HubPage
      title="Access"
      activeTab={tab}
      onTabChange={setTab}
      tabs={[
        { id: 'users', label: 'Users', content: <p>…</p> },
        { id: 'groups', label: 'Groups', badge: 3, content: <p>…</p> },
      ]}
    />
  );
}
```

## `Wizard`

`steps` (`WizardStep[]`), `onFinish`, `onCancel?`, `isFinishing?`, `title?`, `description?`, `headerAction?`. Each step: `id`, `title`, `description?`, `content`, `canProceed?`, `nextLabel?`, `footerExtra?`, `bare?`.

```tsx
import { useState } from 'react';
import { Input, Wizard } from '@hieunyit/webkit-ui';

export function CreateWizard({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState('');
  return (
    <Wizard
      title="Create"
      onFinish={onDone}
      steps={[
        { id: 'name', title: 'Name', canProceed: name.trim() !== '', content: <Input value={name} onChange={(e) => setName(e.target.value)} /> },
        { id: 'review', title: 'Review', content: <p>{name}</p> },
      ]}
    />
  );
}
```

## `SettingsLayout`

`title`, `navItems` (`SettingsNavItem[]`: `id`, `label`, `icon?`, `active?`, `onClick?`, `to?`), `children`. The layout does not navigate to `to` by itself; navigate in `onClick`.

## Page frame

- `PageContainer` (`children`, `className?`): standard margins and width.
- `PageHeader` (`title`, `description?`, `actions?`, `headingLevel?` 1\|2\|3, `className?`).

```tsx
import { Button, PageContainer, PageHeader } from '@hieunyit/webkit-ui';

export function Plain() {
  return (
    <PageContainer>
      <PageHeader title="Report" description="This month's figures" actions={<Button>Export</Button>} />
    </PageContainer>
  );
}
```

## Props types

`ListPageProps`, `ListFilterOption`, `DetailPageProps`, `FormPageProps`, `FormDialogProps`, `HubPageProps`, `WizardProps`, `PageHeaderProps`.
