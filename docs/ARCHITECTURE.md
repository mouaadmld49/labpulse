# Architecture

Un seul serveur Go, découpé en modules. Les raisons des choix sont dans [adr/](adr/).

```
Navigateur ───── HTTPS ──┐
                         ├──► Caddy (web) ──► Serveur Go (server) ──► PostgreSQL (db)
Agent sur un PC ─ HTTPS ─┘      └── fichiers de l'interface
```

Seul Caddy a des ports ouverts : 8443 en HTTPS pour tout, et 8480 en HTTP pour la page du QR code uniquement. La base est sur un réseau Docker sans accès extérieur.

## Modules présents

| Dossier | Rôle |
|---|---|
| `internal/server/platform` | Configuration, base, transactions, horloge, erreurs HTTP, limite de débit |
| `internal/server/audit` | Écrit le journal d'audit |
| `internal/server/auth` | Comptes, sessions, double authentification, rôles |
| `internal/server/devices` | Salles et plans, postes, clés d'installation, présence, inventaires, états en direct |
| `internal/server/ingest` | Mesures : réception, résumés par heure, courbes, suppression des anciennes |
| `internal/server/alerts` | Règles d'alerte (`algorithms.go`), incidents de salle, score de santé, réglages par salle |
| `internal/server/tickets` | Page du QR code, tickets, photos, effacement des données des visiteurs |
| `internal/server/exam` | Examens annoncés, contrôle « prêt » d'une salle |
| `internal/server/reports` | Rapports à l'écran, en PDF et en Excel |
| `internal/server/updates` | Transmet les agents signés, sans pouvoir en fabriquer |
| `cmd/labpulse`, `internal/winserver` | Serveur sous Windows : installation, services, sauvegardes |
| `cmd/key`, `internal/signing` | Clé de signature, sur le PC du propriétaire seulement |
| `cmd/setup` | Assistant d'installation : pose les questions et lance les programmes de la clé USB |
| `cmd/release` | Signe les agents, sur l'ordinateur du développeur seulement |
| `deploy/server` | Installation d'une école : `install.sh`, commande `labpulse`, sauvegardes |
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

## Alertes

Les règles de calcul sont dans `internal/server/alerts/algorithms.go`, sans base ni réseau. Le moteur (`engine.go`) lit les données par les interfaces des modules `devices` et `ingest`, puis ouvre ou ferme les alertes ([ADR 7](adr/0007-alertes-recalculees.md)). Chaque changement est annoncé par la table `outbox` ([ADR 8](adr/0008-outbox.md)).

Ajouter une règle : son nom et ses valeurs par défaut dans `domain.go`, son calcul dans `algorithms.go` avec ses tests, son appel dans `engine.go`, puis l'énumération d'`openapi.yaml` et les textes français et arabes.

## Tickets

Un signalement crée un ticket, ou rejoint celui déjà ouvert pour le même problème sur le même poste. Un index unique le garantit, même si deux élèves envoient au même instant. L'historique (`ticket_events`) n'accepte que des ajouts : la base refuse toute modification.

Le code QR est un texte aléatoire de 80 bits. Il suit la place : quand un PC est remplacé, le nouveau reprend le code, et l'étiquette collée reste valable.

## Examens et rapports

La règle « prêt » est dans `exam/domain.go` : une seule fonction, sans base ni réseau. `internal/server/situation.go` lui apporte ce que les autres modules savent de la salle.

Un examen proche ne modifie pas les tickets. Leur priorité est relevée au moment de l'affichage, et revient seule à la normale après l'examen.

Les rapports : [ADR 11](adr/0011-rapports-typst.md). Ils ne contiennent aucun nom de personne, ni visiteur, ni technicien.

## États en direct

Toutes les 2 s, le serveur calcule l'état de chaque poste et compare avec le résultat précédent. Seules les différences partent vers les navigateurs, par SSE ([ADR 6](adr/0006-etats-en-direct.md)).

Le navigateur lit d'abord toutes les salles (`GET /rooms`), puis applique les changements reçus (`web/src/lib/live.ts`). Après une coupure, il relit tout. Un signal toutes les 15 s lui permet de distinguer une salle calme d'une connexion perdue : dans ce cas, un bandeau donne l'heure des dernières informations.

Un poste passe à « injoignable » après 30 s de silence, donc 32 s environ à l'écran. Pendant les 2 min qui suivent un démarrage du serveur, les postes qui étaient en ligne gardent cet état, le temps de revenir.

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
