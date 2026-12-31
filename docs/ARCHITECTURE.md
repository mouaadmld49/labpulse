# Architecture

Un seul serveur Go, découpé en modules. Les raisons des choix sont dans [adr/](adr/).

```
Navigateur ── HTTPS ──► Caddy (web) ──► Serveur Go (server) ──► PostgreSQL (db)
                          └── fichiers de l'interface
```

Seul Caddy a un port ouvert. La base est sur un réseau Docker sans accès extérieur.

## Modules présents

| Dossier | Rôle |
|---|---|
| `internal/server/platform` | Configuration, base, transactions, horloge, erreurs HTTP, limite de débit |
| `internal/server/audit` | Écrit le journal d'audit |
| `internal/server/auth` | Comptes, sessions, double authentification, rôles |
| `internal/server` | Assemble les modules |

## Règles pratiques

- **Transaction commune.** `platform.DB.InTx` place la transaction dans le contexte. Un module peut appeler un autre module dans la même transaction, sans voir ses tables.
- **Droits.** `auth.HTTP.Require(permission)` protège une route. Les droits sont donnés uniquement dans `rolePermissions`. Un test parcourt toutes les routes et échoue si l'une répond à un visiteur sans être déclarée publique.
- **Contrat.** `api/openapi.yaml` est écrit à la main. Le client TypeScript en est généré. Les tests comparent les routes et chaque réponse du serveur à ce fichier.
- **Migrations.** Elles sont dans le programme et s'appliquent à son démarrage. Une migration déjà livrée ne se modifie pas.

## Ajouter une route

1. La décrire dans `api/openapi.yaml`, puis `make generate`.
2. L'ajouter dans `http.go` du module, derrière `Require`.
3. Écrire son test, y compris le refus pour les autres rôles.
