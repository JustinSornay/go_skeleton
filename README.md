# go_skeleton

Squelette d'API REST en Go, prêt pour la production, extrait et réorganisé à partir de l'API Bhumist.
Il fournit toute la plomberie transverse : configuration, erreurs, authentification, base de données,
observabilité, sécurité, tests, CI, conteneur. Le code métier est organisé en **monolithe modulaire** :
un module par domaine, aux frontières vérifiées par un test. Il contient un module d'exemple complet
(`project`, `/v1/projects`), qui traverse toutes les couches et se copie pour chaque nouveau module.

- **Go 1.27**, routeur **chi**, **PostgreSQL 18** via **pgx**, migrations **goose** embarquées dans le binaire
- **Monolithe modulaire** : un dossier par module sous `internal/modules/`, avec ses couches
  (`controller`, `service`, `repository`, `model`…), son schéma PostgreSQL et ses migrations ; les
  modules ne se parlent que par leur paquet `contract` et par un bus d'événements transactionnel
- Erreurs typées (`apperr`) rendues en **RFC 9457** (`application/problem+json`), sans `panic`
- Authentification **JWT/OIDC via JWKS** (Firebase, Auth0, Keycloak, Cognito…) ou mode `dev` local
- Logs structurés **slog** corrélés par `X-Request-ID`, métriques **Prometheus**, `pprof`, sondes `/livez` et `/readyz`
- Arrêt gracieux (drain + timeouts), timeouts serveur, limite de taille de corps, rate limiting par IP, en-têtes de sécurité, CORS
- Contrat **OpenAPI 3.1** écrit à la main, servi avec Swagger UI, et **vérifié par un test** contre les routes réelles
- Règles de dépendances entre modules et entre couches **vérifiées par un test** (`internal/archtest`)
- Tests unitaires sans base, tests d'intégration sur un vrai PostgreSQL (testcontainers ou `TEST_DATABASE_URL`)
- `Makefile`, `compose.yaml`, `Dockerfile` distroless non-root, CI GitHub Actions (lint, tests `-race`, govulncheck, build image)

## Démarrage rapide

Prérequis : Go 1.27+, Docker.

```bash
cp .env.example .env     # configuration locale (AUTH_MODE=dev)
make up                  # PostgreSQL dans Docker
make migrate             # applique les migrations de chaque module
make run                 # API sur :8080, admin (métriques, pprof) sur 127.0.0.1:9090
```

En mode `dev`, le jeton Bearer **est** l'identifiant utilisateur (`alice`, ou `alice:admin` pour ajouter des rôles) :

```bash
curl -s -X POST localhost:8080/v1/projects \
  -H 'Authorization: Bearer alice' -d '{"name":"Ferme du Nord"}'
curl -s localhost:8080/v1/projects -H 'Authorization: Bearer alice'
curl -s localhost:8080/v1/projects          # 401 problem+json
open http://localhost:8080/docs             # Swagger UI
```

Exemple d'erreur :

```json
{
  "type": "about:blank",
  "title": "Bad Request",
  "status": 400,
  "detail": "request validation failed",
  "instance": "/v1/projects",
  "code": "request.invalid",
  "request_id": "01a1451b-2389-7d54-b2c5-f3c0fa74632a",
  "errors": [{ "field": "name", "rule": "required", "message": "is required" }]
}
```

`make help` liste toutes les commandes (base de données, tests, lint, build, image…).

## Structure

```
cmd/
  api/                 binaire HTTP : main() mince, run() testable, -healthcheck pour Docker
  migrate/             up | down <module> | status | version | create <module> <name>
  retention/           exemple de tâche planifiée (purge de l'audit, --dry-run, lots)
api/                   openapi.yaml (contrat) + Swagger UI
internal/              carte : internal/README.md
  modules/             les modules métier (règles : internal/modules/README.md)
    project/           module d'exemple, à copier puis supprimer
      module.go        point d'entrée : câblage du module, routes, port public, migrations
      contract/        API publique pour les autres modules : port de lecture, erreurs, événements
      controller/      handlers HTTP + Routes()
      dto/             contrat JSON des requêtes et réponses
      service/         logique métier (cas d'usage)
      model/           entités, erreurs métier, ports du module
      repository/      SQL PostgreSQL dans le schéma « project »
        repositorytest/  fakes en mémoire + contrats communs (kit de test)
      migrations/      fichiers SQL goose du module, embarqués dans les binaires
    audit/             journal des actions sensibles (schéma « audit »), sans HTTP
  kernel/              noyau partagé : Transactor, AuditRecorder, bus d'événements
    kerneltest/        doublures de test de ces ports
  app/                 racine de composition : modules, ordre des middlewares, routes, serveurs
  config/              configuration par variables d'environnement + garde-fous de production
  middleware/          request ID, logs, recover, sécurité, CORS, IP client, rate limit, auth…
  infrastructure/      connexions au monde extérieur
    auth/              Verifier (JWT/JWKS, dev), Principal
    cache/             Store (Redis, mémoire), lecture cache-aside avec singleflight
    database/          pool pgx, transactions par contexte, migrations par module, erreurs PostgreSQL
      dbtest/          bases de test isolées (clonées depuis un template migré)
    health/ metrics/ server/
  utils/               petits utilitaires sans état
    actor/ apperr/ httpx/ logging/ requestid/
  archtest/            test des règles de dépendances
docs/                  architecture, décisions, ajout d'un module, extraction depuis Bhumist
```

## Modules et couches

| Dossier | Rôle | Exemple de référence |
|---|---|---|
| [`internal/modules`](internal/modules/README.md) | Un dossier par domaine ; frontières entre modules | `project/`, `audit/` |
| [`internal/modules/project/contract`](internal/modules/project/contract/contract.go) | Ce que les autres modules peuvent utiliser | `Projects`, `ProjectDeleted` |
| [`internal/modules/project/controller`](internal/modules/project/controller/README.md) | Handlers HTTP, `Routes()`, interface du service consommé | `project_controller.go` |
| [`internal/modules/project/dto`](internal/modules/project/dto/README.md) | Types JSON des requêtes et réponses, conversions explicites | `project_dto.go` |
| [`internal/modules/project/service`](internal/modules/project/service/README.md) | Cas d'usage : transactions, audit, événements | `project_service.go` |
| [`internal/modules/project/model`](internal/modules/project/model/README.md) | Entités, invariants, erreurs métier, ports | `project.go` |
| [`internal/modules/project/repository`](internal/modules/project/repository/README.md) | SQL PostgreSQL implémentant les ports du modèle | `project_repository.go` |
| [`internal/modules/project/repository/repositorytest`](internal/modules/project/repository/repositorytest/README.md) | Fakes en mémoire, contrats exécutés sur le fake et sur PostgreSQL | `memory.go`, `contract.go` |
| [`internal/kernel`](internal/kernel/README.md) | Ports communs à tous les modules, bus d'événements | `events.go` |
| [`internal/middleware`](internal/middleware/README.md) | Middlewares HTTP transverses | `auth.go`, `ratelimit.go` |
| [`internal/infrastructure`](internal/infrastructure/README.md) | PostgreSQL, Redis, JWKS, sondes, métriques, serveur HTTP | `database/`, `cache/` |
| [`internal/utils`](internal/utils/README.md) | Erreurs, plomberie HTTP, logs, request ID, acteur | `apperr/`, `httpx/` |
| [`internal/config`](internal/config/README.md) | Variables d'environnement, validation au démarrage | `config.go` |
| [`internal/app`](internal/app/README.md) | Racine de composition : construit et relie les modules | `modules.go`, `router.go` |

Chaque README donne le rôle du dossier, ce qui y va ou non, les règles de dépendances, les conventions
de nommage et la façon de tester. La carte d'ensemble est dans [`internal/README.md`](internal/README.md),
les règles entre modules dans [`internal/modules/README.md`](internal/modules/README.md).

## Documentation

| Document | Contenu |
|---|---|
| [internal/README.md](internal/README.md) | Carte des dossiers, schéma et règles de dépendances, vie d'une requête |
| [internal/modules/README.md](internal/modules/README.md) | Anatomie d'un module, règles entre modules, contrats et événements |
| [docs/architecture.md](docs/architecture.md) | Modules, règles de dépendances, cycle de vie d'une requête, erreurs, transactions, communication entre modules, migrations, sécurité, tests |
| [docs/decisions.md](docs/decisions.md) | Choix techniques et leurs raisons (monolithe modulaire, chi, pgx, config env, JWKS, OpenAPI, bus d'événements…) |
| [docs/adding-a-module.md](docs/adding-a-module.md) | Pas-à-pas pour ajouter un module, couche par couche, avec un contrat et un événement |
| [docs/bhumist-extraction.md](docs/bhumist-extraction.md) | Ce qui a été repris de Bhumist, ce qui a été amélioré, ce qui a été écarté |
| [CLAUDE.md](CLAUDE.md) | Consignes pour Claude Code sur ce dépôt |

## Configuration

Tout passe par des variables d'environnement, déclarées avec leur type et leur valeur par défaut dans
[`internal/config/config.go`](internal/config/config.go) et documentées dans
[`.env.example`](.env.example). Le chargement échoue au démarrage si une valeur est invalide ou dangereuse
en production (`AUTH_MODE=dev`, CORS `*`, docs sans mot de passe, migrations automatiques…).

Authentification Firebase (exemple) :

```bash
AUTH_MODE=jwt
AUTH_JWKS_URL=https://www.googleapis.com/service_accounts/v1/jwk/securetoken@system.gserviceaccount.com
AUTH_ISSUER=https://securetoken.google.com/<project-id>
AUTH_AUDIENCE=<project-id>
```

## Tests

```bash
make test               # unitaires : aucun Docker nécessaire
make test-integration   # + PostgreSQL : testcontainers, ou TEST_DATABASE_URL si défini
make lint               # golangci-lint v2
make check              # tout ce que la CI exécute
```

- Les tests d'intégration portent le build tag `integration`. Chaque test obtient sa propre base,
  clonée en quelques millisecondes depuis un template déjà migré : isolation complète, tests parallélisables.
  Les tests d'un module ne migrent que son schéma.
- `repositorytest.ProjectRepositoryContract` est exécuté contre le fake en mémoire **et** contre
  PostgreSQL : le fake utilisé par les tests unitaires ne peut pas diverger de l'implémentation réelle.
- `internal/app/router_test.go` échoue si une route n'est pas documentée dans `api/openapi.yaml` (ou l'inverse).
- `internal/archtest` échoue si un module importe autre chose que le contrat d'un autre module, si une
  couche importe ce qu'elle ne doit pas, ou si un paquet est rangé dans un dossier inconnu.

## Partir de ce squelette

1. `make rename MODULE=github.com/acme/mon-api` : renomme le module partout.
2. Ajuster `APP_NAME`, le titre de `api/openapi.yaml` et ce README.
3. Créer les modules métier en suivant [docs/adding-a-module.md](docs/adding-a-module.md).
4. Quand l'exemple `project` ne sert plus, le supprimer :
   - le dossier `internal/modules/project/`, après avoir copié dans vos modules les aides qu'il
     contient (`controller/controller.go`, `controller/controller_test.go`, `service/service.go`,
     `service/service_test.go`) ;
   - ses lignes dans `internal/app/modules.go` (`Migrations`, `newModules`) et son `Mount` dans
     `internal/app/router.go` ;
   - ses routes et schémas dans `api/openapi.yaml` ;
   - le scénario de `TestEndToEnd` (`internal/app/app_test.go`), à adapter à un vrai module ;
   - le schéma `project` des bases où il a été migré (`DROP SCHEMA project CASCADE`), tant qu'aucun
     environnement partagé n'en dépend.
