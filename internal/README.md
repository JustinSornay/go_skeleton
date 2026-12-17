# `internal/` — carte du code

Le code est un **monolithe modulaire** : un seul binaire, une seule base PostgreSQL, mais le métier
est découpé en modules aux frontières vérifiées. Sous `internal/`, on trouve d'un côté les modules
métier, de l'autre les dossiers partagés qui n'ont aucune logique métier.

| Dossier | Rôle | Exemple de référence |
|---|---|---|
| [`modules/`](modules/README.md) | Les modules métier, un dossier par domaine, découpé en couches | [`modules/project/`](modules/project/) (exemple complet), [`modules/audit/`](modules/audit/) |
| [`kernel/`](kernel/README.md) | Noyau partagé : les ports communs à tous les modules et le bus d'événements | `Transactor`, `AuditRecorder`, `Bus` |
| [`middleware/`](middleware/README.md) | Middlewares HTTP transverses | `auth.go`, `ratelimit.go` |
| [`utils/`](utils/README.md) | Utilitaires sans état | `actor`, `apperr`, `httpx`, `logging`, `requestid` |
| [`infrastructure/`](infrastructure/README.md) | Connexions au monde extérieur | `auth`, `cache`, `database`, `health`, `metrics`, `server` |
| [`config/`](config/README.md) | Configuration | `config.go` |
| [`app/`](app/README.md) | Racine de composition : câblage des modules, routes, serveurs | `modules.go`, `router.go`, `app.go` |
| [`archtest/`](archtest/arch_test.go) | Règles d'architecture | `arch_test.go` |

Dans un module, on retrouve les rôles classiques, un dossier par couche :

| Rôle classique | Dossier du module | Exemple dans `modules/project/` |
|---|---|---|
| Point d'entrée (câblage du module, routes, migrations) | racine | `module.go` |
| API publique pour les autres modules | `contract/` | `contract.go` (`Projects`, `ProjectDeleted`) |
| Contrôleurs (handlers HTTP + routes) | `controller/` | `project_controller.go` |
| DTO (contrat JSON des requêtes/réponses) | `dto/` | `project_dto.go` |
| Services (logique métier, cas d'usage) | `service/` | `project_service.go`, `project_api.go` |
| Modèles / entités, erreurs métier, ports | `model/` | `project.go` |
| Repositories (SQL PostgreSQL) | `repository/` | `project_repository.go` |
| Fakes en mémoire et contrats de test | `repository/repositorytest/` | `memory.go`, `contract.go` |
| Migrations du schéma du module | `migrations/` | `00001_projects.sql` |

Exception à « les interfaces vont dans `model/` » : une interface consommée par `controller/` ou
`middleware/` est déclarée chez son consommateur, avec les seules méthodes utilisées. C'est le cas de
`controller.ProjectService`. Les ports communs à tous les modules (transactions, audit, événements)
sont dans `kernel/`.

## Dépendances

Une flèche se lit « importe ».

```
                 cmd/*      seul cmd/* importe app/
                   │
                   ▼
                 app/       racine de composition : importe la racine et le contrat de chaque module
                   │
   ┌───────────────┼───────────────────────────────┐
   ▼               ▼                               ▼
middleware/   modules/<a>/  ── contract/ ──►  modules/<b>/contract/
   │               │            seule porte entre deux modules
   │               ├──► kernel/
   │               ├──► infrastructure/database, infrastructure/auth
   ▼               ▼
infrastructure/auth            utils/*
```

Le détail des couches d'un module et des échanges entre modules est dans
[`modules/README.md`](modules/README.md).

Hors du schéma :

- `utils/*` est importable par tous les dossiers sauf `config/` (qui n'importe rien d'interne), avec
  des restrictions dans les modules : `model/` n'importe que `utils/apperr`, `service/` jamais
  `utils/httpx` ;
- `kernel/` n'importe que `utils/apperr` ; `infrastructure/*` n'importe que `infrastructure/*` et
  `utils/*` : ni l'un ni l'autre ne connaît les modules ;
- les paquets hors `internal/` et `cmd/` (`api/`) n'importent rien d'`internal/`.

## Règles

Elles sont vérifiées par [`archtest/arch_test.go`](archtest/arch_test.go) (`TestDependencyRules`),
exécuté par `make test` : un import interdit fait échouer la CI. Seuls les imports des fichiers non-test
sont contrôlés. La bibliothèque standard et les bibliothèques externes sont libres, sauf la dernière
colonne.

| Dossier | Peut importer dans `internal/` | Interdit en plus |
|---|---|---|
| `utils/*` | `utils/*` | — |
| `config/` | rien | — |
| `kernel/` (et `kerneltest/`) | `kernel/`, `utils/apperr` | `net/http`, `database/sql`, pgx, go-redis, chi |
| `infrastructure/*` | `infrastructure/*`, `utils/*` | — |
| `middleware/` | `utils/*`, `infrastructure/auth` | — |
| `modules/<module>/…` | voir [`modules/README.md`](modules/README.md#règles) | — |
| `app/` | tout, sauf l'intérieur d'un module (seulement sa racine et son `contract/`) | — |
| hors `internal/` et `cmd/` (`api/`) | rien (seulement d'autres paquets hors `internal/`) | — |

Règles globales :

- un module n'importe d'un autre module que son `contract/` ;
- seuls `app/` et les `cmd/*` importent un module, et seulement sa racine ou son `contract/` ;
- seuls les `cmd/*` importent `app/`, et personne n'importe un `cmd/*` ; un `cmd/*` n'a pas d'autre
  règle : une tâche planifiée (`cmd/retention`) construit elle-même le module qu'elle utilise, comme
  `app/` ;
- aucun paquet de production n'importe un kit de test (`repositorytest`, `kerneltest`, `dbtest` : tout
  paquet dont le nom finit par `test`) ; les fichiers `*_test.go`, eux, le peuvent ;
- un dossier inconnu, sous `internal/` ou dans un module, fait échouer le test dès qu'il contient un
  fichier Go, même de test : une nouvelle couche s'ajoute dans `layers` ou `moduleLayers` et dans
  `rules` (`archtest/arch_test.go`) **et** dans ce README.

## Vie d'une requête

```
route → middleware → controller → dto → service → model (ports) → repository → database
                                            └──► kernel (transaction, audit, événements)
```

Exemple : `POST /v1/projects` avec `{"name":"Orchard"}`.

1. **Route** — `app/router.go` : `NewRouter` construit les modules (`newModules`, dans
   `app/modules.go`) et monte `/v1/projects` sur `mods.project.Routes()`, dans le groupe `/v1` protégé
   par `RequireAuth`.
2. **Middlewares** — `RequestID → ClientIP → Logger → Metrics → Recoverer → SecurityHeaders → GetHead`,
   puis `CORS → RateLimit → BodyLimit → Timeout → Authenticate`, puis `RequireAuth`. `Authenticate`
   place un `auth.Principal` dans le contexte.
3. **Controller** — `ProjectController.create` lit le propriétaire avec `currentUser(r)`.
4. **DTO** — `httpx.Bind[dto.CreateProjectRequest](r)` décode le JSON (champs inconnus refusés) et
   applique les tags `validate` ; le contrôleur le convertit en `service.CreateProjectInput`.
5. **Service** — `ProjectService.Create` : `model.NewProject` normalise et valide, puis `tx.WithinTx`
   enchaîne `repo.Create` et `audit.Record` dans une seule transaction.
6. **Model → repository** — le service ne connaît que `model.ProjectRepository`,
   `kernel.Transactor` et `kernel.AuditRecorder` ; `project.New` (`modules/project/module.go`) y a
   branché `repository.ProjectRepository`, et `app/` le recorder du module audit. Les deux écrivent
   avec `r.db.Q(ctx)` (la transaction du contexte), chacun dans son schéma.
7. **Database** — `database.DB` (pool pgx) exécute le SQL ; une violation de `projects_owner_name_key`
   est traduite en `model.ErrProjectNameTaken`.
8. **Réponse** — `httpx.JSON(w, http.StatusCreated, dto.ToProjectResponse(p))`, avec l'en-tête
   `Location`. Une erreur remonte telle quelle jusqu'à `httpx.Handle`, qui écrit un
   `application/problem+json` dont le statut dépend du `Kind` (`project.name_taken` → 409) ; une
   erreur sans `*apperr.Error` dans sa chaîne devient un 500 opaque, journalisé (503 sur délai dépassé).

`DELETE /v1/projects/{id}` publie en plus `contract.ProjectDeleted` sur le bus, dans la même
transaction : les modules abonnés réagissent, et leur échec annule la suppression.

## Ajouter un module (ex. `invoice`)

Pas-à-pas complet, avec le code de chaque fichier : [`docs/adding-a-module.md`](../docs/adding-a-module.md).
L'ordre : `model/` → migration et `repository/` → fake et contrat dans `repository/repositorytest/` →
`service/` → `dto/` → `controller/` → `module.go` → `app/modules.go`, `app/router.go` et
`api/openapi.yaml` (ensemble, sinon `TestRoutesMatchOpenAPI` échoue) → tests.

## Tester

```bash
make test                       # tests unitaires + règles d'architecture, sans Docker
go test ./internal/archtest/    # règles de dépendances seules
make test-integration           # + PostgreSQL (testcontainers, ou TEST_DATABASE_URL)
make check                      # ce que lance la CI : lint + intégration -race + govulncheck
```
