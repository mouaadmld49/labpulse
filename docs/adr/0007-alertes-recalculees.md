# 7. Alertes recalculées à partir de la base

**Décision.** Chaque minute, le moteur relit les dernières mesures de tous les postes et applique les règles. Il ne garde aucun compteur en mémoire. Les postes disparus sont vérifiés toutes les 10 s, et les prévisions de disque toutes les heures.

**Raison.** Un redémarrage du serveur ne fait rien oublier : « 95 % pendant 10 minutes » se lit dans la base. Les règles restent des fonctions pures, faciles à tester. Un index unique interdit deux alertes ouvertes pour le même poste et la même règle.

**Conséquence.** Une alerte peut arriver jusqu'à une minute plus tard. Mesuré avec une journée de 1 000 postes (un million de lignes) : 33 ms par minute, sans index supplémentaire.
