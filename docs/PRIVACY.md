# Vie privée (loi 09-08)

> Document de travail pour préparer la déclaration auprès de la CNDP. Il doit être relu par un juriste avant toute utilisation réelle.

## Ce que l'agent n'envoie jamais

Nom de l'utilisateur connecté, nom Windows du poste, programmes ouverts, sites visités, frappes au clavier, captures d'écran, noms de fichiers, noms donnés aux disques, numéros de série.

Un test automatique (`internal/protocol/protocol_test.go`) compare chaque champ envoyé à une liste autorisée. Ajouter un champ fait échouer ce test. Le serveur refuse aussi tout message qui contient un champ inconnu.

## Ce que l'agent envoie

| Donnée | But | Conservation |
|---|---|---|
| Présence, charge du processeur et de la mémoire, température | Voir si le poste fonctionne | Dernière valeur seulement |
| Résumé par minute | Détecter les pannes | 7 jours |
| Résumé par heure | Suivre l'évolution | 13 mois |
| Espace des disques fixes : lettre ou dossier système, taille, espace utilisé | Prévoir un disque plein | 7 jours, puis une valeur par jour pendant 13 mois |
| État SMART des disques et modèle | Remplacer un disque avant la panne | Dernier état seulement |
| Modèles du processeur, de la carte mère, de la mémoire, des disques et de la carte graphique | Connaître le parc, repérer un composant changé | Tant que le poste est enregistré |
| Empreinte SHA-256 de chaque composant | Repérer un changement sans envoyer le numéro de série | Tant que le poste est enregistré |
| Heure du poste, version de l'agent, Windows ou Linux | Corriger les dates, gérer les mises à jour | Dernière valeur, ou tant que le poste est enregistré |
| Annonce d'arrêt ou de veille | Distinguer un arrêt normal d'une panne | Dernière valeur seulement |
| Alertes, incidents et année d'achat | Suivre les pannes de chaque poste | Tant que le poste est enregistré ; **durée à confirmer avec le juriste** |

## Signalements des visiteurs

| Donnée | But | Conservation |
|---|---|---|
| Nom (facultatif) | Demander une précision | 90 jours |
| Commentaire et photo (facultatifs) | Comprendre la panne | 90 jours après la fermeture du ticket |
| Type de problème, poste, date | Suivre les réparations | Tant que le poste est enregistré |

La page demande de ne photographier personne. Le lieu et la date cachés dans une photo sont supprimés à la réception. L'adresse IP du téléphone limite les abus : elle reste en mémoire et n'est pas enregistrée.

Les commentaires du personnel font partie de l'historique et ne s'effacent pas : il ne faut pas y écrire d'information sur une personne.

## Rapports

Les rapports PDF et Excel décrivent des postes, jamais des personnes : ni le nom des visiteurs, ni leurs commentaires, ni le nom des techniciens. Ils ne permettent pas de comparer le travail de deux techniciens.

## Comptes du personnel

Nom, adresse e-mail, rôle, et journal des actions d'administration. But : sécurité et suivi. Durée de conservation : **à décider avec l'établissement**.

L'adresse IP sert à limiter les essais de connexion. Elle reste en mémoire et n'est pas enregistrée.

## Point d'attention

Les heures d'allumage d'un poste **attribué à une seule personne** peuvent révéler ses heures de présence. LabPulse est prévu pour des salles partagées. Pour un bureau individuel, il faut informer la personne et demander l'avis du juriste.

## À faire avec le juriste

Modèles de lettre et de dossier : `DEMARCHES.md`.

- [ ] Désigner le responsable du traitement (l'établissement)
- [ ] Faire la déclaration auprès de la CNDP avant de collecter des données réelles
- [ ] Afficher une information dans les salles : modèle à relire et à remplir, `docs/affiche/affiche-information.pdf`
- [ ] Fixer la durée de conservation des comptes et du journal d'audit
