# 11. Rapports : Typst pour le PDF, calcul séparé de la mise en page

**Décision.** Go calcule tous les chiffres et prépare tous les textes (`data.go`, `texts.go`). Typst ne fait que les placer sur la page (`files/report.typ`). Excel est écrit avec `excelize` à partir des mêmes chiffres. L'écran, le PDF et Excel ne peuvent donc pas se contredire.

**Installation.** Le programme Typst (56 Mo) est ajouté à l'image du serveur, avec contrôle de son empreinte. Le modèle et la police IBM Plex Sans Arabic (licence libre OFL) sont dans notre programme : aucun accès à Internet.

**Sécurité.** Typst reçoit un fichier de données, jamais du texte à interpréter : un nom de salle étrange ne peut pas changer le document. Il travaille dans un dossier temporaire, 25 s au plus, deux rapports à la fois.

**Conséquence.** Une nouvelle version de Typst peut changer la mise en page : regarder les PDF français et arabe avant de la changer. `LABPULSE_KEEP_PDF=/tmp go test ./internal/server/reports` les enregistre.
