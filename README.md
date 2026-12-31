# LabPulse

Surveillance et maintenance des salles informatiques, sur le réseau local et sans Internet.

Aujourd'hui (phase 1) : connexion, double authentification et gestion des comptes, en français et en arabe. La surveillance des postes arrive en phase 2. Voir [docs/PLAN.md](docs/PLAN.md).

## Essayer sur ton ordinateur

Il faut Windows 11 avec WSL2 (Ubuntu) et Docker Desktop lancé. Dans Docker Desktop, active *Settings > Resources > WSL integration* pour Ubuntu.

Dans le terminal Ubuntu, installe `make` une seule fois :

```bash
sudo apt install make
```

Puis, dans le dossier du projet :

```bash
make dev
```

Le premier lancement demande Internet et prend quelques minutes. Crée ensuite ton compte :

```bash
make admin email=toi@ecole.ma name="Ton nom"
```

Ouvre <https://localhost:8443>. Le navigateur affiche un avertissement, car le certificat est créé par ton propre ordinateur. Ici, tu peux continuer. À la première connexion, prépare une application d'authentification sur ton téléphone.

Pour arrêter sans perdre les données :

```bash
make stop
```

Le fichier `.env` contient les secrets. Garde-le : sans lui, les données ne sont plus utilisables.

## Compte bloqué

Téléphone et codes de secours perdus :

```bash
docker compose --env-file .env -f deploy/compose.yaml exec server /server reset-totp -email toi@ecole.ma
```

## Développer

`make` affiche les commandes. Les tests demandent aussi Go 1.27 et Node 22.22 ou plus récent.
