# Installer LabPulse dans une école, avec un serveur Linux

> **Sous Windows, le cas conseillé, lis plutôt [INSTALL-WINDOWS.md](INSTALL-WINDOWS.md).**

Compte une demi-journée pour une salle de 30 postes. Aucune connexion Internet n'est nécessaire dans l'école.

## Le plus simple : l'assistant

Un programme pose les questions une par une et fait le travail. Lis quand même la partie 1 : il faut une adresse IP fixe.

**1. Sur ton ordinateur**, deux possibilités.

*Sans rien installer, sous Windows :* sur la page GitHub du projet, ouvre **Actions > Clé USB d'installation**. Clique sur **Run workflow**, choisis la version d'Ubuntu du serveur et attends environ 5 minutes. Ouvre ensuite le résultat et télécharge `labpulse-cle-usb-…` en bas de la page. Décompresse ce fichier (clic droit, **Extraire tout**) sur la clé USB. Les agents de ce dossier ne se mettent pas à jour seuls : c'est suffisant pour un essai, pas pour une installation définitive.

*Avec Docker Desktop et WSL*, dans le dossier du projet :

```bash
make kit
```

Copie le dossier créé dans `dist/` sur une clé USB. Ce dossier permet les mises à jour automatiques.

**2. Sur le serveur Ubuntu**, ouvre un terminal dans ce dossier :

```bash
sudo sh installer.sh
```

Il règle l'heure, installe LabPulse, crée ton compte, choisit le disque des sauvegardes, crée la salle, puis écrit la clé des postes sur la clé USB. Quitte proprement la clé USB avant de la retirer.

**3. Sur chaque PC Windows**, branche la clé USB et double-clique sur **Installer-LabPulse.exe**. Réponds **Oui** à Windows, puis accepte le nom proposé : `S1-PC01`, `S1-PC02`…

Windows peut afficher « Windows a protégé votre ordinateur », car le programme n'est pas signé par un certificat payant. Clique sur **Informations complémentaires**, puis **Exécuter quand même**.

- Une étape a échoué ? Corrige le problème et relance : ce qui est déjà fait est conservé.
- La clé des postes fonctionne 24 heures. Le lendemain, relance l'assistant du serveur pour en créer une autre.
- Relancé sur un PC déjà installé, l'assistant peut montrer son état ou supprimer l'agent.
- Garde la clé USB avec toi : pendant ces 24 heures, elle permet d'ajouter des postes.

Le reste de ce guide explique chaque étape à la main, et les cas particuliers : nom de domaine, stratégie de groupe, restauration.

## 1. Avant de venir

**Le serveur :** un PC allumé pendant les heures d'ouverture, avec Ubuntu Server 26.04 (ou 24.04), 4 Go de mémoire, 50 Go de disque libre, branché au réseau par câble. Il ne doit servir qu'à cela.

**Le disque des sauvegardes :** un disque ou une clé USB de 32 Go au moins, déjà formaté.

**La clé USB d'installation :** sur ton ordinateur, avec Docker et Internet :

```bash
make package ubuntu=26.04
```

Copie le dossier créé dans `dist/` sur la clé. La version d'Ubuntu doit être celle du serveur.

**À demander à l'école :**

1. une **adresse IP fixe** pour le serveur (réservation DHCP). Elle est imprimée sur les étiquettes QR : la changer oblige à les réimprimer et à réinstaller les agents ;
2. que les téléphones du Wi-Fi puissent joindre cette adresse ;
3. un compte administrateur des PC, ou l'accès aux stratégies de groupe.

## 2. Le serveur

Contrôle l'heure. Une heure fausse empêche la connexion des utilisateurs :

```bash
timedatectl
```

Si elle est fausse et que le serveur n'a pas Internet :

```bash
sudo timedatectl set-ntp false
```

```bash
sudo timedatectl set-time "2027-01-15 09:30:00"
```

Ouvre un terminal dans le dossier de la clé USB, puis lance, avec l'adresse fixe du serveur :

```bash
sudo sh install.sh 192.168.1.10
```

**Écris sur papier le code de récupération affiché à la fin.** Sans lui, une sauvegarde ne peut pas être relue sur une autre machine.

Crée ton compte. Le mot de passe est demandé ensuite :

```bash
sudo labpulse admin toi@ecole.ma "Ton nom"
```

## 3. Les sauvegardes

Branche le disque externe et cherche son nom :

```bash
sudo labpulse backup-disk
```

Puis choisis sa partition. Le disque n'est pas formaté, ses fichiers restent :

```bash
sudo labpulse backup-disk /dev/sdb1
```

Une sauvegarde est faite tout de suite, puis chaque jour à 12 h 30. Les 30 dernières sont gardées sur le disque. Si elles s'arrêtent, un bandeau avertit l'administrateur dans LabPulse.

### Remettre une sauvegarde

Sur un serveur neuf, refais d'abord l'étape 2 avec **la même adresse**. Puis :

```bash
sudo labpulse restore /chemin/labpulse-2027-01-15-123000.backup
```

Le code de récupération est demandé. Les agents et les étiquettes continuent de marcher.

**Fais cet essai une fois**, sur une autre machine, avant de compter sur tes sauvegardes.

## 4. Le certificat

Choisis **avant** d'installer les agents.

**Sans nom de domaine (cas normal).** Rien à faire. Le navigateur affiche un avertissement au premier accès. Pour l'enlever sur les PC du personnel, télécharge `https://ADRESSE/ca.crt` et ajoute-le aux « Autorités de certification racines de confiance » de Windows. Ne le fais que pour ces PC.

**Avec un nom de domaine.** L'école possède un domaine, par exemple `labpulse.ecole.ma`, dont l'adresse mène au serveur sur le réseau local. Installe avec ce nom :

```bash
sudo sh install.sh labpulse.ecole.ma
```

Puis donne le certificat complet et sa clé :

```bash
sudo labpulse certificate fullchain.pem privkey.pem
```

LabPulse ne renouvelle pas ce certificat. Relance la même commande avec le nouveau avant sa date de fin. `sudo labpulse status` prévient trois semaines avant.

## 5. Les postes

Crée la salle, puis une clé d'installation, valable 24 heures :

```bash
sudo labpulse room S1 "Salle informatique 1"
```

```bash
sudo labpulse key 30
```

Les programmes sont dans le dossier `agents/` de la clé USB.

**Un seul PC Windows.** Dans PowerShell, en tant qu'administrateur :

```powershell
.\labpulse-agent.exe install -server https://192.168.1.10 -key CLÉ -code S1-PC07
```

**Toute une salle, par stratégie de groupe.**

1. Dans `installer-gpo.cmd`, remplace `ADRESSE` et `CLE`.
2. Crée une stratégie pour les PC de la salle : Configuration ordinateur > Paramètres Windows > Scripts > Démarrage.
3. Copie `labpulse-agent.exe` et `installer-gpo.cmd` dans le dossier de ce script, puis ajoute le script.
4. Redémarre les PC. Le résultat est dans `C:\ProgramData\LabPulse\install.log`.
5. Le lendemain, la clé ne marche plus : les PC déjà installés continuent, les absents demandent une nouvelle clé.

Les postes apparaissent dans **À placer**, avec un code court. Ce code s'affiche aussi sur le PC avec `labpulse-agent.exe status`.

**Un PC Linux (Ubuntu ou Debian).**

```bash
sudo dpkg -i labpulse-agent_*_amd64.deb
```

```bash
sudo /usr/lib/labpulse-agent/labpulse-agent install -server https://192.168.1.10 -key CLÉ
```

## 6. Contrôle avant de partir

- [ ] Tous les postes sont en ligne sur la carte.
- [ ] Un PC débranché devient « Injoignable » en moins de 45 secondes.
- [ ] Une étiquette QR s'ouvre sur un téléphone du Wi-Fi.
- [ ] `sudo labpulse status` montre une sauvegarde sur le disque externe.
- [ ] Le serveur redémarre seul : éteins-le, rallume-le, attends deux minutes.
- [ ] Le code de récupération est sur papier, chez le responsable.
- [ ] L'affiche d'information est dans la salle : `affiche/affiche-information.pdf`.

## Mettre à jour

**Le serveur :** apporte une nouvelle clé USB et relance `sudo sh install.sh`. Une sauvegarde est faite avant, les données restent.

**Les agents :** ils se mettent à jour seuls, en quelques minutes, après la mise à jour du serveur. Chaque agent vérifie la signature du programme. Si la nouvelle version ne joint pas le serveur en cinq démarrages, l'ancienne revient.

Cela demande une clé de signature, à créer **une seule fois, avant la première installation**, sur ton ordinateur :

```bash
make signing-key
```

- La partie publique est enregistrée dans le projet : ajoute-la à Git.
- La partie privée reste dans `~/.labpulse/signing.key`. Copie-la sur une clé USB rangée en lieu sûr. Ne la mets ni sur un serveur, ni dans Git.
- Clé perdue : les agents installés ne pourront plus se mettre à jour seuls. Clé volée : quelqu'un qui contrôle aussi un serveur pourrait installer un faux agent.

Pour une nouvelle version, change le numéro dans `VERSION` avant `make package`.

Sans clé de signature, remplace `labpulse-agent.exe` dans la stratégie de groupe. Un programme plus ancien n'est jamais remis.

## Téléphone perdu (second facteur)

```bash
sudo labpulse reset-totp toi@ecole.ma
```
