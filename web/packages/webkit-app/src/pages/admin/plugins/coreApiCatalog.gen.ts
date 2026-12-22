// Code generated from contracts/core-api/catalog.yaml by `make core-api-gen`; DO NOT EDIT.
// Risk (plan v2 §3.3) and personal data of the core_api objects behind plugin capabilities, for the approval UI.

export type CoreApiRisk = 'L0' | 'L1' | 'L2' | 'L3' | 'L4';

export interface CoreApiObjectInfo {
  risk: CoreApiRisk;
  personalData: readonly string[];
}

/** capabilities.core_read: one entry per core_api view. */
export const CORE_READ_CATALOG: Readonly<Record<string, CoreApiObjectInfo>> = {
  users_public: { risk: 'L1', personalData: ['name'] },
  users_contact: { risk: 'L3', personalData: ['name', 'email'] },
  groups_public: { risk: 'L1', personalData: [] },
  group_members_public: { risk: 'L2', personalData: ['membership'] },
  users_directory: { risk: 'L1', personalData: ['name'] },
  group_member_counts: { risk: 'L2', personalData: [] },
  stats_users_by_status: { risk: 'L2', personalData: [] },
  stats_logins_daily: { risk: 'L2', personalData: [] },
  stats_audit_daily: { risk: 'L2', personalData: [] },
  stats_jobs: { risk: 'L2', personalData: [] },
  stats_plugins: { risk: 'L2', personalData: [] },
};

/** capabilities.datasets_read: one entry per core dataset (the current actor's permission is checked on every query). */
export const DATASETS_READ_CATALOG: Readonly<Record<string, CoreApiObjectInfo>> = {
  'core.users_by_status': { risk: 'L2', personalData: [] },
  'core.logins_daily': { risk: 'L2', personalData: [] },
  'core.audit_daily': { risk: 'L2', personalData: [] },
  'core.jobs': { risk: 'L2', personalData: [] },
  'core.plugins': { risk: 'L2', personalData: [] },
};

/** Capabilities checked by a core_api function (capabilities.<key>), with the risk of that function. */
export const CAPABILITY_FUNCTION_CATALOG: Readonly<Record<string, CoreApiObjectInfo>> = {
  events_publish: { risk: 'L1', personalData: [] },
  jobs: { risk: 'L1', personalData: [] },
  audit_actions: { risk: 'L1', personalData: [] },
  notify: { risk: 'L2', personalData: [] },
  human_tx: { risk: 'L3', personalData: [] },
  machine_tx: { risk: 'L3', personalData: [] },
};
