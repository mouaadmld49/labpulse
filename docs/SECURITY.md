# Sécurité

À jour de la phase 7.

## En place

| Risque | Protection |
|---|---|
| Vol de la base | Mots de passe en Argon2id (64 Mio, 3 passages), jetons de session et codes de secours hachés, secrets TOTP chiffrés (AES-256-GCM) avec une clé hors de la base |
| Essais de mots de passe | Sur 15 min : 5 essais par adresse et compte, 20 par compte, 50 par adresse. 5 essais pour les codes |
| Découverte des comptes | Même réponse et même calcul pour un compte inconnu, désactivé ou un mauvais mot de passe |
| Vol de session | Cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Strict`. Fin après 12 h, ou 2 h sans activité |
| Requête d'un autre site (CSRF) | Contrôle de `Sec-Fetch-Site` et `Origin` par la bibliothèque standard de Go |
| Code TOTP intercepté | Un code ne sert qu'une fois |
| Administrateur sans second facteur | Aucun accès avant son activation |
| Script injecté | Content-Security-Policy, aucun script extérieur |
| Faux agent | Clé d'installation de 24 h à usages limités, puis un secret par poste, haché en base et révocable (`make revoke code=S1-PC07`) |
| Faux serveur | L'agent n'accepte que l'autorité de certification dont l'empreinte est dans la clé d'installation |
| Serveur compromis | L'agent n'ouvre aucun port et n'exécute aucune commande reçue. Le serveur ne peut changer que six réglages, bornés par l'agent |
| Vol du secret sur le poste | Dossier lisible par les seuls administrateurs |
| Poste copié avec son identité | Détecté : les deux agents alternent. Remarque dans `make devices` |

### Page du QR code

C'est la seule page ouverte sans compte.

| Risque | Protection |
|---|---|
| Deviner le code d'un autre poste | Code aléatoire de 80 bits |
| Remplir la base | Sur 10 min : 8 signalements par poste, 40 par adresse, 200 en tout. Dix photos par ticket |
| Fichier piégé | Type vérifié sur le contenu, dimensions limitées avant lecture, image refaite à partir des pixels |
| Lieu ou auteur dans la photo | Toutes les métadonnées disparaissent |
| Accéder au reste de LabPulse | Le port HTTP ne sert que `/r/…`. La page ne montre que le code du poste |

**Deux cas d'installation**

- **Sans nom de domaine :** la page est en HTTP simple, sur le port 8480, car les téléphones ne connaissent pas notre certificat. Quelqu'un sur le même Wi-Fi peut donc lire un signalement pendant son envoi. Il ne contient aucun mot de passe, et le nom est facultatif.
- **Avec un nom de domaine et un certificat public :** régler `LABPULSE_QR_URL` sur l'adresse en `https`, avant d'imprimer les étiquettes. Voir `INSTALL.md`, partie 4.

### Accès du personnel

Un technicien ne voit que ses salles : l'API répond « introuvable » pour les autres, et le flux en direct ne les envoie pas.

Désactiver un compte, changer son rôle ou son mot de passe ferme ses sessions. Un administrateur ne peut pas le faire sur lui-même : il en reste donc toujours un.

## Si le serveur est compromis

Quelqu'un contrôle le serveur. Que peut-il faire ?

| Il peut | Il ne peut pas |
|---|---|
| Lire et modifier toutes les données de LabPulse : salles, mesures, tickets, noms et adresses du personnel | Exécuter une commande sur un poste : l'agent n'en accepte aucune |
| Voir les mots de passe tapés pendant qu'il contrôle le serveur | Lire les anciens mots de passe : seule leur empreinte est gardée |
| Arrêter la surveillance, ou afficher de faux états | Se connecter à un poste : l'agent n'ouvre aucun port |
| Changer les six réglages des agents, dans des limites fixées par l'agent | Faire envoyer à l'agent des fichiers, des noms ou des programmes : il ne sait pas les lire |
| Lire les sauvegardes et le code de récupération présents sur ce serveur | Modifier la sauvegarde d'un disque débranché |

**Programmes de l'agent.** Chaque agent vérifie une signature Ed25519 avant de remplacer son programme. La clé qui signe reste chez le développeur : le serveur ne peut que transmettre un fichier déjà signé. L'agent refuse une version égale ou plus ancienne, même bien signée. Sans clé publique dans le programme, il refuse tout. Le vol de cette clé est donc le risque le plus grave : elle ne doit jamais être sur un serveur.

**Que faire :** débrancher le serveur du réseau, garder son disque, installer une machine neuve, remettre une sauvegarde d'avant l'attaque, changer tous les mots de passe et les seconds facteurs, puis réinstaller les agents avec de nouvelles clés.

## Serveur sous Windows

- PostgreSQL et LabPulse tournent avec deux comptes limités, jamais administrateurs.
- La base n'écoute que sur le PC lui-même. Le pare-feu n'ouvre que les ports 80 et 443, pour Caddy seulement.
- Les dossiers de données sont fermés aux autres utilisateurs du PC. Un administrateur de ce PC peut tout lire.
- Le PC serveur doit recevoir les mises à jour de Windows et ne pas servir aux élèves.

## Sauvegardes

- Chiffrées (AES-256, clé dérivée du code de récupération). Le disque externe perdu ne donne donc rien.
- Le code de récupération est aussi sur le serveur, lisible par son seul administrateur.
- Chaque copie est relue et comparée après l'écriture. Une panne s'affiche à l'écran.
- Un disque toujours branché peut être effacé avec le serveur. Deux disques, échangés chaque semaine, protègent mieux.

## Limites connues

- Les limites d'essais sont en mémoire : un redémarrage du serveur les efface.
- Quelqu'un du réseau peut bloquer un compte 15 minutes en multipliant les essais.
- Avec Docker Desktop, le serveur peut voir la même adresse pour tous les visiteurs. La limite par adresse est alors commune.
- L'administrateur choisit le premier mot de passe d'une personne. Elle peut le changer ensuite, mais rien ne l'y oblige.
- Une page ouverte compte comme une activité : la session dure alors 12 h au lieu de 2 h. Il faut se déconnecter sur un PC partagé.
- Un administrateur d'un PC peut lire le secret de ce PC et envoyer de fausses mesures, pour ce poste seulement.
- L'agent n'est pas encore signé par un certificat reconnu : Windows peut afficher un avertissement.
- Sans nom de domaine, le navigateur affiche un avertissement tant que notre autorité n'est pas ajoutée au PC.
- La clé `LABPULSE_SECRET_KEY` est dans `.env`, lisible par l'administrateur de la machine.
- La clé d'installation d'un script de stratégie de groupe est lisible par tous les comptes du domaine. Elle ne permet que d'ajouter de faux postes, pendant 24 h et dans la limite du nombre choisi.
