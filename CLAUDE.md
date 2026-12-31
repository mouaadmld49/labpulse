# LabPulse : règles du projet

Surveillance et maintenance de salles informatiques, sur réseau local, sans Internet.
Avancement et décisions : `docs/PLAN.md`. Le lire avant de commencer une tâche.

## Façon de travailler
- Une phase à la fois, une branche par phase, petits commits. S'arrêter à la fin de chaque phase et attendre l'accord.
- La solution la plus simple qui respecte le cahier des charges est la bonne.
- Ne jamais dire qu'une chose fonctionne sans l'avoir exécutée. Si elle n'est pas testable ici (service Windows, vrai PC, téléphone), le dire et fournir la procédure de test.
- Test en échec : corriger la cause, ne pas supprimer le test.
- Bloqué après deux essais : expliquer et proposer deux options.
- Demander avant : dépendance importante, changement d'architecture, suppression de données.
- Vérifier la dernière version stable dans la documentation officielle avant d'ajouter un outil.
- Pas de code factice, pas de `TODO` caché, pas de fausses données hors de `cmd/simulator`.
- Expliquer les choix en français simple : le propriétaire du projet est considéré comme débutant.

## Interdits
- Prise de contrôle à distance, ou exécution de commandes sur les postes depuis le serveur.
- Surveillance des personnes. L'agent n'envoie jamais : utilisateur connecté, programmes, sites, frappes, captures, noms de fichiers, nom Windows du poste.
- Kubernetes, Kafka, Redis, microservices, apprentissage automatique.
- Pilote noyau pour lire la température.
- Secret dans le dépôt. Clé privée de signature de l'agent sur le serveur.

## Architecture
- Monolithe modulaire en Go. L'agent appelle le serveur, jamais l'inverse.
- Module serveur : `domain.go`, `service.go`, `repository.go`, `http.go` et tests.
- `domain.go` n'importe ni HTTP ni SQL. Les algorithmes sont des fonctions pures.
- Un module ne lit pas les tables d'un autre : il passe par son interface Go. Les clés étrangères entre modules sont permises.
- Événement durable : table `outbox`, dans la même transaction.
- Heure : interface `Clock`, jamais `time.Now()` dans le domaine.
- Droits vérifiés côté serveur sur chaque route.
- `api/openapi.yaml` est la source du client TypeScript. Compatibilité avec l'agent de la version précédente.

## Conventions
- Code et commentaires en anglais. Documentation utilisateur en français.
- UUID v7, `timestamptz` en UTC. Horaires des salles évalués en `Africa/Casablanca`.
- Nouveau champ envoyé par l'agent : décision de vie privée. Mettre à jour la liste de `protocol_test.go` et `docs/PRIVACY.md`.
- Mesure absente : `NULL`, affichée « non disponible », jamais 0.
- Erreurs HTTP au format RFC 9457. Pagination par curseur.
- Interface : textes dans `web/src/i18n` (fr et ar), propriétés CSS logiques (`ms-`, `pe-`, pas `ml-`, `pr-`). Quatre situations par écran : chargement, vide, erreur, données.
- Tests SQL sur un vrai PostgreSQL (Testcontainers), pas de base simulée.

## Commandes
`make` seul affiche la liste.
- `make dev` : lance base, serveur et interface sur https://localhost:8443
- `make test` : tests Go (Docker nécessaire) et web
- `make e2e` : parcours complets dans un navigateur, sur une installation temporaire
- `make lint` : format et analyse
- `make generate` : après un changement de `queries.sql`, des migrations ou de `api/openapi.yaml`
- `make build` : programmes Linux et Windows dans `bin/`
- `make agent`, `make key`, `make devices` : fabriquer l'agent, donner une clé d'installation, voir les postes
- `make kit` : prépare la clé USB avec des questions simples
- `make signing-key` (une seule fois), `make package ubuntu=26.04` : clé de signature, clé USB d'installation
- `make simulate n=100 scenario=all duration=10m` : faux postes. Scénarios dans `cmd/simulator`
