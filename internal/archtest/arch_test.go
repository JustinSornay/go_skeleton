package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/JustinSornay/go_skeleton"

type pkg struct {
	ImportPath string
	Imports    []string
}

// listPackages returns every folder of the module under root that holds Go
// files, with the imports of its non-test files. A folder holding only test
// files is listed with no imports, so the unknown-folder check still sees it;
// test files themselves may import test kits and are not checked. Reading
// the files directly (instead of running `go list`) lets the go test cache
// notice when an import changes.
func listPackages(t *testing.T, root string) []pkg {
	t.Helper()
	byDir := map[string]map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		dir, _ := filepath.Rel(root, filepath.Dir(path))
		if byDir[dir] == nil {
			byDir[dir] = map[string]bool{}
		}
		if strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			byDir[dir][p] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pkgs := make([]pkg, 0, len(byDir))
	for dir, imports := range byDir {
		p := pkg{ImportPath: module + "/" + filepath.ToSlash(dir)}
		if dir == "." {
			p.ImportPath = module
		}
		for imp := range imports {
			p.Imports = append(p.Imports, imp)
		}
		slices.Sort(p.Imports)
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// layer classifies a package by the folder it lives in.
type layer struct {
	// name is the folder under internal/ ("kernel", "utils", …), the layer
	// folder inside a module ("model", "service", …), "module" for a
	// module's root package (its wiring), or "cmd", "outside" (module
	// packages outside internal/ and cmd/, e.g. api), "external" (stdlib and
	// third-party) or "unknown" (a folder that is not a known layer).
	name string
	// module is the module a package belongs to (internal/modules/<module>/…),
	// empty outside internal/modules.
	module string
	// testkit is set for test-support packages (repositorytest, dbtest,
	// kerneltest): their name ends in "test", like the standard library's
	// httptest.
	testkit bool
}

// layers are the folders allowed directly under internal/.
var layers = []string{
	"app", "archtest", "config", "infrastructure", "kernel", "middleware",
	"modules", "utils",
}

// moduleLayers are the folders allowed directly in a module
// (internal/modules/<module>/), next to its root package.
var moduleLayers = []string{
	"contract", "controller", "dto", "migrations", "model", "repository", "service",
}

func classify(path string) layer {
	rel, ok := strings.CutPrefix(path, module+"/")
	if !ok {
		if path == module {
			return layer{name: "outside"}
		}
		return layer{name: "external"}
	}
	parts := strings.Split(rel, "/")
	switch {
	case parts[0] == "cmd":
		return layer{name: "cmd"}
	case parts[0] != "internal":
		return layer{name: "outside"}
	case len(parts) < 2 || !slices.Contains(layers, parts[1]):
		return layer{name: "unknown"}
	}
	testkit := parts[1] != "archtest" && strings.HasSuffix(parts[len(parts)-1], "test")
	if parts[1] != "modules" {
		return layer{name: parts[1], testkit: testkit}
	}
	switch {
	case len(parts) == 3:
		return layer{name: "module", module: parts[2]}
	case len(parts) > 3 && slices.Contains(moduleLayers, parts[3]):
		return layer{name: parts[3], module: parts[2], testkit: testkit}
	}
	return layer{name: "unknown"}
}

// Transport and storage packages the business layers must never import.
var (
	transport = []string{"net/http", "github.com/go-chi/chi"}
	storage   = []string{"database/sql", "github.com/jackc/pgx", "github.com/redis/go-redis"}
)

// self stands, in an allow list, for the folder of the importing package's
// own module (internal/modules/<module>).
const self = "{self}"

// rule restricts what a layer's non-test files may import.
type rule struct {
	// allow lists the module packages (path prefixes relative to the Go
	// module, self for the package's own module) the layer may import. Any
	// other package of the Go module is forbidden.
	allow []string
	// contracts also allows the contract packages of the other modules.
	contracts bool
	// outside also allows Go module packages outside internal/ (api).
	outside bool
	// deny lists import path prefixes that are forbidden even when allow or
	// the external rule would let them through.
	deny []string
}

// rules is the dependency matrix, documented in internal/README.md and
// internal/modules/README.md. Layers without an entry (app, archtest, cmd)
// are only subject to the global rules of TestDependencyRules.
var rules = map[string]rule{
	// Packages outside internal/ and cmd/ (api) stay independent of
	// internal/: otherwise a layer allowed to import them could reach a
	// forbidden one through them.
	"outside": {outside: true},
	"utils":   {allow: []string{"internal/utils"}},
	"config":  {},
	"kernel": {
		allow: []string{"internal/kernel", "internal/utils/apperr"},
		deny:  slices.Concat(transport, storage),
	},
	"infrastructure": {allow: []string{"internal/infrastructure", "internal/utils"}},
	"middleware":     {allow: []string{"internal/utils", "internal/infrastructure/auth"}},

	// Inside a module.
	"module": {
		allow:     []string{self, "internal/kernel", "internal/infrastructure", "internal/utils"},
		contracts: true,
	},
	"contract": {
		allow: []string{"internal/kernel", "internal/utils/apperr"},
		deny:  slices.Concat(transport, storage),
	},
	"model": {
		allow:     []string{self + "/contract", "internal/utils/apperr"},
		contracts: true,
		deny:      slices.Concat(transport, storage),
	},
	"service": {
		allow:     []string{self + "/model", self + "/contract", "internal/kernel", "internal/utils"},
		contracts: true,
		deny:      slices.Concat(transport, storage, []string{module + "/internal/utils/httpx"}),
	},
	"dto": {allow: []string{self + "/model", self + "/contract", "internal/utils"}},
	"repository": {
		allow: []string{self + "/model", self + "/contract", "internal/kernel", "internal/infrastructure/database", "internal/utils"},
		deny:  transport,
	},
	"controller": {
		allow: []string{self + "/service", self + "/dto", self + "/model", self + "/contract", "internal/utils", "internal/infrastructure/auth"},
	},
	"migrations": {},
}

func hasPrefix(imp string, prefixes []string) bool {
	for _, p := range prefixes {
		if imp == p || strings.HasPrefix(imp, p+"/") {
			return true
		}
	}
	return false
}

// violation returns why a package of layer from may not import imp, or ""
// when the import is allowed.
func violation(from layer, imp string) string {
	to := classify(imp)
	switch {
	case to.name == "cmd":
		return "nothing may import a command"
	case to.name == "app" && from.name != "cmd":
		return "only commands may import the composition root (internal/app)"
	case to.testkit && !from.testkit:
		return "production code must not import test kits"
	case to.module != "" && to.module != from.module:
		if from.module == "" && to.name != "module" && to.name != "contract" {
			return "outside its module, only a module's root package and contract may be imported"
		}
		if from.module != "" && to.name != "contract" {
			return "a module may only import another module's contract package"
		}
	}
	r, ok := rules[from.name]
	if !ok {
		return ""
	}
	if hasPrefix(imp, r.deny) {
		return from.name + " must not depend on " + strings.TrimPrefix(imp, module+"/")
	}
	allow := make([]string, len(r.allow))
	for i, a := range r.allow {
		allow[i] = strings.Replace(a, self, "internal/modules/"+from.module, 1)
	}
	switch {
	case to.name == "external":
		return ""
	case to.name == "outside":
		if r.outside {
			return ""
		}
	case to.module != "" && to.module != from.module && to.name == "contract":
		if r.contracts {
			return ""
		}
	default:
		if hasPrefix(strings.TrimPrefix(imp, module+"/"), allow) {
			return ""
		}
	}
	if len(allow) == 0 && !r.outside && !r.contracts {
		return from.name + " must not import other packages of the module"
	}
	if r.contracts {
		allow = append(allow, "other modules' contract packages")
	}
	if r.outside {
		allow = append(allow, "module packages outside internal/")
	}
	return from.name + " may only import " + strings.Join(allow, ", ")
}

func TestDependencyRules(t *testing.T) {
	pkgs := listPackages(t, "../..")
	if len(pkgs) < 10 {
		t.Fatalf("found only %d packages: wrong root?", len(pkgs))
	}
	for _, p := range pkgs {
		from := classify(p.ImportPath)
		name := strings.TrimPrefix(p.ImportPath, module+"/")
		if from.name == "unknown" {
			t.Errorf("%s: unknown folder; packages must live in internal/%v or in internal/modules/<module>/%v", name, layers, moduleLayers)
			continue
		}
		for _, imp := range p.Imports {
			if why := violation(from, imp); why != "" {
				t.Errorf("%s imports %s: %s", name, strings.TrimPrefix(imp, module+"/"), why)
			}
		}
	}
}

// TestViolations checks the matrix itself on representative imports, so a
// mistake in the rules cannot silently disable one of them.
func TestViolations(t *testing.T) {
	m := func(rel string) string { return module + "/" + rel }
	tests := []struct {
		from, imp string
		allowed   bool
	}{
		// Shared packages.
		{m("internal/kernel"), m("internal/utils/apperr"), true},
		{m("internal/kernel"), "net/http", false},
		{m("internal/kernel"), m("internal/infrastructure/database"), false},
		{m("internal/kernel"), m("internal/modules/project/contract"), false},
		{m("internal/kernel/kerneltest"), m("internal/kernel"), true},
		{m("internal/infrastructure/cache"), m("internal/utils/logging"), true},
		{m("internal/infrastructure/auth"), m("internal/config"), false},
		{m("internal/infrastructure/database"), m("internal/modules/project"), false},
		{m("internal/infrastructure/database/dbtest"), m("internal/modules/project/migrations"), false},
		{m("internal/infrastructure/database"), m("api"), false},
		{m("internal/middleware"), m("internal/infrastructure/auth"), true},
		{m("internal/middleware"), m("internal/infrastructure/database"), false},
		{m("internal/middleware"), m("internal/modules/project/service"), false},
		{m("internal/utils/httpx"), m("internal/utils/apperr"), true},
		{m("internal/utils/httpx"), m("internal/kernel"), false},
		{m("internal/config"), m("internal/utils/logging"), false},

		// Inside a module: the layer rules.
		{m("internal/modules/project/model"), m("internal/utils/apperr"), true},
		{m("internal/modules/project/model"), m("internal/modules/project/contract"), true},
		{m("internal/modules/project/model"), "net/http", false},
		{m("internal/modules/project/model"), "github.com/jackc/pgx/v5", false},
		{m("internal/modules/project/model"), m("internal/utils/httpx"), false},
		{m("internal/modules/project/model"), m("internal/modules/project/service"), false},
		{m("internal/modules/project/model"), m("internal/kernel"), false},
		{m("internal/modules/project/contract"), m("internal/kernel"), true},
		{m("internal/modules/project/contract"), m("internal/modules/project/model"), false},
		{m("internal/modules/project/contract"), m("internal/modules/invoice/contract"), false},
		{m("internal/modules/project/contract"), "net/http", false},
		{m("internal/modules/project/service"), m("internal/modules/project/model"), true},
		{m("internal/modules/project/service"), m("internal/kernel"), true},
		{m("internal/modules/project/service"), m("internal/utils/actor"), true},
		{m("internal/modules/project/service"), m("internal/utils/httpx"), false},
		{m("internal/modules/project/service"), "github.com/go-chi/chi/v5", false},
		{m("internal/modules/project/service"), m("internal/modules/project/repository"), false},
		{m("internal/modules/project/dto"), m("internal/utils/httpx"), true},
		{m("internal/modules/project/dto"), m("internal/modules/project/service"), false},
		{m("internal/modules/project/repository"), m("internal/infrastructure/database"), true},
		{m("internal/modules/project/repository"), m("internal/kernel"), true},
		{m("internal/modules/project/repository"), m("internal/infrastructure/cache"), false},
		{m("internal/modules/project/repository"), "net/http", false},
		{m("internal/modules/project/repository/repositorytest"), m("internal/modules/project/model"), true},
		{m("internal/modules/project/repository/repositorytest"), "github.com/go-chi/chi/v5", false},
		{m("internal/modules/project/controller"), m("internal/modules/project/service"), true},
		{m("internal/modules/project/controller"), m("internal/infrastructure/auth"), true},
		{m("internal/modules/project/controller"), m("internal/modules/project/repository"), false},
		{m("internal/modules/project/controller"), m("internal/infrastructure/database"), false},
		{m("internal/modules/project/controller"), m("internal/modules/project/repository/repositorytest"), false},
		{m("internal/modules/project/controller"), m("internal/kernel/kerneltest"), false},
		{m("internal/modules/project/migrations"), m("internal/utils/apperr"), false},
		{m("internal/modules/project"), m("internal/modules/project/repository"), true},
		{m("internal/modules/project"), m("internal/infrastructure/database"), true},
		{m("internal/modules/project"), m("internal/middleware"), false},
		{m("internal/modules/project"), m("internal/modules/project/repository/repositorytest"), false},

		// Between modules: only through the contract package.
		{m("internal/modules/invoice/service"), m("internal/modules/project/contract"), true},
		{m("internal/modules/invoice/model"), m("internal/modules/project/contract"), true},
		{m("internal/modules/invoice"), m("internal/modules/project/contract"), true},
		{m("internal/modules/invoice/service"), m("internal/modules/project/model"), false},
		{m("internal/modules/invoice/service"), m("internal/modules/project/service"), false},
		{m("internal/modules/invoice/repository"), m("internal/modules/project/repository"), false},
		{m("internal/modules/invoice/repository"), m("internal/modules/project/contract"), false},
		{m("internal/modules/invoice/dto"), m("internal/modules/project/contract"), false},
		{m("internal/modules/invoice/controller"), m("internal/modules/project/contract"), false},
		{m("internal/modules/invoice"), m("internal/modules/project"), false},
		{m("internal/modules/invoice"), m("internal/modules/project/service"), false},

		// Composition roots.
		{m("internal/app"), m("internal/modules/project"), true},
		{m("internal/app"), m("internal/modules/project/contract"), true},
		{m("internal/app"), m("internal/modules/project/repository"), false},
		{m("internal/app"), m("internal/infrastructure/database/dbtest"), false},
		{m("cmd/retention"), m("internal/modules/audit"), true},
		{m("cmd/retention"), m("internal/modules/audit/repository"), false},
		{m("cmd/api"), m("internal/app"), true},
		{m("internal/modules/project/service"), m("internal/app"), false},
		{m("internal/app"), m("cmd/api"), false},

		// Outside internal/.
		{m("api"), m("internal/modules/project/service"), false},
		{m("api"), m("internal/kernel"), false},
		{module, m("internal/utils/apperr"), false},
	}
	for _, tt := range tests {
		why := violation(classify(tt.from), tt.imp)
		if allowed := why == ""; allowed != tt.allowed {
			t.Errorf("%s -> %s: allowed = %v (%q), want %v", tt.from, tt.imp, allowed, why, tt.allowed)
		}
	}
}

// TestListPackagesSeesTestOnlyFolders guards the unknown-folder check: a
// leftover folder holding only test files must still be listed.
func TestListPackagesSeesTestOnlyFolders(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"internal/kernel/kernel.go":                   "package kernel\n\nimport \"errors\"\n\nvar _ = errors.New\n",
		"internal/platform/leftover/leftover_test.go": "package leftover_test\n\nimport \"net/http\"\n\nvar _ = http.MethodGet\n",
	}
	for rel, src := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string][]string{}
	for _, p := range listPackages(t, root) {
		got[p.ImportPath] = p.Imports
	}
	if imps, ok := got[module+"/internal/kernel"]; !ok || !slices.Equal(imps, []string{"errors"}) {
		t.Errorf("internal/kernel: got %v (listed: %v), want imports [errors]", imps, ok)
	}
	leftover := module + "/internal/platform/leftover"
	if imps, ok := got[leftover]; !ok || len(imps) != 0 {
		t.Errorf("test-only folder: listed=%v imports=%v, want listed with no imports", ok, imps)
	}
	if classify(leftover).name != "unknown" {
		t.Errorf("%s must be classified as unknown", leftover)
	}
}

func TestClassify(t *testing.T) {
	tests := map[string]layer{
		module + "/cmd/api":                                            {name: "cmd"},
		module + "/internal/app":                                       {name: "app"},
		module + "/internal/config":                                    {name: "config"},
		module + "/internal/kernel":                                    {name: "kernel"},
		module + "/internal/kernel/kerneltest":                         {name: "kernel", testkit: true},
		module + "/internal/middleware":                                {name: "middleware"},
		module + "/internal/infrastructure/database":                   {name: "infrastructure"},
		module + "/internal/infrastructure/database/dbtest":            {name: "infrastructure", testkit: true},
		module + "/internal/utils/httpx":                               {name: "utils"},
		module + "/internal/archtest":                                  {name: "archtest"},
		module + "/internal/modules/project":                           {name: "module", module: "project"},
		module + "/internal/modules/project/contract":                  {name: "contract", module: "project"},
		module + "/internal/modules/project/controller":                {name: "controller", module: "project"},
		module + "/internal/modules/project/dto":                       {name: "dto", module: "project"},
		module + "/internal/modules/project/migrations":                {name: "migrations", module: "project"},
		module + "/internal/modules/project/model":                     {name: "model", module: "project"},
		module + "/internal/modules/project/repository":                {name: "repository", module: "project"},
		module + "/internal/modules/project/repository/repositorytest": {name: "repository", module: "project", testkit: true},
		module + "/internal/modules/project/service":                   {name: "service", module: "project"},
		module + "/internal/modules/audit/repository":                  {name: "repository", module: "audit"},
		module + "/internal/modules":                                   {name: "unknown"},
		module + "/internal/modules/project/helpers":                   {name: "unknown"},
		module + "/internal/model":                                     {name: "unknown"},
		module + "/internal/platform/httpx":                            {name: "unknown"},
		module + "/api":                                                {name: "outside"},
		module:                                                         {name: "outside"},
		"net/http":                                                     {name: "external"},
	}
	for path, want := range tests {
		if got := classify(path); got != want {
			t.Errorf("classify(%q) = %+v, want %+v", path, got, want)
		}
	}
}
