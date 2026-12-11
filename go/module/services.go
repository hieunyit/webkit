package module

import (
	"errors"
	"fmt"
	"reflect"
)

// Service registry: synchronous module-to-module calls (L1, review X1).
//
// A module that offers an API to other modules implements ServiceExporter and returns ServiceDefs built with
// ProvideService. A module that calls them implements ServiceConsumer and lists the names it needs; the app refuses
// to start when a required service has no provider, when two modules export the same name, or when the
// requirements form a cycle between modules. Implementations are resolved after every module's Init returned, so
// consumers look them up lazily (in handlers, jobs, Runners) with GetService / MustService:
//
//	// billing
//	func (m *Billing) Provides() []module.ServiceDef {
//		return []module.ServiceDef{module.ProvideService[billing.Invoices]("billing.invoices", func() billing.Invoices { return m.svc })}
//	}
//	// crm
//	func (m *CRM) Requires() []string { return []string{"billing.invoices"} }
//	inv := module.MustService[billing.Invoices](m.deps.Services, "billing.invoices")

// ErrServiceNotFound is returned by GetService for a name no module provides.
var ErrServiceNotFound = errors.New("service not found")

// ErrServicesNotReady is returned by GetService before the app resolved services (i.e. during Init).
var ErrServicesNotReady = errors.New("services are resolved after every module's Init: look them up in handlers, jobs or Runners")

// ServiceDef is one named service exported by a module. Build it with ProvideService.
type ServiceDef struct {
	Name string       // unique across modules, conventionally "<module>.<service>"
	Type reflect.Type // the declared type T (interface or concrete) consumers ask for
	Get  func() any   // returns the implementation; called once, after every module's Init
}

// ProvideService declares service name of type T; get is called after every module's Init (so it may return
// state built in Init). T is usually an interface type owned by the providing module.
func ProvideService[T any](name string, get func() T) ServiceDef {
	return ServiceDef{Name: name, Type: reflect.TypeFor[T](), Get: func() any { return get() }}
}

type (
	// ServiceExporter (optional): the module publishes services to other modules.
	ServiceExporter interface{ Provides() []ServiceDef }
	// ServiceConsumer (optional): the module needs these services; missing providers and cycles fail startup.
	ServiceConsumer interface{ Requires() []string }
)

// Services looks up resolved services by name (Deps.Services).
type Services interface {
	// Lookup returns the implementation registered under name; ErrServicesNotReady during Init, ErrServiceNotFound
	// when no module provides it.
	Lookup(name string) (any, error)
}

// GetService returns service name as T, or an error naming the service when it is missing, not resolved yet or
// not a T.
func GetService[T any](s Services, name string) (T, error) {
	var zero T
	if s == nil {
		return zero, fmt.Errorf("service %q: %w", name, ErrServicesNotReady)
	}
	v, err := s.Lookup(name)
	if err != nil {
		return zero, fmt.Errorf("service %q: %w", name, err)
	}
	t, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("service %q is %T, not %v", name, v, reflect.TypeFor[T]())
	}
	return t, nil
}

// MustService is GetService that panics on error (use for services listed in Requires, which startup guarantees).
func MustService[T any](s Services, name string) T {
	t, err := GetService[T](s, name)
	if err != nil {
		panic(err)
	}
	return t
}
