# 4. Écritures groupées dans une seule transaction

**Décision.** Le serveur réunit les messages reçus dans la même fraction de seconde (25 à 50 ms) et les écrit dans une seule transaction PostgreSQL. L'agent reçoit sa réponse seulement après l'écriture.

**Raison.** 1 000 postes envoient plus de 100 messages par seconde. Une transaction par message fatiguerait un disque simple. Répondre avant l'écriture pourrait perdre des mesures lors d'une coupure de courant.

**Conséquence.** Chaque réponse attend quelques dizaines de millisecondes de plus. Si un groupe échoue, chaque message est rejoué seul, pour qu'une erreur ne touche pas les autres postes.
