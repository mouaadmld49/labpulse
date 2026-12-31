# Sécurité

Ébauche de la phase 1. Le modèle de menaces complet, avec le cas « serveur compromis », sera écrit en phase 7.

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

Désactiver un compte ou changer son rôle ferme ses sessions. Un administrateur ne peut pas le faire sur lui-même : il en reste donc toujours un.

## Limites connues

- Les limites d'essais sont en mémoire : un redémarrage du serveur les efface.
- Quelqu'un du réseau peut bloquer un compte 15 minutes en multipliant les essais.
- Avec Docker Desktop, le serveur peut voir la même adresse pour tous les visiteurs. La limite par adresse est alors commune.
- Une personne ne peut pas encore changer son mot de passe : l'administrateur le connaît.
- Le certificat est créé localement. Les deux cas, avec et sans domaine, seront traités en phase 7.
- La clé `LABPULSE_SECRET_KEY` est dans `.env`, lisible par l'administrateur de la machine.
