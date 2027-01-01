# Installer LabPulse, tout sous Windows

Aucun Linux, aucun Docker, aucune connexion Internet dans l'école.

## Ce qu'il faut

- **Un PC serveur** sous Windows 10 ou 11 (64 bits), toujours allumé pendant les cours : 8 Go de mémoire, 30 Go libres, réseau par câble. Pour un essai, il peut aussi être surveillé comme les autres.
- **Une adresse IP fixe** pour ce PC (réservation dans la box ou le routeur). Elle est imprimée sur les étiquettes QR.
- **Un disque externe** pour les sauvegardes.
- **Une clé USB** de 4 Go.

## 1. Préparer la clé USB

1. Sur la page GitHub du projet, ouvre **Actions > Clé USB Windows**.
2. Clique sur **Run workflow** et attends quelques minutes.
3. Ouvre le résultat. En bas, dans **Artifacts**, télécharge **LabPulse-Windows**.
4. Clic droit sur le fichier, **Extraire tout**, puis copie le dossier sur la clé USB.

## 2. Installer le serveur

Sur le PC serveur, ouvre le dossier de la clé et double-clique sur **Installer-LabPulse.exe**. Réponds **Oui** à Windows, puis choisis **1** (serveur). L'assistant demande :

1. de désactiver la mise en veille ;
2. l'adresse du serveur : celle proposée convient le plus souvent ;
3. ton compte administrateur ;
4. le disque des sauvegardes ;
5. le nom de la salle ;
6. le nombre de postes.

**Écris sur papier le code de récupération.** Sans lui, une sauvegarde ne peut pas être relue sur un autre PC.

À la fin, une icône **LabPulse** est sur le bureau. Le navigateur affiche un avertissement, car le certificat est créé par ton propre serveur : choisis **Avancé**, puis **Continuer**.

## 3. Installer chaque poste

Branche la même clé USB et double-clique sur **Installer-LabPulse.exe**. Choisis **2** (déjà proposé), puis accepte le nom : `S1-PC01`, `S1-PC02`…

La clé des postes fonctionne 24 heures. Ensuite, relance l'assistant sur le serveur pour en créer une autre.

## Si Windows bloque le programme

« Windows a protégé votre ordinateur » : clique sur **Informations complémentaires**, puis **Exécuter quand même**. Le programme n'est pas signé par un certificat payant.

## Tous les jours

Les sauvegardes se font à 12 h 30, ou au démarrage suivant. Un bandeau dans LabPulse avertit si elles s'arrêtent.

Autres commandes, dans **PowerShell en tant qu'administrateur** :

```powershell
& "C:\Program Files\LabPulse Server\labpulse.exe" status
```

Remplace `status` par `start`, `stop`, `backup`, `devices`, `key 30`, `trial` ou `help`.

## Remettre une sauvegarde

Sur un nouveau PC avec **la même adresse**, installe d'abord le serveur (partie 2). Puis, avec le nom de ton fichier :

```powershell
& "C:\Program Files\LabPulse Server\labpulse.exe" restore "E:\LabPulse sauvegardes\labpulse-2027-01-15-123000.backup"
```

Le code de récupération est demandé. Les agents et les étiquettes continuent de marcher. **Fais cet essai une fois**, avant de compter sur tes sauvegardes.

## Mettre à jour, supprimer

- **Mettre à jour :** prépare une nouvelle clé USB et relance l'assistant sur le serveur. Les données restent.
- **Supprimer le serveur :** depuis la clé USB, dans PowerShell administrateur : `.\server\labpulse.exe uninstall`. Les données restent, sauf si tu écris `TOUT`.

## En cas de problème

- **« Le port 443 est déjà utilisé » :** un autre programme gêne, son nom est affiché. « System » désigne souvent IIS, à désactiver dans « Activer ou désactiver des fonctionnalités Windows ».
- **Les autres PC ne voient pas le serveur :** vérifie qu'ils sont sur le même réseau.
- **Autre chose :** envoie `C:\ProgramData\LabPulse Server\logs\labpulse.log`. N'envoie jamais `settings.json` ni `recovery-code.txt`.
