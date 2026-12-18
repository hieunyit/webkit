// Which Go SDK call reads which core_api object (go/module/directory.go, deps.go; the SQL is in
// go/internal/platform/pluginiso/sdk_directory.go and deps.go). `capabilities describe` shows it, `doctor` uses
// SDK_USES to find a call whose capability the manifest does not declare. test/dx-sdk-map.test.mjs fails when the
// SDK starts reading a core_api object this table does not know, or when a key is not in the catalog.

/** core_api object id -> SDK calls that read it. */
export const SDK_CALLS = {
  users_public: ['Deps.Users.GetMany (UserReader, without e-mail)', 'Deps.Directory.Users.Get / GetMany when users_directory is not declared (CreatedAt zero)', 'module.LoadUsers, module.UserNames'],
  users_directory: ['Deps.Directory.Users.Get / GetMany', 'module.LoadUsers, module.UserNames'],
  users_contact: ['Deps.Users.GetMany (UserRef with e-mail)'],
  groups_public: ['Deps.Directory.Groups.Get / GetMany', 'module.LoadGroups'],
  group_members_public: [],
  group_member_counts: [],
  users_search: ['Deps.Directory.Users.Search'],
  users_page: ['Deps.Directory.Users.Page'],
  groups_search: ['Deps.Directory.Groups.Search'],
  groups_page: ['Deps.Directory.Groups.Page'],
  group_members_page: ['Deps.Directory.Memberships.MembersPage'],
  user_groups_page: ['Deps.Directory.Memberships.UserGroupsPage'],
  group_has_member: ['Deps.Directory.Memberships.HasMember'],
  stats_audit_range: ['Deps.CoreStats.AuditRange'],
  stats_logins_range: ['Deps.CoreStats.LoginsRange'],
  audit_append: ['Deps.Audit.InTx, module.Write (module.Change.Audit)'],
  publish_event: ['Deps.Events.Publish'],
  enqueue_job: ['Deps.Jobs.Enqueue'],
  notify_send: ['Deps.Notify.Send'],
};

/**
 * Go source patterns of SDK calls and the core_read views that make them work (any one of `anyOf`). What `doctor`
 * reports as WEBKIT-PERM-002 when none is declared. `what` completes "cannot ...".
 */
export const SDK_USES = [
  { re: /\.Directory\.Users\.(?:Search|Page)\s*\(/, anyOf: ['users_directory'], what: 'search or page users (Directory.Users.Search / Page)', bundle: 'iam.directory' },
  { re: /\.Directory\.Users\.(?:Get|GetMany)\s*\(|module\.(?:LoadUsers|UserNames)\s*\(/, anyOf: ['users_directory', 'users_public'], what: 'read users by id (Directory.Users.Get / GetMany, module.LoadUsers / UserNames)', bundle: 'iam.directory' },
  { re: /\.Directory\.Groups\.\w+\s*\(|module\.LoadGroups\s*\(/, anyOf: ['groups_public'], what: 'read groups (Directory.Groups, module.LoadGroups)', bundle: 'iam.groups' },
  { re: /\.Directory\.Memberships\.\w+\s*\(/, anyOf: ['group_members_public'], what: 'read memberships (Directory.Memberships)', bundle: 'iam.membership' },
  { re: /(?<!Directory)\.Users\.GetMany\s*\(/, anyOf: ['users_public', 'users_contact'], what: 'read users with Deps.Users', bundle: 'iam.directory' },
  { re: /\.CoreStats\.AuditRange\s*\(/, anyOf: ['stats_audit_daily'], what: 'read audit statistics (CoreStats.AuditRange)', bundle: '' },
  { re: /\.CoreStats\.LoginsRange\s*\(/, anyOf: ['stats_logins_daily'], what: 'read login statistics (CoreStats.LoginsRange)', bundle: '' },
];

/** A Go source reaches the Directory SDK (Deps.Directory or the module helpers over it). */
export const DIRECTORY_USE_RE = /\.Directory\.(?:Users|Groups|Memberships)\b|module\.(?:LoadUsers|LoadGroups|UserNames)\s*\(/;
