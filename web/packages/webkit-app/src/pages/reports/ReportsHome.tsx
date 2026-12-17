import { usePermission } from '@hieunyit/webkit-core';
import { RequireBundle } from '../../i18n/lazyBundles';
import ReportsPage from './ReportsPage';

/** Dashboard surface owned by core and rendered inside Home. */
export default function ReportsHome() {
  const canRead = usePermission('reports:read').allowed;
  if (!canRead) return null;
  return (
    <RequireBundle name="reports">
      <ReportsPage embedded />
    </RequireBundle>
  );
}
