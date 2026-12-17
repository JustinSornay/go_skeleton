# `app/` — racine de composition

Le seul paquet qui connaît tous les modules, et le seul endroit où ils sont reliés entre eux. Il ouvre
l'infrastructure, construit les modules par simple injection par constructeur (ni conteneur, ni
variable globale), leur passe les ports des autres modules, abonne leurs gestionnaires d'événements,
monte les middlewares et les routes, puis lance les serveurs. Carte des dossiers :
[`internal/README.md`](../README.md) ; règles entre modules : [`modules/README.md`](../modules/README.md).

## Ce qui va ici

| Fichier | Contenu |
|---|---|
| [`modules.go`](modules.go) | `Migrations()` (les migrations de chaque module, dans l'ordre d'application) et `newModules(Deps)` : construit chaque module dans l'ordre de ses dépendances, crée le bus d'événements (`kernel.NewBus`), passe à chaque module les ports dont il a besoin (`audit.Recorder()`, `project.API()`…) et déclare les abonnements (`kernel.Subscribe`). |
| [`app.go`](app.go) | `New(ctx, cfg, log)` ouvre PostgreSQL, applique les migrations si `DATABASE_AUTO_MIGRATE`, choisit le cache (Redis si `REDIS_URL`, sinon mémoire), le `auth.Verifier` et le rate limiter, puis appelle `NewRouter`. `Run(ctx)` sert l'API et le port admin (`/metrics`, `/debug/pprof`) avec arrêt gracieux ; `Close()` libère tout dans l'ordre inverse. |
| [`router.go`](router.go) | `Deps`, `NewRouter(Deps)` : construit les modules, puis fixe l'ordre des middlewares, monte les routes de chaque module et déclare leur politique d'accès. |
| [`router_test.go`](router_test.go) | `TestRoutesMatchOpenAPI` : routes chi ↔ `api/openapi.yaml`. |
| [`app_test.go`](app_test.go) | `TestEndToEnd` : routeur complet + PostgreSQL réel (tag `integration`). |

Autrement dit : le câblage des modules entre eux, l'ordre des middlewares, la politique d'accès (`RequireAuth`,
`RequireRole`) par groupe de routes, la traduction de `config.Config` en `Options` de l'infrastructure
et le cycle de vie (ouverture, fermeture, drain).

Les adaptateurs entre un client d'`infrastructure/` et une interface du `model/` d'un module ne vont
pas ici : `app/` ne voit d'un module que sa racine et son contrat. Ils vont à la racine du module
(voir [architecture.md](../../docs/architecture.md#cache-et-services-externes)).

## Ce qui n'y va pas

- Une règle métier, un handler, un DTO, du SQL → dans le module concerné
  ([`modules/`](../modules/README.md)).
- Le câblage interne d'un module (repository → service → controller) → son `module.go`.

## Dépendances

`app/` peut importer tout `internal/`, sauf l'intérieur d'un module : d'un module, il n'importe que la
racine (`project`, `audit`) et le `contract/`. Seuls les `cmd/*` importent `app`, et personne n'importe
un `cmd`. Comme partout, le code non-test n'importe aucun kit de test (`dbtest`, `repositorytest`,
`kerneltest`). Vérifié par `internal/archtest`.

## Brancher un nouveau module

1. Écrire le module en suivant les étapes 1 à 8 de
   [`docs/adding-a-module.md`](../../docs/adding-a-module.md), jusqu'à son `module.go`.
2. Dans `modules.go`, ajouter ses migrations à `Migrations()`, après celles des modules dont il
   dépend, puis le construire dans `newModules`, après ces modules, en lui passant leurs ports, et
   abonner ses gestionnaires d'événements :

   ```go
   invoices := invoice.New(invoice.Deps{DB: d.DB, Audit: auditMod.Recorder(), Projects: projects.API()})
   kernel.Subscribe(bus, invoices.OnProjectDeleted)
   return modules{project: projects, invoice: invoices}
   ```

3. Monter ses routes dans `NewRouter`, dans le groupe qui porte la bonne politique d'accès :

   ```go
   r.Route("/v1", func(r chi.Router) {
   	r.Group(func(r chi.Router) {
   		r.Use(mw.RequireAuth)
   		r.Mount("/projects", mods.project.Routes())
   		r.Mount("/invoices", mods.invoice.Routes())
   	})
   })
   ```

4. Documenter les routes dans `api/openapi.yaml` dans le même changement que le `Mount` :
   `TestRoutesMatchOpenAPI` échoue tant que les deux ne correspondent pas.
5. Nouvelle dépendance d'infrastructure (client externe…) : l'ouvrir dans `New`, enregistrer sa
   fermeture dans `a.closers` et, si elle est indispensable, sa sonde avec `a.health.Add`, puis
   l'ajouter à `Deps` et la passer aux modules qui en ont besoin.

## Ordre des middlewares

Défini dans `NewRouter`, du plus externe au plus interne (avec `r.Use(a, b)`, `a` s'exécute en premier) :

```
RequestID → ClientIP → Logger → Metrics → Recoverer → SecurityHeaders → GetHead
  ├─ /livez, /readyz           sondes : ni CORS, ni rate limit, ni auth
  └─ CORS → RateLimit → BodyLimit → Timeout → Authenticate
       ├─ /openapi.yaml, /docs Basic Auth si DOCS_USER est défini
       └─ /v1/...              RequireAuth (ou RequireRole) par groupe
```

- `RequestID` en premier : chaque ligne de log et chaque réponse d'erreur porte l'identifiant.
- `Logger` englobe `Recoverer` : une panique est journalisée comme un 500.
- `Authenticate` laisse passer les requêtes anonymes ; c'est `RequireAuth` ou `RequireRole`, posé sur
  un groupe, qui protège les routes.
- `Metrics` et `RateLimit` sont optionnels (`Deps.Metrics`, `Deps.Limiter` à `nil`).

## `Deps` dans les tests

Les tests construisent le routeur sans `New`, en remplissant `Deps` directement (d'après
`TestEndToEnd`, dont le `TestMain` migre tous les modules avec `dbtest.Main(m, app.Migrations()...)`) :

```go
router, err := app.NewRouter(app.Deps{
	Config:   testConfig(t),        // config.LoadFrom(map[string]string{…})
	Logger:   logging.Discard(),
	DB:       dbtest.New(t),        // base PostgreSQL isolée (tag integration)
	Cache:    cache.NewMemory(),
	Verifier: auth.DevVerifier{},   // « Authorization: Bearer alice »
	Health:   health.New(time.Second),
})
```

Un test qui ne sert aucune requête peut omettre `DB` et `Cache` (cf. `TestRoutesMatchOpenAPI`).

## Tester

```bash
go test ./internal/app/...   # TestRoutesMatchOpenAPI, sans Docker
make test-integration        # + TestEndToEnd (PostgreSQL via testcontainers ou TEST_DATABASE_URL)
```
