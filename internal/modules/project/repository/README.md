# `repository/` — persistance PostgreSQL

Les implémentations PostgreSQL des interfaces déclarées dans le [`model/`](../model/) du module : SQL
écrit à la main sur pgx, sans ORM, pour qu'il reste visible et relu. C'est ici que les erreurs du
driver deviennent des erreurs métier. Le module possède son schéma PostgreSQL (`project`), créé par
ses [`migrations/`](../migrations/) : le SQL ne touche que ce schéma.

## Ce qui va ici

- Un repository par interface : `ProjectRepository` (implémente `model.ProjectRepository`, table
  `project.projects`). Le module audit suit le même modèle : `AuditRepository` implémente
  `kernel.AuditRecorder` sur `audit.audit_log`.
- La structure de ligne avec ses tags `db` (`row`), sa conversion vers le modèle (`toDomain`) et la
  traduction des erreurs (`mapErr`).
- Les tests d'intégration (`//go:build integration`), qui tournent sur une vraie base.
- [`repositorytest/`](repositorytest/) : le kit de test (fakes en mémoire et contrats).

## Ce qui n'y va pas

- Les règles métier → `model/` ; les transactions → le service les ouvre avec `kernel.Transactor`, le
  repository se contente de `r.db.Q(ctx)`.
- HTTP, cache, appels externes : seul `infrastructure/database` est autorisé ici.
- Les tables d'un autre module : ni requête, ni jointure, ni clé étrangère vers un autre schéma. La
  donnée d'un autre module se lit par son `contract/`, depuis le service.

## Dépendances

Le `model/` et le `contract/` de son module, `kernel/`, `infrastructure/database`, `utils/*` (et pgx).
Jamais `net/http` ni chi (vérifié par `internal/archtest`). Seule la racine du module (`module.go`)
l'importe en production ; les services ne voient que les interfaces.

## Conventions

- Fichier `<entité>_repository.go`, type `<Entité>Repository`, constructeur
  `New<Entité>Repository(db *database.DB)`, et l'assertion `var _ model.<Port> = (*<Entité>Repository)(nil)`.
- Le paquet est partagé par les entités du module : `row`, `columns`, `mapErr`, `uniqueOwnerName`
  appartiennent à l'entité project. Préfixez ceux d'une nouvelle entité (`invoiceRow`, `invoiceColumns`, `mapInvoiceErr`) ;
  `escapeLike` est générique et réutilisable.
- Toujours `r.db.Q(ctx)` : la requête rejoint la transaction ouverte par `db.WithinTx`, s'il y en a une.
- Les tables sont nommées avec le schéma du module (`project.projects`).
- Chaque requête filtre sur `owner_id` ; « 0 ligne touchée » ou `database.IsNoRows(err)` →
  `model.Err<Entité>NotFound`.
- Contraintes → erreurs métier par leur nom : `database.UniqueViolation(err)` (aussi
  `ForeignKeyViolation`, `CheckViolation`). Le reste est enveloppé (`fmt.Errorf("%s: %w", op, err)`) et
  deviendra un 500.
- Schéma : `make migration module=invoice name=invoices` crée
  `internal/modules/invoice/migrations/0000N_invoices.sql`, avec `-- +goose Up` et `-- +goose Down`.
  Ne jamais modifier une migration déjà appliquée : en ajouter une.

## Exemple

Référence : [`project_repository.go`](project_repository.go) et son test
[`project_repository_test.go`](project_repository_test.go). Pas-à-pas complet, liste, modification et
suppression comprises : [`docs/adding-a-module.md`](../../../../docs/adding-a-module.md). Squelette pour
`invoice` (`repository/invoice_repository.go`) :

```go
// InvoiceRepository implements model.InvoiceRepository on PostgreSQL.
type InvoiceRepository struct {
	db *database.DB
}

// NewInvoiceRepository returns a Postgres-backed invoice repository.
func NewInvoiceRepository(db *database.DB) *InvoiceRepository { return &InvoiceRepository{db: db} }

var _ model.InvoiceRepository = (*InvoiceRepository)(nil)

const invoiceColumns = `id, owner_id, amount_cents, created_at`

type invoiceRow struct {
	ID          uuid.UUID `db:"id"`
	OwnerID     string    `db:"owner_id"`
	AmountCents int64     `db:"amount_cents"`
	CreatedAt   time.Time `db:"created_at"`
}

func (r *InvoiceRepository) Create(ctx context.Context, inv model.Invoice) error {
	_, err := r.db.Q(ctx).Exec(ctx, `INSERT INTO invoice.invoices (`+invoiceColumns+`) VALUES ($1, $2, $3, $4)`,
		inv.ID, inv.OwnerID, inv.AmountCents, inv.CreatedAt)
	return mapInvoiceErr(err, "insert invoice")
}

func (r *InvoiceRepository) Get(ctx context.Context, ownerID string, id uuid.UUID) (model.Invoice, error) {
	rows, _ := r.db.Q(ctx).Query(ctx, `SELECT `+invoiceColumns+` FROM invoice.invoices WHERE id = $1 AND owner_id = $2`, id, ownerID)
	got, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[invoiceRow])
	if err != nil {
		return model.Invoice{}, mapInvoiceErr(err, "get invoice")
	}
	return model.Invoice{ID: got.ID, OwnerID: got.OwnerID, AmountCents: got.AmountCents, CreatedAt: got.CreatedAt.UTC()}, nil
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

Le test d'intégration (`invoice_repository_test.go`) se résume au contrat. Il est en paquet externe
`repository_test`, comme les autres tests du dossier. Son `TestMain` (un seul par paquet) ne migre que
le schéma du module : le test échoue si le repository lit les tables d'un autre module.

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

func TestMain(m *testing.M) { os.Exit(dbtest.Main(m, invoice.Migrations())) }

func TestInvoiceRepositoryContract(t *testing.T) {
	repositorytest.InvoiceRepositoryContract(t, func(t *testing.T) model.InvoiceRepository {
		return repository.NewInvoiceRepository(dbtest.New(t))
	})
}
```

## Tester

Tous les tests du paquet portent le tag `integration` : sans lui, `go test` ne trouve rien à lancer.
Chaque `dbtest.New(t)` fournit une base neuve, migrée avec le schéma du module (Docker via
testcontainers, ou `TEST_DATABASE_URL`).

```bash
go test -tags integration ./internal/modules/project/repository/...
make test-integration
```
