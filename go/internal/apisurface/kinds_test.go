package apisurface

// Interface kinds (ARC-05, docs/adr/ADR-interface-evolution.md). Every exported interface of a public package has
// exactly one kind, which decides whether adding a method to it is a breaking change.
const (
	// kindImplFramework: only the framework (and its own fakes in moduletest/testkit) implements it; downstream code
	// calls it. Adding a method in a MINOR release is additive.
	kindImplFramework = "impl:framework"
	// kindImplUser: downstream modules, plugins or apps implement it. It never gains a method inside a major;
	// add a new optional interface and check it with a type assertion instead.
	kindImplUser = "impl:user"
)

// interfaceKind maps "<public package>.<Type>" to its kind. When unsure, choose kindImplUser: it is the safe side.
var interfaceKind = map[string]string{
	// Services handed to modules in module.Deps (or returned by them).
	"module.Audit":                kindImplFramework,
	"module.Authz":                kindImplFramework,
	"module.ConfigSection":        kindImplFramework,
	"module.CoreStats":            kindImplFramework,
	"module.DatasetRegistry":      kindImplFramework,
	"module.DirectoryGroups":      kindImplFramework,
	"module.DirectoryMemberships": kindImplFramework,
	"module.DirectoryUsers":       kindImplFramework,
	"module.Events":               kindImplFramework,
	"module.HTTPClient":           kindImplFramework,
	"module.Human":                kindImplFramework,
	"module.Integrations":         kindImplFramework,
	"module.Jobs":                 kindImplFramework,
	"module.Machines":             kindImplFramework,
	"module.Notifier":             kindImplFramework,
	"module.PageCodec":            kindImplFramework,
	"module.Router":               kindImplFramework,
	"module.SealableStorage":      kindImplFramework,
	"module.SecretReader":         kindImplFramework,
	"module.Services":             kindImplFramework,
	"module.Settings":             kindImplFramework,
	"module.Storage":              kindImplFramework,
	"module.TxRunner":             kindImplFramework,
	"module.UserReader":           kindImplFramework,
	"module.Workspace":            kindImplFramework,

	// Implemented downstream: the module contract, its optional hooks and extension points.
	"module.AnonymizeProvider":    kindImplUser,
	"module.Clock":                kindImplUser, // tests and apps supply their own clocks
	"module.Closer":               kindImplUser,
	"module.CoreComponent":        kindImplUser,
	"module.DatasetProvider":      kindImplUser,
	"module.ExportKind":           kindImplUser,
	"module.ImportKind":           kindImplUser,
	"module.ImportKindV2":         kindImplUser,
	"module.MCPToolProvider":      kindImplUser,
	"module.Module":               kindImplUser,
	"module.OpenAPIProvider":      kindImplUser,
	"module.OwnershipProvider":    kindImplUser,
	"module.PersonalDataProvider": kindImplUser,
	"module.Plugin":               kindImplUser,
	"module.RegistryAware":        kindImplUser,
	"module.Runner":               kindImplUser,
	"module.ScopeBatchGetter":     kindImplUser,
	"module.GroupScope":           kindImplUser,
	"module.ScopeProvider":        kindImplUser,
	"module.ScopedSearchProvider": kindImplUser,
	"module.SearchProvider":       kindImplUser,
	"module.ServiceConsumer":      kindImplUser,
	"module.ServiceExporter":      kindImplUser,
	"module.ServiceProvider":      kindImplUser,
	"platform/dataset.Querier":    kindImplUser, // satisfied by pgx pools, conns and caller wrappers
	"platform/db.Querier":         kindImplUser, // satisfied by pgx pools, conns, transactions and caller wrappers
	"platform/idempotency.Store":  kindImplUser,
}
