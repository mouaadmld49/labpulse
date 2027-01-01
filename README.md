# LabPulse

Surveillance et maintenance des salles informatiques, sur le réseau local et sans Internet.

Aujourd'hui (phase 8, essai réel) : comptes, agent pour Windows et Linux, carte des salles en direct, historique, alertes, signalement par QR code, tickets, mode examen, rapports PDF et Excel. Pour installer une école sans Internet : [sous Windows](docs/INSTALL-WINDOWS.md), ou [sous Linux](docs/INSTALL.md). Pour s'en servir : [docs/GUIDE.md](docs/GUIDE.md). Voir [docs/PLAN.md](docs/PLAN.md).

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

## Surveiller un vrai PC Windows

Cet essai surveille l'ordinateur où LabPulse est installé. Fabrique l'agent, puis copie-le dans tes téléchargements Windows (remplace `TON_NOM`) :

```bash
make agent
```

```bash
cp bin/windows/labpulse-agent.exe /mnt/c/Users/TON_NOM/Downloads/
```

Dans LabPulse, ajoute une salle (par exemple le code `S1`), puis va dans **À placer > Installer l'agent** et crée une clé.

Ouvre PowerShell **en tant qu'administrateur**, va dans le dossier, puis colle la commande `install` affichée par LabPulse :

```powershell
cd $HOME\Downloads
```

Windows peut avertir que le programme est inconnu : il n'est pas encore signé. Après 10 secondes, le poste apparaît dans **À placer**. Donne-lui un code, comme `S1-PC01` : il prend une place dans la salle.

Pour tout enlever, dans le même PowerShell :

```powershell
.\labpulse-agent.exe uninstall
```

Pour surveiller un **autre** PC, le serveur doit être joignable par le réseau : voir `docs/INSTALL.md`.

## Essayer avec de faux postes

Crée d'abord les salles `SIM1` à `SIM4` dans LabPulse, puis :

```bash
make simulate n=100 scenario=all duration=5m
```

Scénarios : `normal`, `overheat` (surchauffe), `memory` (mémoire saturée), `disk-full` (disque qui se remplit), `smart-failure` (disque en panne), `hardware-change` (disque remplacé), `room-outage` (coupure de la salle 1 puis retour), `wrong-clock` (horloge fausse), `all`.

Pour voir les alertes : la salle doit être ouverte à l'heure de l'essai (bouton **Alertes et horaires** de la salle). La surchauffe et la mémoire demandent une dizaine de minutes, comme en vrai. `hardware-change` compare avec un essai précédent : lance d'abord `normal` une minute.

## Essayer un QR code avec un téléphone

Le téléphone doit être sur le **même Wi-Fi** que l'ordinateur. `localhost` ne marche que sur l'ordinateur lui-même : il faut donner l'adresse de ton PC.

1. Dans PowerShell, tape `ipconfig` et note l'« Adresse IPv4 », par exemple `192.168.1.20`.
2. Dans le fichier `.env`, remplace `LABPULSE_HOST=localhost` par `LABPULSE_HOST=192.168.1.20`.
3. Relance `make dev`. Si Windows demande une autorisation réseau, accepte pour les réseaux privés.
4. Ouvre une salle, puis **Étiquettes QR**. Scanne un code à l'écran avec le téléphone.

Si la page ne s'ouvre pas : le Wi-Fi « invité » isole souvent les téléphones, et le pare-feu de Windows peut bloquer le port 8480.

**Avant d'imprimer toutes les étiquettes**, réserve une adresse fixe pour le serveur dans ta box ou ton routeur. Si l'adresse change, il faut tout réimprimer.

## Compte bloqué

Téléphone et codes de secours perdus :

```bash
docker compose --env-file .env -f deploy/compose.yaml exec server /server reset-totp -email toi@ecole.ma
```

## Développer

`make` affiche les commandes. Les tests demandent aussi Go 1.27 et Node 22.22 ou plus récent. Sans le programme [Typst](https://github.com/typst/typst/releases), le test des PDF est ignoré sur ton ordinateur ; la CI le fait toujours.
