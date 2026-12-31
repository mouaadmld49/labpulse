# 3. Sessions en base et protection CSRF standard

**Décision.** Un jeton aléatoire dans un cookie, avec son empreinte en base. Pas de JWT. La protection CSRF vient de `http.CrossOriginProtection`, dans la bibliothèque standard de Go.

**Raison.** Une session en base se coupe tout de suite quand un compte est désactivé. La protection standard évite de gérer un jeton CSRF dans l'interface.

**Conséquence.** Une lecture en base par requête, négligeable pour ce volume.
