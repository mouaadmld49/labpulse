# 8. Événements durables par une table `outbox`

**Décision.** L'ouverture ou la fermeture d'une alerte et l'événement qui l'annonce sont écrits dans la même transaction. Une tâche distribue ensuite les événements, chaque seconde.

**Raison.** Sans cela, un arrêt au mauvais moment pourrait laisser une alerte que personne n'annonce.

**Conséquence.** Un événement peut être distribué deux fois : chaque destinataire doit l'accepter. Aujourd'hui, le seul destinataire est l'écran. Les notifications externes et les tickets pourront s'y brancher.
