# 12. Installation hors ligne et sauvegardes

**Décision.** `make package` prépare un dossier complet : images Docker, paquets Docker d'Ubuntu, agents, commandes. Le serveur ne télécharge jamais rien. Les scripts sont en `sh`, sans autre outil à installer.

**Sauvegarde.** Un fichier par jour contient la base, les secrets et l'autorité de certification. Sans cette dernière, tous les agents seraient à réinstaller après une panne. Ce fichier est chiffré avec un code écrit sur papier.

**Restauration.** La base est relue à côté de l'actuelle, puis échangée. Une sauvegarde abîmée ne détruit donc rien.

**Contrôle.** À chaque modification, la CI retire Docker et Internet d'une machine, installe, sauvegarde, détruit tout, puis restaure.

**Refusé.** Obtenir seul un certificat public : cela demande Internet et un accès au domaine de l'école.
