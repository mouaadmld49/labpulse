# 6. États en direct par comparaison toutes les 2 secondes

**Décision.** Une seule tâche relit la présence des postes toutes les 2 s et publie les différences à tous les navigateurs.

**Raison.** « Injoignable » est une absence de message : aucun événement ne l'annonce, il faut donc vérifier régulièrement. Une seule requête suffit, quel que soit le nombre de navigateurs ouverts. Les changements faits par la ligne de commande sont vus aussi.

**Conséquence.** Jusqu'à 2 s de retard. Mesuré avec 1 000 postes et 20 navigateurs : 10 % d'un cœur pour le serveur, 20 Ko/s par navigateur.
