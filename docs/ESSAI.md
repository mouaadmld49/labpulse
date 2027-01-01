# Essai réel dans une salle

But : une semaine complète, sans perte de données, avec des alertes utiles.

## Avant de commencer

- [ ] Accord écrit de l'établissement : modèle dans `DEMARCHES.md`.
- [ ] `PRIVACY.md` relu par un juriste, et démarche auprès de la CNDP faite. **Aucune mesure sur les PC de l'école avant cela.**
- [ ] Affiche remplie et collée dans la salle : `affiche-information.pdf`, dans le dossier de la clé USB. Son texte doit être relu par le juriste, et l'arabe par une personne arabophone.
- [ ] Clé de signature créée (`make signing-key`), sinon les agents ne se mettront pas à jour seuls.
- [ ] Les PC sont-ils restaurés à chaque démarrage (Deep Freeze ou autre) ? Si oui, arrête-toi et dis-le-moi : l'agent perdrait son identité.

## Étape 1 : trois PC, un jour

Ces PC peuvent être les tiens : aucun accord n'est alors nécessaire.

1. Installe le serveur et trois agents avec l'assistant (`INSTALL-WINDOWS.md`). Note le temps passé.
2. Fais les huit essais de `TEST-WINDOWS.md` sur un PC.
3. Regarde si l'antivirus bloque l'agent. Si oui, note son nom et le message.
4. Débranche le câble réseau d'un PC pendant 20 minutes, puis rebranche-le.
5. Lance la mesure, sur le serveur, dans PowerShell en tant qu'administrateur :

```powershell
& "C:\Program Files\LabPulse Server\labpulse.exe" trial 1
```

**Attendu :** pour le PC débranché, environ 15 minutes ou plus « rattrapées », et aucun silence à ce moment. C'est la preuve que rien n'est perdu pendant une coupure du réseau.

6. Sur un téléphone connecté au Wi-Fi, chronomètre un signalement par QR code : moins de 30 secondes.

Ne passe à la suite que si tout est bon.

## Étape 2 : la salle entière, une semaine

1. Installe tous les postes. Note l'heure de début et de fin : le but est moins d'une demi-journée.
2. Règle les heures d'ouverture de la salle.
3. Chaque jour, remplis une ligne du journal ci-dessous. **Note surtout les coupures de courant et les redémarrages du serveur.**
4. Au milieu de la semaine, lance un contrôle d'examen et compare avec la réalité, poste par poste.
5. Le dernier jour, au plus tard sept jours après le début :

```powershell
& "C:\Program Files\LabPulse Server\labpulse.exe" trial > essai.txt
```

Les mesures de plus de sept jours sont effacées : ne dépasse pas ce délai.

### Journal

| Jour | Coupures ou arrêts (heure, durée) | Vraies pannes | Alertes inutiles | Pannes non vues par LabPulse |
|---|---|---|---|---|
| 1 | | | | |
| 2 | | | | |
| 3 | | | | |
| 4 | | | | |
| 5 | | | | |
| 6 | | | | |
| 7 | | | | |

## Lire le résultat

- **Dont rattrapées :** minutes gardées par le poste pendant une coupure, puis envoyées. C'est bon signe.
- **En attente :** minutes que le poste garde encore. Après une coupure, il peut attendre 5 minutes entre deux essais. Relance la commande 10 minutes plus tard : le nombre doit revenir à 0. Sinon, envoie-moi `agent.log`.
- **Silences :** moments sans mesure, de moins de six heures. Un poste éteint, en veille ou privé de courant donne un silence normal.
- **Plusieurs postes sur la même ligne :** coupure de courant, ou problème de LabPulse. Compare avec ton journal.

**L'essai est réussi si :**

- [ ] chaque silence s'explique par un poste éteint, en veille ou privé de courant ;
- [ ] aucun silence ne correspond à un simple arrêt du serveur ou du réseau ;
- [ ] les vraies pannes ont été vues ;
- [ ] il y a au plus une alerte inutile par jour ;
- [ ] une sauvegarde a été faite chaque jour, et une restauration a réussi sur une autre machine.

Limite : LabPulse ne peut pas savoir seul si un PC était éteint. C'est pourquoi le journal est nécessaire. Une coupure de courant perd toujours la minute en cours.

**Beaucoup d'alertes « injoignable » finies en moins de 10 minutes ?** Des élèves éteignent sans doute les PC au bouton. Augmente la durée de cette règle dans **Alertes et horaires**.

## M'envoyer les résultats

`essai.txt`, le journal, et la liste de ce qui a surpris les utilisateurs. En cas de problème sur un PC, ajoute `C:\ProgramData\LabPulse\agent.log`. Ces fichiers ne contiennent aucun nom de personne, sauf si tu en écris dans le journal.
