# 13. Serveur sous Windows, sans Docker

**Contexte.** Le propriétaire du projet et les écoles visées travaillent sous Windows. Docker Desktop y demande WSL, parfois une licence, et une session ouverte.

**Décision.** Le même serveur Go tourne directement sous Windows. Deux services : `LabPulseDB` (PostgreSQL 19, compte NetworkService) et `LabPulseServer` (compte LocalService), qui surveille `server.exe` et `caddy.exe`. Aucun des deux n'a les droits d'administrateur. Le `Caddyfile`, la base et l'interface sont les mêmes que sous Linux.

**Programmes joints.** Caddy et Typst viennent de leurs auteurs. PostgreSQL vient du projet `theseus-rs/postgresql-binaries`, car nous voulons une archive simple à vérifier. Chaque archive est contrôlée par son empreinte. Les bibliothèques Microsoft nécessaires sont jointes.

**Sauvegardes.** Format propre à Windows : AES-256-GCM, clé tirée du code de récupération par Argon2id. Une sauvegarde faite sous Linux ne se lit pas sous Windows, et inversement.

**Conséquence.** Windows est l'installation conseillée. L'installation Linux existe toujours et reste testée. Changer de version majeure de PostgreSQL demandera une migration à écrire.
