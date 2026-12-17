# Ajouter un module

Le code métier est rangé **par module** : un module est un dossier `internal/modules/<module>/` qui
contient tout ce qui concerne un domaine (modèle, SQL, cas d'usage, HTTP, migrations), découpé en
couches à l'intérieur. Les modules ne se parlent que par le paquet `contract` de l'autre module et par
les événements du bus interne. Les règles sont décrites dans
[`internal/modules/README.md`](../internal/modules/README.md) et vérifiées par `internal/archtest`.

Exemple : un module `invoice` (les factures d'un utilisateur, rattachées à un de ses projets). Il
montre les deux façons dont un module dépend d'un autre :

- **une lecture** : à la création d'une facture, il vérifie que le projet existe et appartient à
  l'utilisateur, par le port `contract.Projects` du module project ;
- **une réaction** : quand le module project publie `contract.ProjectDeleted`, il supprime les
  factures du projet, dans la même transaction.

Les étapes 1 à 11 construisent `POST /v1/invoices` et `GET /v1/invoices/{id}` ; la section
[« Lister, modifier, supprimer »](#lister-modifier-supprimer) complète le CRUD. Le plus rapide est de
copier le module `project` et de renommer. Tout le code de ce guide a été compilé et testé (tests
unitaires, contrat sur PostgreSQL et bout en bout).

| Étape | Fichier(s) dans `internal/modules/invoice/` | Détails |
|---|---|---|
| 1 | les dossiers du module | [modules](../internal/modules/README.md) |
| 2 | `model/invoice.go` | [model](../internal/modules/project/model/README.md) |
| 3 | `migrations/`, `repository/invoice_repository.go` | [repository](../internal/modules/project/repository/README.md) |
| 4 | `repository/repositorytest/` (fake + contrat), `repository/invoice_repository_test.go` | [repositorytest](../internal/modules/project/repository/repositorytest/README.md) |
| 5 | `service/` | [service](../internal/modules/project/service/README.md) |
| 6 | `dto/invoice_dto.go` | [dto](../internal/modules/project/dto/README.md) |
| 7 | `controller/` | [controller](../internal/modules/project/controller/README.md) |
| 8 | `module.go` (point d'entrée du module) | [modules](../internal/modules/README.md) |
| 9 | `internal/app/modules.go`, `internal/app/router.go` | [app](../internal/app/README.md) |
| 10 | `api/openapi.yaml` | `TestRoutesMatchOpenAPI` |
| 11 | les `*_test.go`, puis `make check` | ci-dessous |

Après chaque étape, `make test` doit passer, avec deux nuances :

- le SQL de l'étape 3 ne s'exécute qu'avec `make test-integration` (tag `integration`) ;
- les étapes 9 et 10 vont ensemble : dès qu'une route est montée sans être documentée dans
  `api/openapi.yaml` (ou l'inverse), `TestRoutesMatchOpenAPI` échoue.

Si l'échec vient de `internal/archtest`, c'est qu'un import viole les règles de dépendances (par
exemple un service qui importe le `model` d'un autre module) : corrigez la conception, pas le test. Le
message indique le paquet, l'import et la règle enfreinte.

## 1. Créer le module

```
internal/modules/invoice/
  module.go          point d'entrée : câblage, routes, migrations (étape 8)
  model/             entités, invariants, erreurs, ports
  migrations/        SQL goose du schéma PostgreSQL « invoice »
  repository/        SQL ; repositorytest/ pour le fake et le contrat
  service/           cas d'usage
  dto/               contrat JSON
  controller/        handlers HTTP
  contract/          (facultatif) ce que les autres modules peuvent utiliser
```

Un module n'a que les couches dont il a besoin : le module `audit` n'a ni `service/`, ni `controller/`,
ni `contract/`. Un dossier qui n'est pas une couche connue fait échouer `internal/archtest`.

Les paquets d'un module ne sont partagés qu'à l'intérieur du module. Un module qui gère plusieurs
entités préfixe néanmoins ses identifiants par l'entité (`ErrInvoiceNotFound`, `InvoiceRepository`,
`invoiceRow`, `mapInvoiceErr`), comme le module project : un fichier copié se renomme en entier, sans
conflit de noms.

## 2. Modèle : `model/invoice.go`

Ce fichier contient l'entité, ses invariants, ses erreurs et l'interface de persistance. Dans
`internal/`, il n'importe que `utils/apperr` et les paquets `contract` (le sien et ceux des autres
modules) ; jamais `net/http`, SQL, pgx, go-redis ni chi.

```go
// Invoice errors. Codes are public and stable: never rename them.
var (
	ErrInvoiceNotFound = apperr.NotFound("invoice.not_found", "invoice not found")
	ErrInvoiceInvalid  = apperr.Invalid("invoice.invalid", "invoice is invalid")
)

// Invoice belongs to a project of the project module, referenced by its ID
// only: the module never reads the project module's tables.
type Invoice struct {
	ID          uuid.UUID
	OwnerID     string
	ProjectID   uuid.UUID
	AmountCents int64
	CreatedAt   time.Time
}

// NewInvoice builds a valid Invoice.
func NewInvoice(id uuid.UUID, ownerID string, projectID uuid.UUID, amountCents int64, now time.Time) (Invoice, error) {
	var fields []apperr.FieldError
	if ownerID == "" {
		fields = append(fields, apperr.FieldError{Field: "owner_id", Rule: "required", Message: "is required"})
	}
	if amountCents <= 0 {
		fields = append(fields, apperr.FieldError{Field: "amount_cents", Rule: "gt", Message: "must be positive"})
	}
	if len(fields) > 0 {
		return Invoice{}, ErrInvoiceInvalid.WithFields(fields...)
	}
	return Invoice{ID: id, OwnerID: ownerID, ProjectID: projectID, AmountCents: amountCents, CreatedAt: now}, nil
}

// InvoiceRepository is the persistence port, implemented by
// repository.InvoiceRepository. Reads are scoped by owner.
type InvoiceRepository interface {
	Create(ctx context.Context, inv Invoice) error
	// Get returns ErrInvoiceNotFound if the invoice does not exist for this owner.
	Get(ctx context.Context, ownerID string, id uuid.UUID) (Invoice, error)
	// DeleteByProject deletes the invoices of a project and returns how many.
	DeleteByProject(ctx context.Context, projectID uuid.UUID) (int64, error)
}
```

- Le projet n'est connu que par son identifiant. Le module ne lit jamais les tables du module project.
- Les codes d'erreur suivent la forme `<entité>.<raison>` et ne changent jamais : les clients s'en
  servent.
- Les invariants vivent dans le constructeur, pas seulement dans les tags `validate` du DTO : un cron
  ou un autre cas d'usage qui crée une facture est protégé de la même façon.
- La ressource d'un autre utilisateur renvoie `ErrInvoiceNotFound` (404), jamais « interdit ».

## 3. Persistance : migration et `repository/invoice_repository.go`

Le module possède son schéma PostgreSQL, `invoice`, et ses migrations, versionnées indépendamment de
celles des autres modules (table `invoice.goose_db_version`). Créez le paquet `migrations` en copiant
`internal/modules/project/migrations/embed.go` (remplacez `project` par `invoice`), puis :

```bash
make migration module=invoice name=invoices   # crée internal/modules/invoice/migrations/0000N_invoices.sql
```

`make migration` refuse un module qui n'est pas encore déclaré dans `app.Migrations()` (étape 9) :
pour la toute première migration, créez le fichier `00001_invoices.sql` à la main, ou faites
d'abord l'étape 9.

```sql
-- +goose Up
CREATE TABLE invoice.invoices (
    id           uuid        PRIMARY KEY,
    owner_id     text        NOT NULL,
    project_id   uuid        NOT NULL, -- project module's ID: no foreign key across schemas
    amount_cents bigint      NOT NULL CHECK (amount_cents > 0),
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Serves the listing order: newest first, id as tie-breaker.
CREATE INDEX invoices_owner_created_idx ON invoice.invoices (owner_id, created_at DESC, id DESC);
-- Serves DeleteByProject, run when the project module deletes a project.
CREATE INDEX invoices_project_idx ON invoice.invoices (project_id);

-- +goose Down
DROP TABLE invoice.invoices;
```

- Toutes les tables vivent dans le schéma du module et sont nommées avec lui (`invoice.invoices`). Le
  migrateur crée le schéma avant la première migration.
- **Pas de clé étrangère vers le schéma d'un autre module** : la cohérence entre modules passe par le
  contrat et les événements (étape 5). Une clé étrangère lierait les migrations des deux modules et
  empêcherait d'en extraire un.
- Écrivez `Up` **et** `Down`. Ne modifiez jamais une migration déjà appliquée quelque part : ajoutez-en
  une nouvelle.

Le repository implémente `model.InvoiceRepository`. Il n'importe que le `model` et le `contract` de son
module, `kernel`, `infrastructure/database`, `utils/*` et pgx, jamais `net/http` ni chi.

```go
// InvoiceRepository implements model.InvoiceRepository on PostgreSQL.
type InvoiceRepository struct {
	db *database.DB
}

// NewInvoiceRepository returns a Postgres-backed invoice repository.
func NewInvoiceRepository(db *database.DB) *InvoiceRepository { return &InvoiceRepository{db: db} }

var _ model.InvoiceRepository = (*InvoiceRepository)(nil)

const invoiceColumns = `id, owner_id, project_id, amount_cents, created_at`

type invoiceRow struct {
	ID          uuid.UUID `db:"id"`
	OwnerID     string    `db:"owner_id"`
	ProjectID   uuid.UUID `db:"project_id"`
	AmountCents int64     `db:"amount_cents"`
	CreatedAt   time.Time `db:"created_at"`
}

func (r *InvoiceRepository) Create(ctx context.Context, inv model.Invoice) error {
	_, err := r.db.Q(ctx).Exec(ctx, `INSERT INTO invoice.invoices (`+invoiceColumns+`) VALUES ($1, $2, $3, $4, $5)`,
		inv.ID, inv.OwnerID, inv.ProjectID, inv.AmountCents, inv.CreatedAt)
	return mapInvoiceErr(err, "insert invoice")
}

func (r *InvoiceRepository) Get(ctx context.Context, ownerID string, id uuid.UUID) (model.Invoice, error) {
	rows, _ := r.db.Q(ctx).Query(ctx, `SELECT `+invoiceColumns+` FROM invoice.invoices WHERE id = $1 AND owner_id = $2`, id, ownerID)
	got, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[invoiceRow])
	if err != nil {
		return model.Invoice{}, mapInvoiceErr(err, "get invoice")
	}
	return model.Invoice{ID: got.ID, OwnerID: got.OwnerID, ProjectID: got.ProjectID, AmountCents: got.AmountCents, CreatedAt: got.CreatedAt.UTC()}, nil
}

func (r *InvoiceRepository) DeleteByProject(ctx context.Context, projectID uuid.UUID) (int64, error) {
	tag, err := r.db.Q(ctx).Exec(ctx, `DELETE FROM invoice.invoices WHERE project_id = $1`, projectID)
	if err != nil {
		return 0, mapInvoiceErr(err, "delete project invoices")
	}
	return tag.RowsAffected(), nil
}

func mapInvoiceErr(err error, op string) error {
	switch {
	case err == nil:
		return nil
	case database.IsNoRows(err):
		return model.ErrInvoiceNotFound
	}
	return fmt.Errorf("%s: %w", op, err)
}
```

- Utilisez toujours `r.db.Q(ctx)` : la requête rejoint alors la transaction ouverte par le service,
  ou par le module qui a publié l'événement.
- Chaque lecture filtre sur `owner_id`.
- Traduisez les erreurs du driver en erreurs du modèle : `database.IsNoRows`, ou
  `database.UniqueViolation(err)` comparé au nom de la contrainte. Toute autre erreur est enveloppée
  et deviendra un 500.

## 4. Fake et contrat : `repository/repositorytest/`

Le contrat décrit le comportement attendu de **toute** implémentation. Il est exécuté contre le fake
en mémoire et contre PostgreSQL, si bien que le fake utilisé par les tests unitaires ne peut pas
diverger de la base réelle.

Le fake, dans `memory.go`, se calque sur celui du module project : un `sync.Mutex`, un champ `Err`
pour injecter une panne, et la même sémantique que PostgreSQL.

```go
// InvoiceRepository is a goroutine-safe fake model.InvoiceRepository.
type InvoiceRepository struct {
	mu       sync.Mutex
	invoices map[uuid.UUID]model.Invoice

	// Err, when set, is returned by every method (failure injection).
	Err error
}

// NewInvoiceRepository returns an empty repository.
func NewInvoiceRepository() *InvoiceRepository {
	return &InvoiceRepository{invoices: make(map[uuid.UUID]model.Invoice)}
}

var _ model.InvoiceRepository = (*InvoiceRepository)(nil)

func (r *InvoiceRepository) Create(_ context.Context, inv model.Invoice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	r.invoices[inv.ID] = inv
	return nil
}

func (r *InvoiceRepository) Get(_ context.Context, ownerID string, id uuid.UUID) (model.Invoice, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return model.Invoice{}, r.Err
	}
	inv, ok := r.invoices[id]
	if !ok || inv.OwnerID != ownerID {
		return model.Invoice{}, model.ErrInvoiceNotFound
	}
	return inv, nil
}

func (r *InvoiceRepository) DeleteByProject(_ context.Context, projectID uuid.UUID) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return 0, r.Err
	}
	var n int64
	for id, inv := range r.invoices {
		if inv.ProjectID == projectID {
			delete(r.invoices, id)
			n++
		}
	}
	return n, nil
}
```

Le contrat, dans `contract.go` :

```go
// InvoiceRepositoryContract runs the behaviour every model.InvoiceRepository
// must have, against the fake and against PostgreSQL.
func InvoiceRepositoryContract(t *testing.T, newRepo func(t *testing.T) model.InvoiceRepository) {
	ctx := context.Background()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	project := uuid.NewV7()

	t.Run("create and get, scoped by owner", func(t *testing.T) {
		repo := newRepo(t)
		inv, err := model.NewInvoice(uuid.NewV7(), "alice", project, 1200, t0)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Create(ctx, inv); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.Get(ctx, "alice", inv.ID); err != nil || got != inv {
			t.Fatalf("got %+v, %v; want %+v", got, err, inv)
		}
		if _, err := repo.Get(ctx, "bob", inv.ID); !errors.Is(err, model.ErrInvoiceNotFound) {
			t.Fatalf("want ErrInvoiceNotFound, got %v", err)
		}
	})

	t.Run("delete by project", func(t *testing.T) {
		repo := newRepo(t)
		kept, _ := model.NewInvoice(uuid.NewV7(), "alice", uuid.NewV7(), 100, t0)
		_ = repo.Create(ctx, kept)
		for range 2 {
			inv, _ := model.NewInvoice(uuid.NewV7(), "alice", project, 100, t0)
			_ = repo.Create(ctx, inv)
		}
		if n, err := repo.DeleteByProject(ctx, project); err != nil || n != 2 {
			t.Fatalf("deleted %d, %v; want 2", n, err)
		}
		if _, err := repo.Get(ctx, "alice", kept.ID); err != nil {
			t.Fatalf("another project's invoice was deleted: %v", err)
		}
	})
}
```

Les tests sont en paquet externe (`<couche>_test`), comme partout dans le dépôt. Le contrat sur le
fake, dans `repositorytest/memory_test.go` :

```go
func TestMemoryInvoiceRepositoryContract(t *testing.T) {
	repositorytest.InvoiceRepositoryContract(t, func(*testing.T) model.InvoiceRepository {
		return repositorytest.NewInvoiceRepository()
	})
}
```

Puis sur PostgreSQL, dans `repository/invoice_repository_test.go`. Son `TestMain` ne migre **que**
le schéma du module : le test prouve ainsi que le module ne dépend des tables d'aucun autre.

```go
//go:build integration

package repository_test

import (
	"os"
	"testing"

	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database/dbtest"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/model"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/repository"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/repository/repositorytest"
)

// TestMain migrates the invoice module's schema only: the tests prove the
// module does not depend on another module's tables.
func TestMain(m *testing.M) { os.Exit(dbtest.Main(m, invoice.Migrations())) }

func TestInvoiceRepositoryContract(t *testing.T) {
	repositorytest.InvoiceRepositoryContract(t, func(t *testing.T) model.InvoiceRepository {
		return repository.NewInvoiceRepository(dbtest.New(t))
	})
}
```

## 5. Service : `service/`

Copiez `service.go` et `service_test.go` du module project : ils portent les options communes
(`Option`, `WithClock`, `WithIDGenerator`) et l'horloge de test `steppingClock`.

Le service contient les cas d'usage. Il n'importe que le `model` et le `contract` de son module, les
`contract` des autres modules, `kernel` et `utils/*` (sauf `utils/httpx`) : jamais `net/http`, SQL,
pgx, go-redis ni chi. Ses dépendances sont des interfaces passées au constructeur :

- les ports de son modèle (`model.InvoiceRepository`) ;
- les ports du noyau partagé : `kernel.Transactor`, `kernel.AuditRecorder` et, s'il publie des
  événements, `kernel.Publisher` ;
- les ports publics des autres modules, ici `projectcontract.Projects`.

```go
// InvoiceService implements the invoice use cases.
type InvoiceService struct {
	repo     model.InvoiceRepository
	projects projectcontract.Projects // the project module's public read port
	tx       kernel.Transactor
	audit    kernel.AuditRecorder
	options
}

// NewInvoiceService wires the invoice use cases.
func NewInvoiceService(repo model.InvoiceRepository, projects projectcontract.Projects, tx kernel.Transactor, audit kernel.AuditRecorder, opts ...Option) *InvoiceService {
	return &InvoiceService{repo: repo, projects: projects, tx: tx, audit: audit, options: newOptions(opts)}
}

// CreateInvoiceInput carries the fields of a new invoice.
type CreateInvoiceInput struct {
	ProjectID   uuid.UUID
	AmountCents int64
}

// Create adds an invoice to one of ownerID's projects and audits it in the
// same transaction. A project that does not exist for this owner gives
// projectcontract.ErrProjectNotFound (404).
func (s *InvoiceService) Create(ctx context.Context, ownerID string, in CreateInvoiceInput) (model.Invoice, error) {
	inv, err := model.NewInvoice(s.newID(), ownerID, in.ProjectID, in.AmountCents, s.now())
	if err != nil {
		return model.Invoice{}, err
	}
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.projects.Get(ctx, ownerID, in.ProjectID); err != nil {
			return err
		}
		if err := s.repo.Create(ctx, inv); err != nil {
			return err
		}
		return s.audit.Record(ctx, kernel.AuditEvent{Action: "invoice.create", TargetType: "invoice", TargetID: inv.ID.String()})
	})
	if err != nil {
		return model.Invoice{}, fmt.Errorf("create invoice: %w", err)
	}
	return inv, nil
}

// Get returns one of ownerID's invoices.
func (s *InvoiceService) Get(ctx context.Context, ownerID string, id uuid.UUID) (model.Invoice, error) {
	return s.repo.Get(ctx, ownerID, id)
}

// OnProjectDeleted deletes the invoices of a deleted project. internal/app
// subscribes it to the event bus: it runs inside the transaction that
// deletes the project, so both commit or roll back together.
func (s *InvoiceService) OnProjectDeleted(ctx context.Context, e projectcontract.ProjectDeleted) error {
	n, err := s.repo.DeleteByProject(ctx, e.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	return s.audit.Record(ctx, kernel.AuditEvent{
		Action: "invoice.delete_by_project", TargetType: "project", TargetID: e.ID.String(),
		Metadata: map[string]any{"count": n},
	})
}
```

- Une mutation sensible et son `kernel.AuditEvent` s'écrivent dans le même `s.tx.WithinTx`. L'erreur
  de `Record` est renvoyée, jamais ignorée.
- L'appel à `s.projects.Get` passe par le contrat : le module invoice ne sait pas comment le module
  project stocke ses projets. L'erreur `projectcontract.ErrProjectNotFound` remonte telle quelle et
  devient un 404.
- `OnProjectDeleted` est un gestionnaire d'événement : il reçoit le contexte du module qui publie, donc
  sa transaction. S'il échoue, la suppression du projet est annulée. Il doit rester rapide et ne pas
  appeler de système externe (voir [architecture.md](architecture.md#communication-entre-modules)).
- L'heure vient de `s.now()` et les identifiants de `s.newID()`, jamais de `time.Now()` en direct.
- Pour un cache ou un client externe, déclarez l'interface dans le `model` du module avec des types
  simples ou standard, et laissez `app` brancher l'implémentation (voir
  [architecture.md](architecture.md#cache-et-services-externes)).

## 6. DTO : `dto/invoice_dto.go`

Ce fichier définit le contrat JSON public. Il n'importe que le `model` et le `contract` de son module,
et `utils/*`.

```go
// CreateInvoiceRequest is the body of POST /v1/invoices.
type CreateInvoiceRequest struct {
	ProjectID   string `json:"project_id" validate:"required,uuid"`
	AmountCents int64  `json:"amount_cents" validate:"required,gt=0"`
}

// InvoiceResponse is the JSON representation of an invoice.
type InvoiceResponse struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	AmountCents int64     `json:"amount_cents"`
	CreatedAt   time.Time `json:"created_at"`
}

// ToInvoiceResponse maps a model.Invoice to its JSON representation.
func ToInvoiceResponse(inv model.Invoice) InvoiceResponse {
	return InvoiceResponse{ID: inv.ID.String(), ProjectID: inv.ProjectID.String(), AmountCents: inv.AmountCents, CreatedAt: inv.CreatedAt}
}
```

Les tags `validate` ne vérifient que la forme de la requête, le modèle revalide le reste. Ne
sérialisez jamais un type du modèle directement : `OwnerID` n'apparaît pas dans la réponse.

## 7. Contrôleur : `controller/`

Copiez `controller.go` (aide `currentUser`) et `controller_test.go` (aides de test `mount`, `client`,
`decode`) du module project, sans les modifier.

Le contrôleur n'importe que le `service`, le `dto`, le `model` et le `contract` de son module,
`utils/*` et `infrastructure/auth` ; jamais `repository`, `infrastructure/database` ni un autre
module. Il déclare lui-même l'interface dont il a besoin (côté consommateur), et
`*service.InvoiceService` la satisfait.

```go
// InvoiceService is what InvoiceController needs (consumer-side interface);
// *service.InvoiceService implements it.
type InvoiceService interface {
	Create(ctx context.Context, ownerID string, in service.CreateInvoiceInput) (model.Invoice, error)
	Get(ctx context.Context, ownerID string, id uuid.UUID) (model.Invoice, error)
}

// InvoiceController serves /v1/invoices.
type InvoiceController struct {
	svc InvoiceService
}

// NewInvoiceController returns an invoice controller.
func NewInvoiceController(svc InvoiceService) *InvoiceController {
	return &InvoiceController{svc: svc}
}

// Routes returns the controller's router, mounted by internal/app.
func (c *InvoiceController) Routes() chi.Router {
	r := chi.NewRouter()
	r.Post("/", httpx.Handle(c.create))
	r.Get("/{id}", httpx.Handle(c.get))
	return r
}

func (c *InvoiceController) create(w http.ResponseWriter, r *http.Request) error {
	owner, err := currentUser(r)
	if err != nil {
		return err
	}
	req, err := httpx.Bind[dto.CreateInvoiceRequest](r)
	if err != nil {
		return err
	}
	projectID, err := uuid.Parse(req.ProjectID) // already checked by the validate tag
	if err != nil {
		return err
	}
	inv, err := c.svc.Create(r.Context(), owner, service.CreateInvoiceInput{ProjectID: projectID, AmountCents: req.AmountCents})
	if err != nil {
		return err
	}
	w.Header().Set("Location", r.URL.Path+"/"+inv.ID.String())
	return httpx.JSON(w, http.StatusCreated, dto.ToInvoiceResponse(inv))
}

func (c *InvoiceController) get(w http.ResponseWriter, r *http.Request) error {
	owner, err := currentUser(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return model.ErrInvoiceNotFound
	}
	inv, err := c.svc.Get(r.Context(), owner, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, dto.ToInvoiceResponse(inv))
}
```

Les handlers **renvoient** leurs erreurs : jamais de `panic`, ni de réponse d'erreur écrite à la main.

## 8. Point d'entrée : `module.go`

Le paquet racine du module (`package invoice`) assemble ses couches et expose au reste de
l'application ce dont elle a besoin : ses routes, ses migrations, ses gestionnaires d'événements et,
s'il en a, ses ports publics. Seuls `internal/app` et les `cmd/*` l'importent.

```go
// Package invoice is the entry point of the invoice module. Only internal/app
// and cmd/* import it.
package invoice

import (
	"context"

	"github.com/go-chi/chi/v5"

	"github.com/JustinSornay/go_skeleton/internal/infrastructure/database"
	"github.com/JustinSornay/go_skeleton/internal/kernel"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/controller"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/migrations"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/repository"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/service"
	projectcontract "github.com/JustinSornay/go_skeleton/internal/modules/project/contract"
)

// Schema is the PostgreSQL schema the module owns.
const Schema = "invoice"

// Deps are what the module needs from the rest of the application.
type Deps struct {
	DB       *database.DB
	Audit    kernel.AuditRecorder
	Projects projectcontract.Projects // the project module's read port
}

// Module is the wired invoice module.
type Module struct {
	svc *service.InvoiceService
}

// New wires the module.
func New(d Deps) *Module {
	repo := repository.NewInvoiceRepository(d.DB)
	return &Module{svc: service.NewInvoiceService(repo, d.Projects, d.DB, d.Audit)}
}

// Routes returns the module's HTTP routes, mounted by internal/app.
func (m *Module) Routes() chi.Router { return controller.NewInvoiceController(m.svc).Routes() }

// OnProjectDeleted reacts to the project module's event; internal/app
// subscribes it to the bus.
func (m *Module) OnProjectDeleted(ctx context.Context, e projectcontract.ProjectDeleted) error {
	return m.svc.OnProjectDeleted(ctx, e)
}

// Migrations returns the module's migrations, run in its own schema.
func Migrations() database.MigrationSet {
	return database.MigrationSet{Schema: Schema, FS: migrations.FS}
}
```

`Deps` liste ce que le module reçoit de l'extérieur : l'infrastructure, les ports du noyau et les
ports des autres modules, jamais un autre module entier.

## 9. Câblage : `internal/app/modules.go` et `router.go`

`internal/app/modules.go` est le seul endroit où les modules se rencontrent. Déclarez les migrations
du module, construisez-le après les modules dont il dépend, puis abonnez ses gestionnaires
d'événements :

```go
func Migrations() []database.MigrationSet {
	return []database.MigrationSet{
		audit.Migrations(),
		project.Migrations(),
		invoice.Migrations(),
	}
}

type modules struct {
	project *project.Module
	invoice *invoice.Module
}

func newModules(d Deps) modules {
	bus := kernel.NewBus()
	auditMod := audit.New(d.DB)
	projects := project.New(project.Deps{DB: d.DB, Audit: auditMod.Recorder(), Events: bus})
	invoices := invoice.New(invoice.Deps{DB: d.DB, Audit: auditMod.Recorder(), Projects: projects.API()})
	kernel.Subscribe(bus, invoices.OnProjectDeleted)
	return modules{project: projects, invoice: invoices}
}
```

Puis, dans `NewRouter` (`router.go`), montez ses routes dans le groupe qui porte la bonne politique
d'accès :

```go
// inside the /v1 group protected by mw.RequireAuth:
r.Mount("/invoices", mods.invoice.Routes())
// or, restricted to a role:
r.With(mw.RequireRole("billing")).Mount("/invoices", mods.invoice.Routes())
```

La politique d'accès reste visible dans `router.go`, au même endroit pour toute l'API. Faites l'étape
10 dans le même changement : tant que les routes montées ne sont pas documentées, `make test` échoue
sur `TestRoutesMatchOpenAPI`.

Deux modules ne peuvent pas dépendre l'un de l'autre au moment de la construction : si le module A lit
le port de B, B ne lit pas celui de A. Pour qu'un module réagisse à l'autre dans le sens inverse,
utilisez un événement.

## 10. Contrat d'API : `api/openapi.yaml`

Documentez chaque nouvelle route, ses schémas et ses réponses d'erreur, en réutilisant
`#/components/responses/*`. `TestRoutesMatchOpenAPI` échoue tant que les routes et la documentation ne
correspondent pas. Ce test ne contrôle pas les schémas : à vous de les tenir à jour.

Le fichier existe déjà : **ne dupliquez pas** les clés `tags:`, `paths:` et `components:` (le YAML
deviendrait invalide). Ajoutez :

- `- name: Invoices` à la liste `tags:` en tête du fichier ;
- les deux chemins ci-dessous sous le `paths:` existant ;
- les schémas sous le `components.schemas:` existant.

```yaml
# under the existing `tags:`
  - name: Invoices

# under the existing `paths:`
  /v1/invoices:
    post:
      tags: [Invoices]
      summary: Create an invoice
      operationId: createInvoice
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateInvoiceRequest" }
      responses:
        "201":
          description: Created.
          headers:
            Location:
              description: URL of the new invoice.
              schema: { type: string }
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Invoice" }
        "400": { $ref: "#/components/responses/BadRequest" }
        "401": { $ref: "#/components/responses/Unauthorized" }
        "404": { $ref: "#/components/responses/NotFound" }
  /v1/invoices/{id}:
    parameters:
      - { name: id, in: path, required: true, schema: { type: string, format: uuid } }
    get:
      tags: [Invoices]
      summary: Get an invoice
      operationId: getInvoice
      responses:
        "200":
          description: The invoice.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Invoice" }
        "401": { $ref: "#/components/responses/Unauthorized" }
        "404": { $ref: "#/components/responses/NotFound" }

# under the existing `components:` → `schemas:`
    Invoice:
      type: object
      required: [id, project_id, amount_cents, created_at]
      properties:
        id: { type: string, format: uuid }
        project_id: { type: string, format: uuid }
        amount_cents: { type: integer, format: int64, minimum: 1 }
        created_at: { type: string, format: date-time }
    CreateInvoiceRequest:
      type: object
      required: [project_id, amount_cents]
      additionalProperties: false
      properties:
        project_id: { type: string, format: uuid }
        amount_cents: { type: integer, format: int64, minimum: 1 }
```

## 11. Tests

Les tests sont en paquet externe (`package service_test`, `package controller_test`…) et réutilisent
les aides copiées aux étapes 5 et 7.

| Quoi | Fichier | Avec |
|---|---|---|
| Cas d'usage | `service/invoice_service_test.go` | fakes : `repositorytest.NewInvoiceRepository()`, `kerneltest.Tx{}`, `&kerneltest.AuditRecorder{}`, `&kerneltest.Publisher{}` ; un faux port écrit à la main pour chaque contrat d'un autre module ; horloge `steppingClock()` |
| HTTP | `controller/invoice_controller_test.go` | vrai service sur les fakes ; `mount`, `client`, `decode` |
| Contrat sur le fake | `repository/repositorytest/memory_test.go` | aucune base |
| Contrat sur PostgreSQL | `repository/invoice_repository_test.go` | tag `integration`, `dbtest.Main(m, invoice.Migrations())`, `dbtest.New(t)` |
| Routes ↔ OpenAPI | `internal/app/router_test.go` (existant) | rien à écrire |
| Bout en bout | `internal/app/app_test.go` | tag `integration`, routeur complet, toutes les migrations |

`service/invoice_service_test.go`. Le port du module project est remplacé par un faux écrit à la
main : le test du module invoice n'a besoin ni du code ni des tables du module project.

```go
package service_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/JustinSornay/go_skeleton/internal/kernel/kerneltest"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/model"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/repository/repositorytest"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/service"
	projectcontract "github.com/JustinSornay/go_skeleton/internal/modules/project/contract"
)

// fakeProjects is a hand-written projectcontract.Projects: alice owns the
// projects listed in owned.
type fakeProjects struct{ owned map[uuid.UUID]bool }

func (f fakeProjects) Get(_ context.Context, ownerID string, id uuid.UUID) (projectcontract.Project, error) {
	if ownerID != "alice" || !f.owned[id] {
		return projectcontract.Project{}, projectcontract.ErrProjectNotFound
	}
	return projectcontract.Project{ID: id, OwnerID: ownerID}, nil
}

func newInvoiceService(repo *repositorytest.InvoiceRepository, rec *kerneltest.AuditRecorder, projects ...uuid.UUID) *service.InvoiceService {
	owned := map[uuid.UUID]bool{}
	for _, id := range projects {
		owned[id] = true
	}
	return service.NewInvoiceService(repo, fakeProjects{owned}, kerneltest.Tx{}, rec, steppingClock())
}

func TestCreateInvoice(t *testing.T) {
	project := uuid.NewV7()
	rec := &kerneltest.AuditRecorder{}
	svc := newInvoiceService(repositorytest.NewInvoiceRepository(), rec, project)
	ctx := context.Background()

	inv, err := svc.Create(ctx, "alice", service.CreateInvoiceInput{ProjectID: project, AmountCents: 1200})
	if err != nil {
		t.Fatal(err)
	}
	if events := rec.Events(); len(events) != 1 || events[0].Action != "invoice.create" || events[0].TargetID != inv.ID.String() {
		t.Fatalf("audit events: %+v", events)
	}
	if _, err := svc.Create(ctx, "alice", service.CreateInvoiceInput{ProjectID: project}); !errors.Is(err, model.ErrInvoiceInvalid) {
		t.Fatalf("want ErrInvoiceInvalid, got %v", err)
	}
	if _, err := svc.Create(ctx, "bob", service.CreateInvoiceInput{ProjectID: project, AmountCents: 1}); !errors.Is(err, projectcontract.ErrProjectNotFound) {
		t.Fatalf("another owner's project: want ErrProjectNotFound, got %v", err)
	}
}

func TestInvoiceOnProjectDeleted(t *testing.T) {
	project := uuid.NewV7()
	svc := newInvoiceService(repositorytest.NewInvoiceRepository(), &kerneltest.AuditRecorder{}, project)
	ctx := context.Background()
	inv, _ := svc.Create(ctx, "alice", service.CreateInvoiceInput{ProjectID: project, AmountCents: 1200})

	if err := svc.OnProjectDeleted(ctx, projectcontract.ProjectDeleted{ID: project, OwnerID: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, "alice", inv.ID); !errors.Is(err, model.ErrInvoiceNotFound) {
		t.Fatalf("invoice of a deleted project still readable: %v", err)
	}
}
```

`controller/invoice_controller_test.go` :

```go
package controller_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/JustinSornay/go_skeleton/internal/kernel/kerneltest"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/controller"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/repository/repositorytest"
	"github.com/JustinSornay/go_skeleton/internal/modules/invoice/service"
	projectcontract "github.com/JustinSornay/go_skeleton/internal/modules/project/contract"
)

// anyProject is a projectcontract.Projects for which every project exists
// and belongs to the caller.
type anyProject struct{}

func (anyProject) Get(_ context.Context, ownerID string, id uuid.UUID) (projectcontract.Project, error) {
	return projectcontract.Project{ID: id, OwnerID: ownerID}, nil
}

func newInvoiceServer(t *testing.T) *httptest.Server {
	t.Helper()
	svc := service.NewInvoiceService(repositorytest.NewInvoiceRepository(), anyProject{}, kerneltest.Tx{}, &kerneltest.AuditRecorder{})
	return mount(t, "/v1/invoices", controller.NewInvoiceController(svc).Routes())
}

type invoiceJSON struct {
	ID          string `json:"id"`
	AmountCents int64  `json:"amount_cents"`
}

func TestInvoiceCRUD(t *testing.T) {
	srv := newInvoiceServer(t)
	alice, bob := client{t, srv.URL, "alice"}, client{t, srv.URL, "bob"}

	resp, body := alice.do(http.MethodPost, "/v1/invoices", `{"project_id":"`+uuid.NewV7().String()+`","amount_cents":1200}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", resp.StatusCode, body)
	}
	created := decode[invoiceJSON](t, body)
	if resp, _ := bob.do(http.MethodGet, "/v1/invoices/"+created.ID, ""); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("another owner must get 404, got %d", resp.StatusCode)
	}
}
```

La réaction à l'événement se vérifie de bout en bout dans `TestEndToEnd` : créer un projet et une
facture, supprimer le projet, puis constater que la facture renvoie 404 et que l'audit contient
`invoice.delete_by_project`.

```bash
go test ./internal/modules/invoice/... 
make test               # unitaires + règles d'architecture + TestRoutesMatchOpenAPI
make test-integration   # + contrat sur PostgreSQL et bout en bout
make check              # avant de pousser : lint + intégration -race + govulncheck
```

## Publier un contrat

Un module n'a de paquet `contract` que si d'autres modules en ont besoin (le module project en a un,
pas le module audit). Il y met, et seulement là :

- les ports de lecture que les autres modules appellent (`contract.Projects`), avec des types à lui
  (`contract.Project`) plutôt que ceux de son modèle, pour que le modèle reste libre d'évoluer ;
- les erreurs que les autres modules doivent reconnaître (`contract.ErrProjectNotFound`, reprise par
  le modèle : `model.ErrProjectNotFound = contract.ErrProjectNotFound`) ;
- les événements qu'il publie (`contract.ProjectDeleted`), avec une méthode `EventName` à récepteur
  valeur.

L'implémentation du port vit dans le `service` du module (`service.ProjectAPI`), qui traduit les types
du modèle en types du contrat ; `module.go` l'expose par `API()`. Un contrat n'importe que `kernel`
et `utils/apperr` : jamais le modèle, ni le contrat d'un autre module. Traitez-le comme une API
publique : ajoutez, ne cassez pas.

Pour publier un événement, le service reçoit un `kernel.Publisher` et appelle `Publish` **dans** sa
transaction, après ses écritures (voir `ProjectService.Delete`).

## Ajouter une entité à un module existant

Une entité qui appartient au même domaine (une ligne de facture, par exemple) va dans le module
existant : un fichier par couche nommé d'après l'entité (`model/invoice_line.go`,
`repository/invoice_line_repository.go`…), une migration de plus dans le schéma du module, et ses
routes exposées par le `module.go` du module. Créez un nouveau module quand le domaine est distinct :
d'autres règles, d'autres données, une équipe ou un rythme de changement différents.

## Lister, modifier, supprimer

Le reste du CRUD suit les fichiers du module project, couche par couche. Voici ce qui n'est pas évident.

**Modèle.** Une modification partielle passe par un patch dont les champs `nil` restent inchangés, et
par `Apply`, qui revalide l'entité. Sortez pour cela les contrôles de `NewInvoice` dans une méthode
`validate()`, comme `Project.validate`.

```go
// InvoicePatch is a partial update: nil fields are left unchanged.
type InvoicePatch struct {
	AmountCents *int64
}

// Empty reports whether the patch changes nothing.
func (pt InvoicePatch) Empty() bool { return pt.AmountCents == nil }

// Apply returns a copy of inv with the patch applied and validated.
func (inv Invoice) Apply(pt InvoicePatch) (Invoice, error) {
	if pt.AmountCents != nil {
		inv.AmountCents = *pt.AmountCents
	}
	return inv, inv.validate()
}

// InvoiceListQuery paginates InvoiceRepository.List.
type InvoiceListQuery struct {
	OwnerID string
	Limit   int
	Offset  int
}

// InvoiceRepository gains:
	// List returns one page of the owner's invoices, newest first, and the
	// total number of the owner's invoices.
	List(ctx context.Context, q InvoiceListQuery) ([]Invoice, int, error)
	// Update persists amount_cents. Returns ErrInvoiceNotFound.
	Update(ctx context.Context, inv Invoice) error
	// Delete returns ErrInvoiceNotFound if nothing was deleted.
	Delete(ctx context.Context, ownerID string, id uuid.UUID) error
```

**Repository.** `List` renvoie la page et le total en une requête, avec `count(*) OVER ()`. Deux pièges,
traités dans `ProjectRepository.List` :

- au-delà de la dernière page, aucune ligne ne porte le total : sans la seconde requête `count(*)`, le
  total renvoyé serait 0 ;
- l'ordre `created_at DESC, id DESC` départage deux factures créées au même instant ; il correspond à
  l'index de la migration, et le fake doit le reproduire.

```go
func (r *InvoiceRepository) List(ctx context.Context, q model.InvoiceListQuery) ([]model.Invoice, int, error) {
	rows, _ := r.db.Q(ctx).Query(ctx, `
		SELECT `+invoiceColumns+`, count(*) OVER () AS total
		FROM invoice.invoices
		WHERE owner_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3`,
		q.OwnerID, q.Limit, q.Offset)
	type listRow struct {
		invoiceRow
		Total int `db:"total"`
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByName[listRow])
	if err != nil {
		return nil, 0, mapInvoiceErr(err, "list invoices")
	}
	if len(got) == 0 {
		if q.Offset == 0 {
			return []model.Invoice{}, 0, nil
		}
		// Past the last page: no row carries the window count, ask directly.
		var total int
		err := r.db.Q(ctx).QueryRow(ctx, `SELECT count(*) FROM invoice.invoices WHERE owner_id = $1`, q.OwnerID).Scan(&total)
		return []model.Invoice{}, total, mapInvoiceErr(err, "count invoices")
	}
	out := make([]model.Invoice, len(got))
	for i, g := range got {
		out[i] = g.toDomain() // the conversion of Get, moved to a method like row.toDomain
	}
	return out, got[0].Total, nil
}
```

`Update` et `Delete` filtrent sur `id` **et** `owner_id`, et traduisent « 0 ligne touchée »
(`tag.RowsAffected() == 0`) en `model.ErrInvoiceNotFound` : voir `ProjectRepository.Update` et
`Delete`.

**Fake et contrat.** Le `List` du fake trie comme le SQL :

```go
slices.SortFunc(all, func(a, b model.Invoice) int {
	if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
		return c
	}
	return cmp.Compare(b.ID.String(), a.ID.String()) // id DESC, as in SQL
})
```

Ajoutez au contrat un sous-test par comportement, sur le modèle des sous-tests `update`, `delete` et
`list filters, orders and paginates` de `ProjectRepositoryContract`. Pour la liste, vérifiez au moins
l'ordre et le total au-delà de la dernière page :

```go
t.Run("list pages newest first and counts past the last page", func(t *testing.T) {
	repo := newRepo(t)
	for i := range 3 {
		inv, _ := model.NewInvoice(uuid.NewV7(), "alice", project, 100, t0.Add(time.Duration(i)*time.Hour))
		if err := repo.Create(ctx, inv); err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := repo.List(ctx, model.InvoiceListQuery{OwnerID: "alice", Limit: 2})
	if err != nil || total != 3 || len(page) != 2 || !page[0].CreatedAt.After(page[1].CreatedAt) {
		t.Fatalf("first page: %+v total=%d err=%v", page, total, err)
	}
	page, total, err = repo.List(ctx, model.InvoiceListQuery{OwnerID: "alice", Limit: 2, Offset: 10})
	if err != nil || total != 3 || len(page) != 0 {
		t.Fatalf("past the last page: %+v total=%d err=%v", page, total, err)
	}
})
```

**Service.** `List` délègue au repository. `Update` relit l'entité dans la transaction ; un patch vide
la renvoie sans écrire ni auditer ; sinon `Apply`, `repo.Update` et l'audit `invoice.update`. `Delete`
enchaîne `repo.Delete` et l'audit `invoice.delete`. Voir `ProjectService.Update` et `Delete`.

```go
// Update applies a partial update and audits it atomically.
func (s *InvoiceService) Update(ctx context.Context, ownerID string, id uuid.UUID, pt model.InvoicePatch) (model.Invoice, error) {
	var updated model.Invoice
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		cur, err := s.repo.Get(ctx, ownerID, id)
		if err != nil {
			return err
		}
		if pt.Empty() {
			updated = cur // nothing to write, nothing to audit
			return nil
		}
		if updated, err = cur.Apply(pt); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, updated); err != nil {
			return err
		}
		return s.audit.Record(ctx, kernel.AuditEvent{Action: "invoice.update", TargetType: "invoice", TargetID: id.String()})
	})
	if err != nil {
		return model.Invoice{}, fmt.Errorf("update invoice: %w", err)
	}
	return updated, nil
}
```

**DTO.** Le corps de `PATCH` utilise des pointeurs (absent = inchangé) ; la query string de la liste
embarque `httpx.PageQuery` (`limit`, `offset`).

```go
// UpdateInvoiceRequest is a partial update: absent fields are left unchanged.
type UpdateInvoiceRequest struct {
	AmountCents *int64 `json:"amount_cents" validate:"omitnil,gt=0"`
}

// ListInvoicesRequest is the query string of GET /v1/invoices.
type ListInvoicesRequest struct {
	httpx.PageQuery
}
```

**Contrôleur.** Ajoutez `List`, `Update` et `Delete` à l'interface `InvoiceService`, puis les routes
`r.Get("/", …list)`, `r.Patch("/{id}", …update)` et `r.Delete("/{id}", …delete)`. `update` et
`delete` suivent `ProjectController.update` et `delete` (`httpx.NoContent(w)` pour un 204). La liste :

```go
func (c *InvoiceController) list(w http.ResponseWriter, r *http.Request) error {
	owner, err := currentUser(r)
	if err != nil {
		return err
	}
	var req dto.ListInvoicesRequest
	if err := httpx.BindQuery(r, &req); err != nil {
		return err
	}
	page := req.Normalize() // limit 20 by default, 100 at most
	items, total, err := c.svc.List(r.Context(), model.InvoiceListQuery{OwnerID: owner, Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		return err
	}
	out := httpx.List[dto.InvoiceResponse]{
		Data: make([]dto.InvoiceResponse, len(items)),
		Page: httpx.Page{Limit: page.Limit, Offset: page.Offset, Total: total},
	}
	for i, inv := range items {
		out.Data[i] = dto.ToInvoiceResponse(inv)
	}
	return httpx.JSON(w, http.StatusOK, out)
}
```

**OpenAPI.** Sur le modèle de `listProjects`, `updateProject` et `deleteProject` :

```yaml
# under the existing /v1/invoices path
    get:
      tags: [Invoices]
      summary: List my invoices
      operationId: listInvoices
      parameters:
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Offset"
      responses:
        "200":
          description: One page of invoices, newest first.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/InvoiceList" }
        "400": { $ref: "#/components/responses/BadRequest" }
        "401": { $ref: "#/components/responses/Unauthorized" }

# under the existing /v1/invoices/{id} path
    patch:
      tags: [Invoices]
      summary: Update an invoice
      operationId: updateInvoice
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/UpdateInvoiceRequest" }
      responses:
        "200":
          description: The updated invoice.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Invoice" }
        "400": { $ref: "#/components/responses/BadRequest" }
        "401": { $ref: "#/components/responses/Unauthorized" }
        "404": { $ref: "#/components/responses/NotFound" }
    delete:
      tags: [Invoices]
      summary: Delete an invoice
      operationId: deleteInvoice
      responses:
        "204": { description: Deleted. }
        "401": { $ref: "#/components/responses/Unauthorized" }
        "404": { $ref: "#/components/responses/NotFound" }

# under the existing `components:` → `schemas:`
    InvoiceList:
      type: object
      required: [data, page]
      properties:
        data:
          type: array
          items: { $ref: "#/components/schemas/Invoice" }
        page: { $ref: "#/components/schemas/Page" }
    UpdateInvoiceRequest:
      type: object
      additionalProperties: false
      properties:
        amount_cents: { type: integer, format: int64, minimum: 1 }
```

## Tâches planifiées

Une tâche planifiée est un binaire `cmd/<job>` construit sur le modèle de `cmd/retention` :

- `main()` minimal et `run()` testable ;
- `--dry-run`, traitement par lots et délai global ;
- un acteur `actor.Cron("<job>")` dans le contexte, pour la traçabilité.

C'est la racine de composition de son binaire, au même titre que `app/` pour l'API (`internal/archtest`
le permet). Elle ne lit que la configuration dont elle a besoin (`config.LoadDatabase`), ouvre la base,
puis construit elle-même le module qu'elle utilise, par son paquet racine, au lieu de démarrer toute
l'application. Comme `app/`, elle n'importe d'un module que son paquet racine et son contrat. Le SQL
reste dans le module : `cmd/retention` appelle `audit.Module.CountOlderThan` et `DeleteOlderThan`, et
ne garde que la boucle par lots.
