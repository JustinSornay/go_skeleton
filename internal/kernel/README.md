# `kernel/` — noyau partagé des modules

Les quelques types et ports dont tous les modules ont besoin sans qu'aucun module ne les possède.
C'est le seul paquet métier que tous les modules importent ; il ne connaît aucun module.

## Ce qui va ici

| Fichier | Contenu |
|---|---|
| [`transactor.go`](transactor.go) | `Transactor` : exécute une fonction dans une transaction ; implémenté par `database.DB` |
| [`audit.go`](audit.go) | `AuditEvent` et `AuditRecorder` : le port du journal d'audit ; implémenté par le module audit |
| [`events.go`](events.go) | `Event`, `Publisher`, `Handler` et `Bus`, le bus d'événements synchrone ; `Subscribe[E]` abonne un gestionnaire typé |
| [`kerneltest/`](kerneltest/) | Kit de test : `Tx`, `AuditRecorder` et `Publisher`, doublures écrites à la main pour les tests unitaires de tous les modules |

## Ce qui n'y va pas

- Un type métier : il appartient à un module, et se partage par le `contract/` de ce module.
- Une implémentation qui touche la base ou le réseau : elle va dans `infrastructure/` ou dans un
  module (le journal d'audit est le module `audit`).
- Un utilitaire sans lien avec les modules → [`utils/`](../utils/).

Gardez ce paquet petit : chaque type ajouté ici devient une dépendance de tous les modules.

## Dépendances

`kernel/` (et `kerneltest/`) n'importe que `utils/apperr`, jamais `net/http`, `database/sql`, pgx,
go-redis ni chi. Vérifié par `internal/archtest`. `kerneltest` est un kit de test : seuls des fichiers
`*_test.go` l'importent.

## Le bus d'événements

```go
bus := kernel.NewBus()                                  // dans internal/app/modules.go
kernel.Subscribe(bus, invoices.OnProjectDeleted)        // func(ctx, contract.ProjectDeleted) error
err := s.events.Publish(ctx, contract.ProjectDeleted{…}) // dans un service, dans sa transaction
```

- `Publish` appelle les gestionnaires dans l'ordre d'abonnement, dans la goroutine et le contexte de
  l'appelant : appelé dans `WithinTx`, un gestionnaire écrit dans la même transaction.
- La première erreur arrête la distribution et remonte à l'appelant, qui annule sa transaction.
- Sans abonné, `Publish` ne fait rien.
- Les abonnements se déclarent au câblage, dans `internal/app/modules.go`, avant la première requête.

Le bus ne convient pas aux traitements lents ou qui appellent un système externe (e-mail, webhook) :
ils retiendraient la transaction, et un échec annulerait l'opération. Ces cas demandent une table
outbox écrite dans la transaction et relue par un worker (voir
[docs/architecture.md](../../docs/architecture.md#communication-entre-modules)).

## Tester

```bash
go test ./internal/kernel/...
```
