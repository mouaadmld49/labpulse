# Guide d'utilisation de LabPulse

Ouvre l'adresse donnée par ton administrateur, puis connecte-toi avec ton e-mail et ton mot de passe. En haut de la page, tu peux passer en arabe ou en thème sombre.

## Qui fait quoi

| Rôle | Peut faire |
|---|---|
| **Technicien** | Voir ses salles, traiter les tickets, mettre un poste en maintenance, contrôler une salle avant un examen |
| **Responsable informatique** | Tout cela dans toutes les salles, et aussi : prendre en charge une alerte, confier un ticket, annoncer un examen, faire un rapport |
| **Direction** | Consulter les salles et les rapports, sans rien modifier |
| **Administrateur** | Tout, et aussi : salles, postes, réglages des alertes, comptes |

## Chaque matin : la page Salles

Chaque salle affiche l'état de ses postes. « Tout fonctionne normalement » : rien à faire.

| État | Ce que cela veut dire | Que faire |
|---|---|---|
| **En ligne** | Le poste fonctionne | Rien |
| **Éteint** | Le poste a été arrêté normalement | Rien |
| **Injoignable** | Le poste a disparu sans prévenir | Vérifier l'alimentation et le câble réseau |
| **En alerte** | Le poste marche, mais un problème est détecté | Ouvrir le poste et lire le conseil |
| **En maintenance** | Quelqu'un s'en occupe | Attendre |

Ouvre une salle pour voir son plan. Clique sur un poste pour voir ses mesures, ses disques, son matériel et ses anciennes pannes.

Si un bandeau dit « Connexion au serveur perdue », les états affichés sont anciens. Vérifie ton réseau, puis le serveur.

## Les alertes

La page **Alertes** montre les problèmes trouvés par LabPulse, avec un conseil. Une alerte se ferme seule quand le problème disparaît.

- **Critique :** à traiter le jour même. Une « panne annoncée sur un disque » veut dire : sauvegarder les données et remplacer le disque.
- **Moyenne :** à prévoir dans la semaine.
- **Incident de salle :** beaucoup de postes ont disparu ensemble. Vérifie d'abord le disjoncteur et le matériel réseau, pas les postes un par un.

**Je m'en occupe** indique aux autres que quelqu'un traite l'alerte.

## Signaler une panne avec le QR code

Aucun compte n'est nécessaire.

1. Connecte le téléphone au Wi-Fi de l'école.
2. Scanne l'étiquette collée sur le poste.
3. Choisis le problème. Le nom, le commentaire et la photo sont facultatifs.
4. Envoie.

Un ticket est créé. Si la même panne est déjà signalée, elle est ajoutée au ticket existant.

## Traiter un ticket

1. Page **Tickets** : les plus urgents sont en haut.
2. **Je le prends**, puis **Commencer** quand le travail démarre.
3. Ajoute un commentaire ou une photo si c'est utile. N'écris rien sur une personne : ces textes sont conservés.
4. **Fermer le ticket**, puis choisis **Panne réparée** ou **Pas de panne**. Ce choix compte : trois pannes réparées en 90 jours baissent le score de santé du poste.

Pendant une réparation, utilise **Mettre en maintenance** sur la page du poste, puis **Remettre en service** à la fin.

## Avant un examen

1. Quelques jours avant : page **Examens**, **Annoncer un examen** (responsable ou administrateur). À partir de 48 heures avant, les tickets de cette salle deviennent plus urgents.
2. La veille : allume tous les postes et attends deux minutes.
3. Choisis la salle, puis **Lancer le contrôle**. LabPulse affiche par exemple « Prêts : 27 sur 30 » et la liste des postes à régler.
4. Règle ces postes, puis **Refaire le contrôle**.

Le contrôle ne vérifie ni les logiciels de l'examen, ni Internet. Essaie-les toi-même.

## Les rapports

Page **Rapports** : choisis une période et une salle, puis télécharge en PDF ou en Excel, en français ou en arabe. Les rapports ne citent aucune personne.

## Pour l'administrateur

- **Ajouter une salle :** page Salles, **Ajouter une salle**. Son code, comme `S1`, commence le nom de tous ses postes.
- **Ajouter un poste :** page **À placer**, **Installer l'agent**. Voir `INSTALL-WINDOWS.md`.
- **Remplacer un PC :** installe l'agent sur le nouveau, puis donne-lui le code de l'ancien. L'étiquette QR reste valable.
- **Imprimer les étiquettes :** dans une salle, **Étiquettes QR**. Teste un seul code avant de tout imprimer.
- **Trop d'alertes :** dans une salle, **Alertes et horaires**. Règle d'abord les heures d'ouverture, puis les seuils.
- **Compte d'une personne qui part :** page **Comptes**, **Modifier**, **Désactiver ce compte**.
- **Bandeau sur les sauvegardes :** vérifie que le disque externe est branché, puis relance **Installer-LabPulse.exe** sur le serveur, à l'étape du disque.
