// Package kernel is the shared kernel of the modules: the few types and ports
// every module may depend on without depending on another module. It holds
// the transactor, the audit trail port and the in-process event bus.
//
// Keep it small: a type belongs here only when several modules need it and
// no single module owns it. Business types belong to a module and are shared
// through that module's contract package.
//
// It may import only utils/apperr. The architecture test enforces it.
package kernel
