# `modules/` — les modules métier

Le code métier est découpé en **modules** : un dossier par domaine, qui contient tout ce qui le
concerne, du SQL au HTTP. L'application reste un seul binaire et une seule base PostgreSQL (un
**monolithe modulaire**), mais chaque module a des frontières vérifiées par `internal/archtest` :

- il ne voit des autres modules que leur paquet `contract` ;
- il possède son schéma PostgreSQL et ses migrations, et ne lit jamais les tables d'un autre module ;
- il réagit aux autres modules par des événements publiés sur le bus interne (`kernel.Bus`).

Supprimer un module, ou l'extraire un jour en service séparé, revient donc à déplacer un dossier et
à remplacer quelques lignes de câblage dans `internal/app/modules.go`.

| Module | Rôle | Particularité |
|---|---|---|
| [`project/`](project/) | Exemple complet (`/v1/projects`) : toutes les couches, un contrat, un événement | À copier pour un nouveau module, à supprimer quand il ne sert plus |
| [`audit/`](audit/) | Journal des actions sensibles, schéma `audit` | Pas de HTTP ni de contrat : les autres modules l'utilisent par `kernel.AuditRecorder`, `cmd/retention` le purge |

## Anatomie d'un module

```
internal/modules/<module>/
  module.go       point d'entrée : New(Deps), Routes(), API(), gestionnaires d'événements, Migrations()
  contract/       API publique pour les autres modules : ports, erreurs, événements (facultatif)
  model/          entités, invariants, erreurs, ports du module
  service/        cas d'usage
  repository/     SQL PostgreSQL ; repositorytest/ : fakes et contrats (kit de test)
  dto/            contrat JSON des requêtes et réponses
  controller/     handlers HTTP et Routes()
  migrations/     SQL goose du schéma du module (embarqué)
```

Un module n'a que les couches dont il a besoin. Les README des couches du module project décrivent
leurs conventions : [`model`](project/model/README.md), [`service`](project/service/README.md),
[`repository`](project/repository/README.md),
[`repositorytest`](project/repository/repositorytest/README.md), [`dto`](project/dto/README.md),
[`controller`](project/controller/README.md). Elles valent pour tous les modules.

## Règles

Une flèche se lit « importe ». À l'intérieur d'un module, les couches gardent les règles de la clean
architecture : le modèle au centre, sans HTTP ni SQL.

```
  module.go (racine) ─────────► toutes les couches du module, kernel/, infrastructure/*
                                     │
  controller/ ──► service/ ──► model/ ──► contract/ (le sien)
       │             │           ▲
       └──► dto/ ────┼───────────┘
                     ├──► kernel/  (Transactor, AuditRecorder, Publisher)
                     └──► contract/ des autres modules

  repository/ ──► model/, kernel/, infrastructure/database
```

| Paquet du module | Peut importer dans `internal/` | Interdit en plus |
|---|---|---|
| racine (`module.go`) | tout son module, `kernel/`, `infrastructure/*`, `utils/*`, les `contract/` des autres modules | — |
| `contract/` | `kernel/`, `utils/apperr` | `net/http`, `database/sql`, pgx, go-redis, chi |
| `model/` | son `contract/`, les `contract/` des autres modules, `utils/apperr` | `net/http`, `database/sql`, pgx, go-redis, chi |
| `service/` | son `model/` et son `contract/`, les `contract/` des autres modules, `kernel/`, `utils/*` sauf `utils/httpx` | `net/http`, `database/sql`, pgx, go-redis, chi |
| `dto/` | son `model/` et son `contract/`, `utils/*` | — |
| `repository/` (et `repositorytest/`) | son `model/` et son `contract/`, `kernel/`, `infrastructure/database`, `utils/*` | `net/http`, chi |
| `controller/` | son `service/`, `dto/`, `model/` et `contract/`, `utils/*`, `infrastructure/auth` | — |
| `migrations/` | rien | — |

Entre modules :

- un paquet d'un module n'importe d'un autre module que son `contract/`, et seuls la racine,
  `model/` et `service/` le peuvent ;
- hors des modules, seuls `internal/app` et les `cmd/*` importent un module, et seulement sa racine
  ou son `contract/` ;
- aucune requête SQL ne nomme le schéma d'un autre module, et aucune clé étrangère ne traverse deux
  schémas (règle de revue : le test d'architecture ne lit pas le SQL ; les tests d'intégration d'un
  module, qui ne migrent que son schéma, la font respecter en pratique).

## Communiquer avec un autre module

| Besoin | Moyen | Exemple |
|---|---|---|
| Lire une donnée d'un autre module | Un port déclaré dans son `contract/`, passé par `internal/app` dans les `Deps` du module qui lit | `contract.Projects`, exposé par `project.Module.API()` |
| Réagir à un changement d'un autre module | Un événement de son `contract/`, auquel `internal/app` abonne un gestionnaire | `contract.ProjectDeleted` → `kernel.Subscribe(bus, invoices.OnProjectDeleted)` |
| Reconnaître une erreur d'un autre module | Une sentinelle de son `contract/` | `contract.ErrProjectNotFound` |

Le bus (`kernel.Bus`) est **synchrone** : le gestionnaire s'exécute dans le contexte du module qui
publie, donc dans sa transaction. Une erreur du gestionnaire annule toute l'opération. Un traitement
lent, ou qui appelle un système externe, demande une table outbox (voir
[docs/architecture.md](../../docs/architecture.md#communication-entre-modules)).

## Ajouter un module

Pas-à-pas complet, avec le code de chaque fichier :
[docs/adding-a-module.md](../../docs/adding-a-module.md). En bref : copier `project/`, renommer, créer
le schéma et ses migrations, écrire `module.go`, puis déclarer le module dans
`internal/app/modules.go` (migrations, construction, abonnements) et monter ses routes dans
`internal/app/router.go`.

## Tester

```bash
go test ./internal/modules/...               # unitaires, sans base
go test ./internal/archtest/                 # frontières entre modules et couches
make test-integration                        # + contrats sur PostgreSQL, un schéma par module
```

Les tests d'intégration d'un module ne migrent que son schéma
(`dbtest.Main(m, project.Migrations())`) : ils échouent si le module lit les tables d'un autre.
