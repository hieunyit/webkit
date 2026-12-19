/// <reference types="vitest/globals" />
import { deleteArchivedResources } from './bulk';
import type { components } from './api/schema';

type Resource = components['schemas']['Resource'];

it('only offers permanent deletion for archived inventory resources', () => {
  expect(deleteArchivedResources.permission).toBe('resource:archive');
  expect(deleteArchivedResources.appliesTo?.({ status: 'active' } as Resource)).toBe(false);
  expect(deleteArchivedResources.appliesTo?.({ status: 'archived' } as Resource)).toBe(true);
});
