# Sécurité

Ébauche, à jour de la phase 2. Le modèle de menaces complet, avec le cas « serveur compromis », sera écrit en phase 7.

## En place

| Risque | Protection |
|---|---|
| Vol de la base | Mots de passe en Argon2id (64 Mio, 3 passages), jetons de session et codes de secours hachés, secrets TOTP chiffrés (AES-256-GCM) avec une clé hors de la base |
| Essais de mots de passe | Sur 15 min : 5 essais par adresse et compte, 20 par compte, 50 par adresse. 5 essais pour les codes |
| Découverte des comptes | Même réponse et même calcul pour un compte inconnu, désactivé ou un mauvais mot de passe |
| Vol de session | Cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Strict`. Fin après 12 h, ou 2 h sans activité |
| Requête d'un autre site (CSRF) | Contrôle de `Sec-Fetch-Site` et `Origin` par la bibliothèque standard de Go |
| Code TOTP intercepté | Un code ne sert qu'une fois |
| Administrateur sans second facteur | Aucun accès avant son activation |
| Script injecté | Content-Security-Policy, aucun script extérieur |

| Faux agent | Clé d'installation de 24 h à usages limités, puis un secret par poste, haché en base et révocable (`make revoke code=S1-PC07`) |
| Faux serveur | L'agent n'accepte que l'autorité de certification dont l'empreinte est dans la clé d'installation |
| Serveur compromis | L'agent n'ouvre aucun port et n'exécute aucune commande reçue. Le serveur ne peut changer que six réglages, bornés par l'agent |
| Vol du secret sur le poste | Dossier lisible par les seuls administrateurs |
| Poste copié avec son identité | Détecté : les deux agents alternent. Remarque dans `make devices` |

Désactiver un compte ou changer son rôle ferme ses sessions. Un administrateur ne peut pas le faire sur lui-même : il en reste donc toujours un.

## Limites connues

- Les limites d'essais sont en mémoire : un redémarrage du serveur les efface.
- Quelqu'un du réseau peut bloquer un compte 15 minutes en multipliant les essais.
- Avec Docker Desktop, le serveur peut voir la même adresse pour tous les visiteurs. La limite par adresse est alors commune.
- Une personne ne peut pas encore changer son mot de passe : l'administrateur le connaît.
- Un administrateur d'un PC peut lire le secret de ce PC et envoyer de fausses mesures, pour ce poste seulement.
- L'agent n'est pas encore signé par un certificat reconnu : Windows peut afficher un avertissement.
- Le certificat est créé localement. Les deux cas, avec et sans domaine, seront traités en phase 7.
- La clé `LABPULSE_SECRET_KEY` est dans `.env`, lisible par l'administrateur de la machine.
