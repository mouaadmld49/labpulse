# Architecture

Un seul serveur Go, découpé en modules. Les raisons des choix sont dans [adr/](adr/).

```
Navigateur ───── HTTPS ──┐
                         ├──► Caddy (web) ──► Serveur Go (server) ──► PostgreSQL (db)
Agent sur un PC ─ HTTPS ─┘      └── fichiers de l'interface
```

Seul Caddy a un port ouvert. La base est sur un réseau Docker sans accès extérieur.

## Modules présents

| Dossier | Rôle |
|---|---|
| `internal/server/platform` | Configuration, base, transactions, horloge, erreurs HTTP, limite de débit |
| `internal/server/audit` | Écrit le journal d'audit |
| `internal/server/auth` | Comptes, sessions, double authentification, rôles |
| `internal/server/devices` | Salles, postes, clés d'installation, présence, inventaires |
| `internal/server/ingest` | Mesures : réception, résumés par heure, suppression des anciennes |
| `internal/server` | Assemble les modules et lance les tâches de fond |
| `internal/protocol` | Messages échangés entre l'agent et le serveur |
| `internal/agent` | L'agent : `collector` (mesures), `buffer` (file locale), `transport`, `service` |
| `cmd/simulator` | De vrais agents avec de fausses mesures |

## Trajet d'une mesure

1. L'agent lit le processeur, la mémoire et la température toutes les 10 s, et envoie un battement de cœur.
2. Chaque minute, il calcule un résumé et l'écrit dans sa file locale (24 h au plus).
3. Il envoie la file. En cas d'échec, il réessaie après une attente aléatoire de plus en plus longue, 5 min au plus.
4. Le serveur groupe les écritures ([ADR 4](adr/0004-ecritures-groupees.md)) puis répond. L'agent efface alors les minutes envoyées. Une minute reçue deux fois n'est enregistrée qu'une fois.
5. Quand une heure est finie, le serveur la résume. Une donnée en retard relance ce calcul.

L'heure d'une minute est fixée une seule fois, avec l'heure du serveur. Tant que l'agent n'a jamais joint le serveur, il garde ses minutes en mémoire.

## Clé d'installation

`LP1.<jeton>.<empreinte>` : le jeton autorise un nombre limité de postes pendant 24 h. L'empreinte est celle de l'autorité de certification du serveur. L'agent peut ainsi reconnaître le bon serveur dès le premier contact. Le poste reçoit ensuite son propre secret.

L'API des agents n'est pas dans `openapi.yaml` : l'agent et le serveur utilisent les mêmes types Go.

## Règles pratiques

- **Transaction commune.** `platform.DB.InTx` place la transaction dans le contexte. Un module peut appeler un autre module dans la même transaction, sans voir ses tables.
- **Droits.** `auth.HTTP.Require(permission)` protège une route. Les droits sont donnés uniquement dans `rolePermissions`. Un test parcourt toutes les routes et échoue si l'une répond à un visiteur sans être déclarée publique.
- **Contrat.** `api/openapi.yaml` est écrit à la main. Le client TypeScript en est généré. Les tests comparent les routes et chaque réponse du serveur à ce fichier.
- **Migrations.** Elles sont dans le programme et s'appliquent à son démarrage. Une migration déjà livrée ne se modifie pas.

## Ajouter une route

1. La décrire dans `api/openapi.yaml`, puis `make generate`.
2. L'ajouter dans `http.go` du module, derrière `Require`.
3. Écrire son test, y compris le refus pour les autres rôles.
