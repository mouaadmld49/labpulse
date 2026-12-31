# LabPulse

Surveillance et maintenance des salles informatiques, sur le réseau local et sans Internet.

Aujourd'hui (phase 2) : comptes et connexion, agent pour Windows et Linux, enregistrement des mesures. Les postes se voient avec `make devices` ; la carte des salles arrive en phase 3. Voir [docs/PLAN.md](docs/PLAN.md).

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

Demande une clé d'installation :

```bash
make key
```

Ouvre PowerShell **en tant qu'administrateur**, va dans le dossier, puis colle la commande `install` affichée par `make key` :

```powershell
cd $HOME\Downloads
```

Windows peut avertir que le programme est inconnu : il n'est pas encore signé. Après 10 secondes, le poste apparaît :

```bash
make devices
```

Pour tout enlever, dans le même PowerShell :

```powershell
.\labpulse-agent.exe uninstall
```

Pour surveiller un **autre** PC, le serveur doit être joignable par le réseau : ce sera traité dans `INSTALL.md`, en phase 7.

## Essayer avec de faux postes

```bash
make simulate n=100 scenario=all duration=5m
```

Scénarios : `normal`, `overheat` (surchauffe), `disk-full` (disque qui se remplit), `smart-failure` (disque en panne), `room-outage` (coupure de la salle 1 puis retour), `wrong-clock` (horloge fausse), `all`.

## Compte bloqué

Téléphone et codes de secours perdus :

```bash
docker compose --env-file .env -f deploy/compose.yaml exec server /server reset-totp -email toi@ecole.ma
```

## Développer

`make` affiche les commandes. Les tests demandent aussi Go 1.27 et Node 22.22 ou plus récent.
