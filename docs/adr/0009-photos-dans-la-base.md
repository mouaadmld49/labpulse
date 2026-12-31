# 9. Photos des tickets dans la base

**Décision.** Les photos sont enregistrées dans PostgreSQL, et non dans des fichiers. Le serveur les refait à partir des seuls pixels, en 1 600 px au plus.

**Raison.** Une seule sauvegarde contient tout. Une photo ne peut pas être enregistrée sans son ticket, ni rester après son effacement. L'original n'est jamais gardé : ni lieu, ni date, ni contenu caché.

**Conséquence.** Une photo pèse quelques centaines de Ko, dix au plus par ticket, effacées 90 jours après la fermeture. À revoir si un client garde des milliers de tickets avec photos en même temps.
