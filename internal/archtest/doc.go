// Package archtest enforces the dependency rules of internal/: between the
// shared folders, between the layers of a module, and between modules, which
// only talk through each other's contract package (see internal/README.md
// and internal/modules/README.md). The rules live in arch_test.go and
// run with the regular test suite, so a forbidden import fails CI instead of
// being caught (or missed) in review.
package archtest
