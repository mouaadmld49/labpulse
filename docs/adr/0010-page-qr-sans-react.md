# 10. Page du QR code faite par le serveur

**Décision.** La page de signalement est un simple fichier HTML rempli par Go, avec 2 Ko de JavaScript facultatif. Elle n'utilise pas React.

**Raison.** Elle doit s'ouvrir vite sur un vieux téléphone et peser moins de 100 Ko. Elle pèse 7 Ko, et fonctionne même sans JavaScript. Celui-ci sert à réduire la photo avant l'envoi, car beaucoup de téléphones font des photos de plus de 5 Mo.

**Conséquence.** Ses textes français et arabes sont dans `internal/server/tickets/public.go`, pas avec ceux de l'interface.
