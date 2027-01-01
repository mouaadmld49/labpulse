# Plan de LabPulse

État : **phase 8 prête : l'essai réel peut commencer** avec [ESSAI.md](ESSAI.md). Essais sur un vrai PC à faire.

Une case n'est cochée que si le point a été exécuté et vérifié.
**[Toi]** : test à faire par le propriétaire, car il demande un vrai PC, un téléphone ou une salle.

## Hypothèses (section 0 du cahier laissée vide)

- Produit commercial, premier essai dans une école, 1 salle de 20 à 30 PC
- Propriétaire débutant, développement sous Windows 11, WSL2 et Docker Desktop
- Pas de nom de domaine

## Questions

| # | Question | Réponse par défaut |
|---|---|---|
| Q1 | Dans quel dépôt GitHub enregistrer le code ? | Réglé : `mouaadmld49/labpulse` |
| Q2 | Les PC sont-ils restaurés à chaque redémarrage (Deep Freeze ou équivalent) ? | Non |
| Q3 | Les téléphones peuvent-ils joindre le serveur par le Wi-Fi ? | Oui |
| Q4 | Le serveur sera-t-il un PC dédié sous Linux ? | Oui, Ubuntu LTS |

## Décisions

Elles règlent les contradictions et les oublis du cahier. Acceptées avec le plan.

### États et alertes
- **D1. État d'un poste.** On enregistre séparément la connexion (en ligne, éteint, injoignable), les alertes et la maintenance, car un poste peut être éteint et en maintenance. L'écran montre un seul état, par priorité : maintenance, injoignable, en alerte, éteint, en ligne.
- **D2. Incident de salle (7.7).** L'état change à l'écran après 30 s, mais l'alerte individuelle attend la fin de la fenêtre de 2 min. Sinon, les alertes partiraient avant le regroupement. Le calcul des 60 % utilise les postes en ligne au début de la fenêtre.
- **D3. Redémarrage du serveur.** Pas de poste déclaré injoignable pendant les 2 min qui suivent son démarrage.
- **D4. Température anormale (7.4).** L'historique vient des résumés horaires (30 jours au plus), car les résumés à la minute sont effacés à 7 jours. La MAD a un minimum de 2 °C, ce qui règle `MAD = 0` et demande un écart d'au moins 10 °C environ.
- **D5. Données en retard.** Les mesures rattrapées après une coupure sont enregistrées et réagrégées par heure, mais n'ouvrent pas d'alerte.
- **D6. Gravités et règle SMART (absentes du cahier).** Critique : SMART en échec, température au seuil, incident de salle. Moyenne : les autres.
- **D7. Score (7.8).** Un échec SMART retire 50 et non 80 : son alerte n'est pas comptée une seconde fois. Une « panne » est un ticket fermé avec panne confirmée ; ce critère arrive donc en phase 5. L'âge vient d'une année d'achat saisie ; si elle manque, rien n'est retiré.

- **D23. Carte.** Les alertes, l'historique des pannes, le score et les tickets n'apparaissent pas encore : ils viennent avec les phases 4 et 5.
- **D24. Remplacement.** Un PC réinstallé ou remplacé reprend le code et la place de l'ancien. L'ancien est retiré, son historique est conservé.

- **D25. Heures d'ouverture.** Lundi à samedi, de 8 h à 18 h, modifiable par salle. Seul un poste perdu **pendant** ces heures donne une alerte. Un poste éteint au disjoncteur la nuit n'alerte donc pas le matin ; il reste visible sur la carte.
- **D26. Serveur arrêté.** Un poste perdu pendant un arrêt du serveur ne donne pas d'alerte : il a pu être éteint normalement.
- **D27. Une cause, une alerte.** Pas d'alerte « température inhabituelle » si l'alerte « trop chaud » est ouverte, ni de prévision si le disque est déjà plein.
- **D28. Fin d'un incident de salle.** Quand tous les postes sont revenus, ou 5 min après le retour de la plupart. Les postes toujours absents ont alors chacun leur alerte.
- **D29. Composant changé.** La première liste de matériel reçue sert de référence. Un second inventaire, 10 min après chaque démarrage, confirme un changement. La table `hardware_changes` n'est pas créée : les alertes gardent déjà cet historique.
- **D30. Réglages fixes.** Les 5 postes et 60 % d'un incident, et l'écart de 3,5 de la température inhabituelle, ne sont pas réglables à l'écran : ils sont difficiles à expliquer et rarement utiles à changer.

- **D31. Priorité de départ.** Écran, « ne démarre pas » et disque : P2. Clavier, réseau et autre : P3. Un responsable peut la changer.
- **D32. Qui fait quoi.** Un technicien prend un ticket libre de ses salles, le traite et le ferme. Seuls l'administrateur et le responsable le confient à quelqu'un ou changent sa priorité.
- **D33. Fermeture.** On choisit « panne réparée » ou « pas de panne ». Seules les pannes réparées comptent dans le score de santé.
- **D34. Code QR.** Il suit la place. Un PC de remplacement garde l'étiquette déjà collée.

### Agent
- **D8. Horloge fausse.** L'agent apprend l'écart avec le serveur et fixe une seule fois l'heure de chaque résumé avant la mise en file. La clé `(device_id, minute)` reste ainsi identique à chaque nouvel envoi.
- **D9. Veille et démarrage rapide.** L'agent annonce aussi la mise en veille. Il refait l'inventaire à la reprise. Sous Windows, le démarrage rapide ressemble à une hibernation : à tester sur un vrai PC dès la phase 2.
- **D10. Code du poste.** L'agent n'envoie pas le nom Windows. Après une installation par GPO, le poste apparaît dans « À placer », avec un code court également visible sur le PC. Une option permet de fixer le code à l'installation.
- **D11. Mise à jour.** La clé de signature reste hors du serveur. L'agent refuse une version plus ancienne, même bien signée : un serveur compromis ne peut pas réinstaller une version vulnérable.

### Données
- **D12. Disques.** Table séparée par volume, car un poste a plusieurs volumes et `(device_id, minute)` n'accepte qu'une ligne. Une valeur par jour est gardée pour la prévision (7.5).
- **D13. Tables ajoutées.** `user_rooms` (salles d'un technicien), `volume_metrics`, `volume_daily`, `hardware_inventories`.
- **D14. Vie privée et historique.** Nom, commentaire et photo du visiteur sont hors de `ticket_events`, pour pouvoir être effacés sans toucher à l'historique. Nom : 90 jours. Commentaire et photo (durée absente du cahier) : 90 jours après la fermeture du ticket.

- **D21. Numéros de série.** L'agent envoie seulement une empreinte SHA-256 de chaque composant. Cela suffit pour repérer un changement.
- **D22. Coupure de courant.** La minute en cours est perdue ; toutes les précédentes sont sur le disque du poste.

### Installation
- **D15. Adresse stable.** L'adresse du serveur est imprimée dans les QR codes : réservation d'une IP fixe avant toute impression.
- **D16. Heure du serveur.** TOTP et certificats demandent une heure juste, même sans Internet. `INSTALL.md` prévoit son contrôle. Codes de secours et commande locale pour un administrateur bloqué.
- **D17. Fuseau horaire.** Le Maroc est à GMT toute l'année depuis le 20 septembre 2026. Le serveur embarque une base horaire à jour, avec un test sur cette date.
- **D18. Notifications.** En V1, les alertes sont visibles dans l'interface seulement : le cahier ne prévoit aucun autre canal.

### Installation
- **D38. Sauvegarde.** Chaque jour à 12 h 30, car un serveur est souvent éteint la nuit. Chiffrée, avec un code de récupération sur papier. Elle contient l'autorité de certification : les agents restent valables après une panne.
- **D41. Clé de signature.** Créée une fois par le développeur avec `make signing-key`. Tant qu'elle n'existe pas, les agents refusent toute mise à jour.
- **D42. Windows d'abord.** Le serveur s'installe directement sous Windows, avec deux services ([ADR 13](adr/0013-serveur-windows.md)).
- **D43. Clé sous Windows.** `Cle-LabPulse.exe` crée la clé et signe le dossier sur le PC du propriétaire. GitHub fabrique le dossier, mais ne connaît jamais la clé privée.
- **D39. Retour à une version ancienne.** L'installation silencieuse ne remet jamais un agent plus ancien que celui du poste.
- **D40. Certificat public.** Fourni par l'école et renouvelé à la main. LabPulse prévient trois semaines avant la fin.

### Examen
- **D35. Ticket et examen.** Le contrôle regarde la priorité normale du ticket, pas celle relevée par l'examen : la réponse est la même avec ou sans examen annoncé.
- **D36. Poste en maintenance.** Il n'est jamais « prêt ».
- **D37. Rapports.** Réservés à l'administrateur, au responsable et à la direction. Aucun nom de personne. Le délai de réparation est une médiane : un seul ticket oublié ne fausse pas le chiffre.
- **D19. « Prêt ».** Poste en ligne, disque et RAM sous le seuil, aucune alerte critique, aucun ticket P1 ou P2 ouvert.
- **D20. Priorité avant examen (7.9).** La règle des 48 h est branchée en phase 6, quand les examens existent.

## Phases

### Phase 1. Fondations
- [x] Dépôt, structure, `Makefile`, versions vérifiées dans les registres officiels
- [x] Docker Compose : PostgreSQL, serveur, Caddy
- [x] Migrations `goose`, accès `sqlc`, tables `users`, `sessions`, `audit_log`
- [x] Création du premier administrateur en ligne de commande
- [x] Connexion Argon2id, cookies, CSRF, limite de débit, TOTP et codes de secours
- [x] Rôles vérifiés côté serveur, avec un test par rôle
- [x] Interface minimale fr/ar, sens d'écriture, thèmes clair et sombre
- [x] Gestion des comptes par l'administrateur (ajout au plan, pour vérifier les rôles sur de vraies routes)
- [x] OpenAPI et client TypeScript généré
- [x] CI : format, lint, tests, `govulncheck`, `npm audit`, compilation Windows et Linux.
- [x] `ARCHITECTURE.md`, premiers ADR, ébauche de `SECURITY.md`
- [x] **Fin :** `make dev` lance tout et un administrateur se connecte
- [ ] **[Toi]** même essai sur ton ordinateur

### Phase 2. Agent et réception
- [x] `sites`, `rooms`, `devices`, jetons et secrets d'agents
- [x] Protocole partagé et test de la liste de champs autorisés
- [x] Mesures Linux et Windows, valeurs absentes gérées
- [x] File locale de 24 h, nouvel essai aléatoire, correction d'horloge (D8)
- [x] Réception groupée et idempotente, partitions, résumés horaires, suppression automatique
- [x] Services Windows et systemd, installation simple avec vérification du certificat
- [x] Simulateur et scénarios
- [x] Charge : 1 000 agents, p95 sous 200 ms (résultats ci-dessous)
- [x] CPU et RAM de l'agent mesurés (ci-dessous)
- [x] `PRIVACY.md`
- [x] **Fin :** 100 faux postes apparaissent en base
- [ ] **[Toi] Fin :** un vrai PC Windows apparaît ; arrêt, veille et démarrage rapide testés avec [TEST-WINDOWS.md](TEST-WINDOWS.md)

Mesures du 31 décembre 2026, simulateur et serveur sur la même machine (4 cœurs, 15 Go) :

| Essai | Résultat |
|---|---|
| 1 000 postes, rythme normal, p95 | battement de cœur 30 ms, mesures 58 ms |
| 1 000 postes arrêtés au même instant, p95 | 415 ms |
| Inventaires des 1 000 postes au démarrage, p95 | 769 ms |
| Mémoire : base, serveur et Caddy | moins de 200 Mo |
| Serveur coupé 80 s, 101 postes | aucune minute manquante |
| Agent Linux | 0,02 % de CPU, 11 Mo |
| Agent Windows (machine virtuelle de la CI) | 18 Mo |

### Phase 3. Carte des salles
- [x] Changement de son propre mot de passe
- [x] Salles attribuées aux techniciens
- [x] Remplacement d'un poste réinstallé, retrait d'un poste
- [x] États (D1, D3) et flux SSE avec reprise après coupure
- [x] Vue générale, salle, poste avec courbes
- [x] Administration des salles, éditeur de plan, liste « À placer »
- [x] Clavier, contraste AA, arabe RTL vérifiés sur chaque écran (outil axe : aucun défaut)
- [x] **Fin :** un poste simulé coupé change d'état en moins de 45 s (mesuré : 30 s)
- [ ] **[Toi] Fin :** même essai avec un vrai PC débranché

### Phase 4. Alertes
- [x] Seuils avec hystérésis (7.3) et tests de propriétés
- [x] Température anormale (7.4), disque plein (7.5), SMART (D6)
- [x] Changement de matériel (7.6), incidents de salle (7.7)
- [x] Score expliqué (7.8), sauf critère des pannes
- [x] Heures d'ouverture, seuils par salle, `outbox`
- [x] Écran des alertes
- [x] **Fin :** chaque scénario crée la bonne alerte, une seule fois (100 faux postes, 18 min : 5 alertes et 1 incident attendus, aucun de trop)

### Phase 5. QR code et tickets
- [x] Page mobile sous 100 Ko (mesuré : 7 Ko), port HTTP séparé, limite de débit
- [x] Photo : 5 Mo maximum, type vérifié, réencodage, EXIF supprimé
- [x] Tickets, chronologie, priorité (7.9), regroupement des doublons
- [x] Effacement des données du visiteur (D14)
- [x] Score : critère des pannes
- [x] Planche A4 de QR codes (25 codes sur 25 relus par un décodeur)
- [x] Playwright : du signalement à la fermeture du ticket
- [ ] **[Toi] Fin :** un signalement prend moins de 30 s sur un vrai téléphone

### Phase 6. Examen et rapports
- [x] Sessions d'examen, contrôle (D19), règle des 48 h (D20)
- [x] Rapports PDF (Typst, polices embarquées) et Excel
- [ ] **[Toi]** Relecture des textes arabes par une personne arabophone
- [x] Playwright : mode examen et export en arabe
- [x] **Fin :** le PDF arabe s'affiche correctement, contrôlé en image

### Phase 7. Installation et sécurité
- [x] Paquet complet sur clé USB, images Docker comprises
- [x] Installateur Windows silencieux (GPO) et paquet Linux
- [x] Mise à jour signée de l'agent (D11), avec retour à l'ancienne version si la nouvelle ne joint pas le serveur
- [x] Sauvegarde automatique vers un autre support et restauration testée
- [x] Certificat : cas avec domaine et cas sans domaine
- [x] `SECURITY.md` complet, avec le cas « serveur compromis »
- [x] `INSTALL.md`
- [x] **Fin :** installation sur une machine vierge sans Internet (dans la CI, Ubuntu 24.04)
- [ ] **[Toi]** une salle installée en moins d'une demi-journée

### Phase 8. Essai réel
- [x] Guide utilisateur ([GUIDE.md](GUIDE.md)), protocole d'essai ([ESSAI.md](ESSAI.md)), affiche d'information
- [x] Assistant d'installation : `make kit`, `installer.sh`, `Installer-LabPulse.exe`
- [x] Serveur sous Windows, sans Docker ni Linux ([INSTALL-WINDOWS.md](INSTALL-WINDOWS.md))
- [x] Mesure de l'essai : `labpulse trial`
- [x] **[Toi]** Première installation sur un vrai PC Windows, serveur et agent ensemble : tout marche, redémarrage compris (1er janvier 2027, constaté par le propriétaire)
- [ ] **[Toi]** Étape 1 de [ESSAI.md](ESSAI.md) : trois PC, câble débranché, téléphone, sauvegarde sur un disque externe
- [ ] Correctifs après l'essai
- [ ] `PRIVACY.md` relu par un juriste, démarche CNDP faite avant de collecter
- [ ] **[Toi] Fin :** 1 semaine dans une salle sans perte de données

## Risques suivis

| Risque | Effet | Réponse |
|---|---|---|
| Téléphone hors du réseau de l'école | Le QR code ne s'ouvre pas | Q3, test dans l'école avant la phase 5 |
| PC restauré à chaque démarrage | Identité et file locale perdues | Q2, dossier exclu de la restauration |
| Élève qui coupe un PC au bouton | Alertes inutiles | Mesurer en phase 8, délai réglable par salle |
| Agent non signé par un certificat reconnu | Avertissement ou blocage par Windows ou l'antivirus | Prévoir l'achat d'un certificat avant la vente |
| Domaine public et serveur sans Internet | Le certificat expire | Renouvellement périodique en ligne, ou cas sans domaine |
| Docker Desktop chez un client | Licence payante selon l'organisme | Docker Engine sous Linux en production |
| Serveur unique en panne | Plus de surveillance | Sauvegarde et restauration testées en phase 7 |

## Plus tard
GLPI, WhatsApp, imprimantes, projecteurs, onduleurs, plusieurs établissements. Aucun code avant une demande explicite.
