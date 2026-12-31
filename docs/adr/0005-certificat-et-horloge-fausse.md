# 5. Accepter le serveur même si l'horloge du poste est fausse

**Problème.** Un PC dont la pile est vide croit être en 2015. Pour lui, le certificat du serveur « n'est pas encore valable ». Il ne pourrait donc jamais se connecter, ni apprendre la bonne heure.

**Décision.** Avec l'autorité propre au serveur, l'agent vérifie la signature et l'adresse comme d'habitude. Si la date du poste est hors de la période du certificat, il juge le certificat à une date prise dans cette période.

**Risque accepté.** Quelqu'un qui volerait la clé d'un ancien certificat pourrait s'en servir plus longtemps. Il devrait déjà avoir accès au serveur. Le serveur n'a de toute façon aucun moyen de faire exécuter une commande par un agent.

**Limite.** Avec un certificat public, la vérification normale s'applique : l'horloge du poste doit être juste.
