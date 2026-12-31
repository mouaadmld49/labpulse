# Essai de l'agent sur un vrai PC Windows

Ces points ne peuvent pas être vérifiés sans un vrai PC. Installe d'abord l'agent en suivant le `README.md`. Durée : environ 20 minutes.

Pour chaque ligne, regarde la page du poste dans LabPulse.

| # | Action | Résultat attendu |
|---|---|---|
| 1 | `.\labpulse-agent.exe status` dans PowerShell administrateur | CPU, RAM et disques corrects. Carte mère, processeur, mémoire, disques et carte graphique reconnus. Température : une valeur ou « non disponible », jamais 0 |
| 2 | Gestionnaire des tâches, onglet Détails, `labpulse-agent.exe` | Moins de 40 Mo de mémoire, CPU presque toujours à 0 |
| 3 | Mettre le PC en veille 1 minute | Voir la note ci-dessous |
| 4 | Menu Démarrer > Arrêter, attendre 1 minute, rallumer | Voir la note. Au retour, « En ligne » sans ouvrir de session Windows |
| 5 | Terminer `labpulse-agent.exe` dans le Gestionnaire des tâches | Il revient seul après 5 secondes |
| 6 | Ouvrir `C:\ProgramData\LabPulse` avec un compte **non** administrateur | Accès refusé |
| 7 | Débrancher le câble réseau (ou couper le Wi-Fi) | « Injoignable » à l'écran en moins de 45 secondes, puis « En ligne » au retour du réseau. Demande un serveur sur une autre machine |
| 8 | Brancher une clé USB, attendre 6 minutes | La clé n'est pas dans `status` |

**Note pour 3 et 4.** Si LabPulse tourne sur ce même PC, le serveur s'arrête aussi et ne peut rien enregistrer. L'annonce d'arrêt demande donc que le serveur soit sur une autre machine. Le point 4 est le plus important : il vérifie le « démarrage rapide » de Windows.

En cas de problème, envoie-moi le fichier `C:\ProgramData\LabPulse\agent.log`. Il contient l'adresse du serveur, mais aucun secret ni nom de personne.
