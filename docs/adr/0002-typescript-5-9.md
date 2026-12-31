# 2. TypeScript 5.9 et non 7

**Décision.** TypeScript 5.9.3, alors que la version 7.1 existe.

**Raison.** `openapi-typescript` 7.13 demande TypeScript 5, et `typescript-eslint` 8.79 une version inférieure à 6.1. Ces outils créent le client de l'API et vérifient le code.

**Mise à jour, décembre 2026.** `openapi-typescript` n'est plus développé. Il fonctionne et ne tourne qu'à la compilation, jamais dans le navigateur. Un remplaçant est à choisir avant la phase 7.

**Conséquence.** À revoir quand ces deux outils accepteront une version plus récente. Le code livré aux navigateurs n'est pas concerné.
