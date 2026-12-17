# Architecture

## Vue d'ensemble

L'application est un **monolithe modulaire** : un seul binaire, une seule base PostgreSQL, mais le
métier est découpé en **modules**, un dossier par domaine sous `internal/modules/`. Chaque module
contient tout ce qui le concerne, du SQL au HTTP, rangé en couches classiques (`controller`,
`service`, `repository`, `model`…). Ses frontières sont vérifiées par un test :

- un module ne voit des autres que leur paquet `contract` (ports de lecture, erreurs, événements) ;
- il possède son schéma PostgreSQL et ses migrations, et ne lit jamais les tables d'un autre ;
- il réagit aux autres par des événements publiés sur un bus interne et synchrone.

Les dossiers partagés (`kernel`, `infrastructure`, `middleware`, `utils`, `config`) n'ont aucune
logique métier. `internal/app` est la racine de composition : le seul paquet qui connaît tous les
modules, et le seul endroit où ils sont reliés entre eux (`app/modules.go`).

Le module d'exemple **project** (`/v1/projects`) traverse toutes les couches, publie un contrat et un
événement. Le module **audit** tient le journal des actions sensibles. La carte des dossiers est dans
[`internal/README.md`](../internal/README.md), l'anatomie d'un module et ses règles dans
[`internal/modules/README.md`](../internal/modules/README.md).

```
                                cmd/*
                                  │      seul cmd/* importe app/
                                  ▼
                                app/     racine de composition : racine et contrat de chaque module
         ┌──────────────────┬─────┴───────────────────┬─────────────────────┐
         ▼                  ▼                         ▼                     ▼
    middleware/      modules/project/          modules/audit/        infrastructure/*
         │          ┌──────────────────┐     ┌──────────────┐        config/
         │          │ controller  dto  │     │ repository   │
         │          │ service ─► model │     │ migrations   │
         │          │ repository       │     └──────────────┘
         │          │ contract  ◄──────┼──── seule porte d'entrée pour les autres modules
         │          │ migrations       │
         │          └──────────────────┘
         ▼                 │ │
    infrastructure/auth    │ └──► kernel/ (Transactor, AuditRecorder, Bus)
                           └────► infrastructure/database

    utils/* (apperr, httpx, actor, logging, requestid) : importable partout sauf config/ ;
    dans un module, model/ se limite à utils/apperr et service/ n'importe pas utils/httpx.
```

Dans un module, `model/` est au centre et les dépendances pointent vers lui. `repository/`
implémente les interfaces déclarées dans `model/` (inversion de dépendances). Le métier ne connaît
donc ni HTTP ni SQL.

## Modules et dossiers partagés

| Dossier | Rôle | Exemple de référence |
|---|---|---|
| [`modules/`](../internal/modules/README.md) | Modules métier, un dossier par domaine | `project/`, `audit/` |
| [`modules/<m>/module.go`](../internal/modules/project/module.go) | Point d'entrée du module : câblage interne, routes, port public, migrations | `project.New`, `Routes()`, `API()`, `Migrations()` |
| [`modules/<m>/contract/`](../internal/modules/project/contract/contract.go) | API publique du module pour les autres modules | `Projects`, `ErrProjectNotFound`, `ProjectDeleted` |
| [`modules/<m>/model/`](../internal/modules/project/model/README.md) | Entités, invariants, erreurs métier, ports du module | `project.go` |
| [`modules/<m>/service/`](../internal/modules/project/service/README.md) | Cas d'usage : transactions, audit, événements | `project_service.go`, `project_api.go`, options communes dans `service.go` |
| [`modules/<m>/repository/`](../internal/modules/project/repository/README.md) | SQL écrit à la main, dans le schéma du module | `project_repository.go` |
| [`modules/<m>/repository/repositorytest/`](../internal/modules/project/repository/repositorytest/README.md) | Kit de test : fakes en mémoire, contrats | `memory.go`, `contract.go` |
| [`modules/<m>/dto/`](../internal/modules/project/dto/README.md) | Contrat JSON des requêtes et réponses | `project_dto.go` |
| [`modules/<m>/controller/`](../internal/modules/project/controller/README.md) | Handlers HTTP et `Routes()` | `project_controller.go` |
| `modules/<m>/migrations/` | Migrations goose du schéma du module | `00001_projects.sql` |
| [`kernel/`](../internal/kernel/README.md) | Noyau partagé : ports communs et bus d'événements ; `kerneltest/` pour les doublures | `transactor.go`, `audit.go`, `events.go` |
| [`middleware/`](../internal/middleware/README.md) | Middlewares HTTP transverses | `auth.go`, `ratelimit.go` |
| [`infrastructure/`](../internal/infrastructure/README.md) | Connexions au monde extérieur | `auth/`, `cache/`, `database/`, `health/`, `metrics/`, `server/` |
| [`utils/`](../internal/utils/README.md) | Utilitaires sans état | `actor/`, `apperr/`, `httpx/`, `logging/`, `requestid/` |
| [`config/`](../internal/config/README.md) | Configuration par variables d'environnement | `config.go` |
| [`app/`](../internal/app/README.md) | Racine de composition : modules, middlewares, routes, serveurs | `modules.go`, `router.go`, `app.go` |
| [`archtest/`](../internal/archtest/arch_test.go) | Vérification des règles de dépendances | `arch_test.go` |

Conventions communes :

- **Un fichier par entité et par couche** dans un module : `model/project.go`,
  `repository/project_repository.go`, `service/project_service.go`, `dto/project_dto.go`,
  `controller/project_controller.go`.
- **Un préfixe d'entité sur les identifiants** (`ErrProjectNotFound`, `ProjectRepository`,
  `NewProjectService`, `ToProjectResponse`), car un module peut gérer plusieurs entités. Les aides non
  exportées de `project_repository.go` (`row`, `columns`, `mapErr`) font exception : préfixez celles
  d'une nouvelle entité (`invoiceRow`, `mapInvoiceErr`).
- **Les interfaces vont dans le `model/` du module**, avec deux exceptions : une interface consommée
  par `controller/` ou `middleware/` est déclarée chez son consommateur, selon l'idiome Go
  (`controller.ProjectService`) ; les ports communs à tous les modules (transactions, audit,
  événements) sont dans `kernel/`.

## Règles de dépendances

Elles portent sur les imports des fichiers non-test et sont vérifiées automatiquement par
[`internal/archtest`](../internal/archtest/arch_test.go).

| Dossier | Peut importer dans `internal/` | Interdit en plus | Pourquoi |
|---|---|---|---|
| `utils/*` | `utils/*` | — | Socle réutilisable d'un projet à l'autre |
| `config/` | rien | — | Lisible par n'importe quel binaire sans rien tirer d'autre |
| `kernel/` | `utils/apperr` | `net/http`, `database/sql`, pgx, go-redis, chi | Tous les modules en dépendent : il doit rester minuscule et sans technique |
| `infrastructure/*` | `infrastructure/*`, `utils/*` | — | Briques techniques sans métier, réutilisables |
| `middleware/` | `utils/*`, `infrastructure/auth` | — | Transverse : aucune logique métier, aucun accès aux données |
| module : racine | son module, `kernel/`, `infrastructure/*`, `utils/*`, `contract/` des autres | — | Câble le module, ne contient pas de règle métier |
| module : `contract/` | `kernel/`, `utils/apperr` | `net/http`, `database/sql`, pgx, go-redis, chi | API publique stable, indépendante du modèle interne |
| module : `model/` | son `contract/`, `contract/` des autres, `utils/apperr` | `net/http`, `database/sql`, pgx, go-redis, chi | Le métier se teste sans base ni serveur |
| module : `service/` | son `model/` et son `contract/`, `contract/` des autres, `kernel/`, `utils/*` sauf `utils/httpx` | `net/http`, `database/sql`, pgx, go-redis, chi | Les cas d'usage ne voient que des interfaces |
| module : `dto/` | son `model/` et son `contract/`, `utils/*` | — | Le contrat JSON dépend du modèle, jamais l'inverse |
| module : `repository/` | son `model/` et son `contract/`, `kernel/`, `infrastructure/database`, `utils/*` | `net/http`, chi | La persistance ne connaît pas HTTP |
| module : `controller/` | son `service/`, `dto/`, `model/`, `contract/`, `utils/*`, `infrastructure/auth` | — | Pas de SQL, pas de contournement du service |
| module : `migrations/` | rien | — | Du SQL embarqué, rien d'autre |
| `app/` | tout, sauf l'intérieur d'un module | — | La racine de composition de l'API |
| hors `internal/` et `cmd/` (`api/`) | rien | — | Le contrat OpenAPI ne dépend pas du code |

Règles globales :

- **un module n'importe d'un autre module que son `contract/`** : ni son modèle, ni son service, ni
  son repository. C'est la règle qui fait du monolithe un monolithe modulaire ;
- seuls `app/` et les `cmd/*` importent un module, et seulement sa racine ou son `contract/` ;
- seuls les `cmd/*` importent `internal/app`, et personne n'importe un `cmd/*` ; une tâche planifiée
  (`cmd/retention`) est la racine de composition de son binaire : elle construit elle-même le module
  qu'elle utilise ;
- aucun paquet de production n'importe un kit de test (`repositorytest`, `kerneltest`, `dbtest` : tout
  paquet dont le nom finit par `test`), alors que les fichiers `*_test.go` le peuvent ;
- un dossier inconnu sous `internal/`, ou dans un module, qui contient des fichiers Go, même
  uniquement de test, fait échouer le test.

Le test analyse les imports avec `go/parser` (`TestDependencyRules`). `TestViolations` vérifie la
matrice elle-même sur des imports représentatifs, y compris entre deux modules fictifs, pour qu'une
erreur dans la table des règles ne désactive pas une règle en silence. Pour ajouter une couche,
mettez à jour `layers` ou `moduleLayers` et `rules` dans `arch_test.go` **et**
[`internal/README.md`](../internal/README.md).

Une règle n'est pas vérifiée par l'analyse des imports : le SQL d'un module ne nomme que son propre
schéma. Les tests d'intégration d'un module ne migrent que ce schéma
(`dbtest.Main(m, project.Migrations())`), ce qui fait échouer toute requête vers les tables d'un autre.

## Cycle de vie d'une requête

L'ordre des middlewares est défini à un seul endroit, [`internal/app/router.go`](../internal/app/router.go) :

```
RequestID → ClientIP → Logger → Metrics → Recoverer → SecurityHeaders → GetHead
  ├─ /livez, /readyz                       sondes : ni rate limit ni auth
  └─ CORS → RateLimit → BodyLimit → Timeout → Authenticate
       ├─ /openapi.yaml, /docs             Basic Auth si DOCS_USER est défini
       └─ /v1/...                          RequireAuth (ou RequireRole) par groupe
```

- **RequestID** vient en premier : chaque ligne de log et chaque réponse d'erreur porte l'identifiant.
  Un `X-Request-ID` entrant n'est réutilisé que s'il est court et sûr, pour éviter toute injection dans
  les logs.
- **Logger** englobe **Recoverer** : une panique est journalisée comme un 500 avec sa stack.
  Seul le chemin est journalisé, jamais la query string, qui peut contenir des secrets.
- **ClientIP** ne fait confiance à `X-Forwarded-For` que si le pair direct est un proxy déclaré
  (`RATE_LIMIT_TRUSTED_PROXIES`). Il lit la chaîne de droite à gauche : un client ne peut pas usurper
  son IP pour contourner le rate limiting.
- **Timeout** borne le contexte de la requête ; pgx et les clients HTTP sortants le respectent.
- **Authenticate** laisse passer les requêtes anonymes mais rejette tout jeton présent et invalide.
  Le contrôle d'accès est explicite, par groupe de routes (`RequireAuth`, `RequireRole`).

La requête traverse ensuite les couches du module. Exemple : `POST /v1/projects`.

```
controller ──► dto ──► service ──► model (interfaces) ──► repository ──► infrastructure/database
```

1. `ProjectController.create` lit l'utilisateur avec `currentUser(r)`, puis décode et valide le corps
   avec `httpx.Bind[dto.CreateProjectRequest]`.
2. `ProjectService.Create` construit l'entité avec `model.NewProject`, qui normalise et valide. Il
   ouvre ensuite une transaction qui enchaîne `repo.Create` et `audit.Record`.
3. `repository.ProjectRepository` exécute le SQL sur `project.projects` avec `r.db.Q(ctx)` et
   traduit la violation de `projects_owner_name_key` en `model.ErrProjectNameTaken`.
4. Le contrôleur répond avec `httpx.JSON(w, http.StatusCreated, dto.ToProjectResponse(p))` ; une
   erreur remonte jusqu'à `httpx.Handle`.

## Gestion des erreurs

```
model / service / repository ──► *apperr.Error{Kind, Code, Message, Fields, Err}
                         │  (remonte via return, enrichi par fmt.Errorf("…: %w", err))
controller (httpx.HandlerFunc) ──► return err
                         │
httpx.Handle ──► httpx.WriteError ──► Kind → statut HTTP ──► problem+json (RFC 9457)
```

- Les erreurs métier sont des sentinelles `apperr` déclarées dans le `model/` du module
  (`ErrProjectNameTaken`, `ErrProjectInvalid`) et comparées avec `errors.Is`. Celles que les autres
  modules doivent reconnaître sont déclarées dans son `contract/` et reprises par le modèle
  (`model.ErrProjectNotFound = contract.ErrProjectNotFound`). `repository/` traduit les erreurs du
  driver en ces sentinelles.
- Les handlers ont la signature `func(w, r) error` : pas de `panic` pour signaler une erreur.
- Le **Kind** (`NotFound`, `Conflict`, `Invalid`…) décide du statut HTTP, dans une seule fonction
  (`httpx.StatusFor`). Le **Code** (`project.name_taken`) est stable et exploitable par les clients.
- Une erreur qui n'est pas un `*apperr.Error` devient un 500 opaque. Son message peut contenir des
  détails SQL, des hôtes ou des identifiants : il est journalisé, mais jamais renvoyé au client.
- `context.DeadlineExceeded` et `context.Canceled` deviennent des 503.
- Un identifiant mal formé ou une ressource d'un autre utilisateur donnent **404** (pas 403) : on ne
  révèle pas l'existence des ressources d'autrui.

## Transactions

`database.DB.WithinTx(ctx, fn)` place la transaction dans le contexte, et les repositories appellent
`r.db.Q(ctx)`, qui renvoie la transaction en cours ou, à défaut, le pool. Un service peut ainsi rendre
plusieurs appels atomiques sans connaître pgx : il dépend seulement de l'interface `kernel.Transactor`.
Dans `project.New` (`modules/project/module.go`), `d.DB` est passé à la fois au repository et, comme
`Transactor`, au service.

Tous les modules partagent la même base : une transaction peut donc couvrir plusieurs modules, chacun
écrivant dans son schéma. C'est ce qui rend l'audit et les événements atomiques.

L'audit passe par `kernel.AuditRecorder`, implémenté par le module audit (`audit.Module.Recorder()`)
et branché par `app/`. Il écrit via le même contexte : l'entrée d'audit est validée ou annulée
**avec** la modification qu'elle décrit. Une erreur d'audit fait donc échouer l'opération, par choix
délibéré : pas d'action sensible sans trace.

Dans les tests unitaires, `kerneltest.Tx{}` appelle `fn` directement et n'annule rien. Les
rollbacks se testent en intégration (`TestAuditRecordIsTransactional`, `TestWithinTxRollsBackOnError`).

## Communication entre modules

Un module expose dans son `contract/` ce que les autres peuvent utiliser, et rien d'autre :

| Besoin | Moyen | Exemple |
|---|---|---|
| Lire une donnée d'un autre module | Un port de lecture, implémenté par le service du module qui possède la donnée et passé par `app/` dans les `Deps` du module qui lit | `contract.Projects`, implémenté par `service.ProjectAPI`, exposé par `project.Module.API()` |
| Réagir à un changement | Un événement publié sur le bus, auquel `app/` abonne un gestionnaire | `contract.ProjectDeleted`, publié par `ProjectService.Delete` |
| Reconnaître une erreur | Une sentinelle du contrat | `contract.ErrProjectNotFound` |

Le port de lecture renvoie des types du contrat (`contract.Project`), pas ceux du modèle : le module
peut refondre son modèle sans casser les autres. Deux modules ne peuvent pas se lire mutuellement au
câblage ; dans le sens inverse, on passe par un événement.

Le bus (`kernel.Bus`) est **synchrone et transactionnel** :

1. le service publie **dans** sa transaction, après ses écritures (`s.events.Publish(ctx, e)`) ;
2. `Publish` appelle les gestionnaires abonnés dans l'ordre, avec le même contexte : ils écrivent dans
   la même transaction, chacun dans son schéma ;
3. la première erreur remonte au service, qui annule tout : la modification, son audit et les
   réactions des autres modules.

Ce choix garde la cohérence sans infrastructure de messagerie, au prix de deux limites : un
gestionnaire lent retient la transaction, et un gestionnaire qui échoue fait échouer l'opération de
l'autre module. Un traitement lent, asynchrone ou qui appelle un système externe (e-mail, webhook,
autre service) passe donc par une **table outbox** : le service écrit l'événement dans une table de
son schéma, dans sa transaction, et un worker (`cmd/<worker>`) le relit et le distribue après le
commit. Cette table n'est pas fournie : à ajouter au premier besoin.

Les schémas PostgreSQL séparés empêchent les jointures et les clés étrangères entre modules. Un module
garde l'identifiant de la donnée d'un autre (`project_id`) et maintient la cohérence par les
événements (supprimer ses lignes sur `ProjectDeleted`). Si un module devient un jour un service à part,
ses tables, ses migrations et son contrat partent ensemble ; ses ports deviennent des appels réseau et
ses événements des messages.

## Cache et services externes

Le `service/` et le `repository/` d'un module n'importent pas `infrastructure/cache` ni un client
externe. On procède ainsi :

1. Le `model/` du module déclare l'interface dont le service a besoin, avec des types simples, par
   exemple `City(ctx context.Context, lat, lon float64) (string, error)`.
2. Le client vit dans `infrastructure/<système>/`. Il satisfait cette interface sans importer `model/`,
   grâce au typage structurel de Go.
3. Pour mettre ce client en cache, on l'enveloppe dans un décorateur qui implémente la même interface
   et lit via `cache.Loader`. Le décorateur vit à côté du client, dans `infrastructure/`. Voir
   `Example_decorator` dans
   [`infrastructure/cache/example_test.go`](../internal/infrastructure/cache/example_test.go).
4. `app/` construit le tout et le passe au module par ses `Deps`, qui le transmet au service. Le
   store partagé est `app.Deps.Cache` : Redis si `REDIS_URL` est défini, sinon en mémoire.

L'étape 1 impose des types simples ou standard : `infrastructure/*` n'importe pas `model/`, donc un
client ne peut ni renvoyer ni recevoir un type du modèle. Quand l'interface a besoin de types du modèle
(un client qui renvoie un `model.Forecast`, un cache placé autour d'un `model.ProjectRepository`),
seule la racine du module (`module.go`) peut importer à la fois son `model/` et `infrastructure/*` :
l'adaptateur qui traduit les types du client (`weather.Forecast` → `model.Forecast`), ou le décorateur
de cache autour du repository, vit donc à la racine du module, dans un fichier nommé d'après lui
(`modules/<m>/forecast_adapter.go`). Il ne contient que de la traduction de types et de l'appel au
cache, jamais de règle métier.

`cache.Loader` regroupe les lectures simultanées d'une même clé froide (`singleflight`). Une panne du
cache est journalisée puis contournée : le cache ne doit jamais faire tomber le service.

## Configuration

Tout passe par des variables d'environnement ([`config.go`](../internal/config/config.go)), avec type,
valeur par défaut et validation au démarrage. Garde-fous de production :

- `AUTH_MODE=dev` est interdit hors `dev`/`test` ;
- CORS `*` est interdit ;
- la documentation est protégée par mot de passe ;
- les migrations automatiques sont interdites ;
- le JWKS doit être servi en HTTPS.

`infrastructure/*` ne lit jamais la configuration : `app/` traduit `config.Config` en `Options`
(`database.Options`, `server.Options`). Les binaires de maintenance (`migrate`, `retention`) ne lisent
que `DATABASE_*` (`config.LoadDatabase`).

## Migrations

Chaque module embarque ses migrations goose (`modules/<m>/migrations/`) et possède un schéma
PostgreSQL du même nom. `app.Migrations()` les liste dans l'ordre d'application ; le migrateur
(`database.Migrator`) crée le schéma de chaque module puis applique ses migrations avec sa propre table
de versions (`<schema>.goose_db_version`). Les modules versionnent donc leur schéma indépendamment :
deux modules peuvent ajouter une migration `00002_…` en parallèle sans conflit.

```bash
make migrate                                   # tous les modules, dans l'ordre de app.Migrations()
make migrate-status                            # état par module
make migrate-down module=project               # annule la dernière migration d'un module
make migration module=project name=add_tags    # nouvelle migration dans le module
```

## Observabilité

| Besoin | Mise en œuvre |
|---|---|
| Logs | `slog` JSON ; logger par requête dans le contexte (`logging.FromContext`, `internal/utils/logging`), avec `request_id` et `user_id` |
| Métriques | Prometheus sur le port admin (`internal/infrastructure/metrics`) : `http_requests_total`, `http_request_duration_seconds` (labels = motif de route chi, cardinalité faible), runtime Go |
| Profilage | `/debug/pprof/*` sur le port admin uniquement |
| Santé | `/livez` (processus vivant), `/readyz` (PostgreSQL, Redis ; 503 pendant le drain), dans `internal/infrastructure/health` |
| Arrêt | SIGTERM → `/readyz` passe à `draining` → attente `HTTP_SHUTDOWN_DELAY` → `Shutdown` avec `HTTP_SHUTDOWN_TIMEOUT` (`internal/infrastructure/server`) |

Le port admin (`ADMIN_ADDR`, `127.0.0.1:9090` par défaut) n'est jamais exposé publiquement.

## Sécurité (résumé)

- Timeouts serveur systématiques (`ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`).
- Corps de requête limité (`HTTP_MAX_BODY_BYTES`, 413), champs JSON inconnus refusés.
- JWT : algorithmes asymétriques uniquement (pas de `none` ni de confusion HMAC), `exp` obligatoire,
  `iss` et `aud` vérifiés, clés JWKS rafraîchies automatiquement.
- Jetons uniquement dans l'en-tête `Authorization` (jamais en query string).
- En-têtes : `nosniff`, `X-Frame-Options: DENY`, CSP restrictive, `Cache-Control: no-store`, HSTS optionnel.
- Rate limiting par IP en mémoire, avec plafond de clients et seau partagé en cas de saturation.
- SQL paramétré partout ; jokers `LIKE` échappés ; images Docker distroless non-root.

## Stratégie de test

| Niveau | Où | Dépendances |
|---|---|---|
| Noyau | `internal/kernel/*_test.go` | Bus d'événements, sans dépendance |
| Cas d'usage | `modules/<m>/service/*_test.go` | Fakes du module (`repositorytest.NewProjectRepository()`) et du noyau (`kerneltest.Tx{}`, `AuditRecorder`, `Publisher`), faux ports écrits à la main pour les contrats des autres modules, aucun mock généré |
| HTTP | `modules/<m>/controller/*_test.go` | Vrai service sur les fakes, `httptest` |
| Contrat de repository | `repositorytest.ProjectRepositoryContract` | Exécuté contre le fake (`repositorytest/memory_test.go`) **et** PostgreSQL (`repository/project_repository_test.go`) |
| Intégration SQL | `modules/<m>/repository`, `internal/infrastructure/database` | PostgreSQL réel, tag `integration`, `dbtest.New(t)` ; un module ne migre que son schéma |
| Infrastructure | `internal/infrastructure/{auth,cache,health,metrics,server}` | miniredis, `httptest`, sans Docker |
| Exemples exécutables | les `example_test.go` (`config`, `middleware`, `infrastructure/cache`, `utils/apperr`, `utils/httpx`) | Sortie vérifiée par `go test` |
| Bout en bout | `internal/app/app_test.go` (`TestEndToEnd`) | Routeur complet + PostgreSQL |
| Contrat d'API | `internal/app/router_test.go` (`TestRoutesMatchOpenAPI`) | Routes chi ↔ `api/openapi.yaml` |
| Architecture | `internal/archtest` | Analyse des imports : couches et frontières entre modules |
