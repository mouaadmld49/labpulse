// Information for the people in the room. Makes affiche-information.pdf:
//   typst compile --font-path internal/server/reports/files docs/affiche/affiche.typ docs/affiche/affiche-information.pdf
#set page(paper: "a4", margin: (x: 20mm, y: 16mm))
#set text(font: "IBM Plex Sans Arabic", size: 11.5pt, fill: rgb("#1c1b22"))
#set par(leading: 0.7em)
#let line-to-fill = box(width: 1fr, line(length: 100%, stroke: 0.6pt + rgb("#6b6a75")))
#let title(body) = text(size: 21pt, weight: "semibold", fill: rgb("#4338b8"), body)

#title[Les ordinateurs de cette salle sont surveillés, pas vous]
#v(2mm)
Le logiciel LabPulse vérifie l'état du *matériel* pour réparer les pannes plus vite.

*Ce qui est relevé :* poste allumé ou éteint, charge du processeur et de la mémoire, température, espace et santé des disques, modèle des composants.

*Ce qui n'est jamais relevé :* votre nom de session, vos programmes, les sites visités, ce que vous tapez, votre écran, vos fichiers.

*Si vous signalez une panne avec le QR code :* votre nom, votre commentaire et votre photo sont facultatifs. Le nom est effacé après 90 jours ; le commentaire et la photo, 90 jours après la réparation. Ne photographiez personne.

*Vos droits (loi 09-08) :* vous pouvez demander à voir, corriger ou effacer vos données.

#grid(columns: 1, row-gutter: 5mm,
  [Établissement responsable : #line-to-fill],
  [Contact : #line-to-fill],
  [Numéro CNDP : #line-to-fill])

#v(5mm)
#line(length: 100%, stroke: 1pt + rgb("#4338b8"))
#v(3mm)

#set text(lang: "ar", dir: rtl)
#title[نراقب حواسيب هذه القاعة، ولا نراقبكم]
#v(2mm)
يتحقق برنامج LabPulse من حالة *الأجهزة* لإصلاح الأعطال بسرعة أكبر.

*ما يتم تسجيله:* تشغيل الحاسوب أو إطفاؤه، استعمال المعالج والذاكرة، الحرارة، مساحة الأقراص وحالتها، طراز المكونات.

*ما لا يتم تسجيله أبدًا:* اسم المستخدم، البرامج، المواقع التي تزورونها، ما تكتبونه، شاشتكم، ملفاتكم.

*عند الإبلاغ عن عطل برمز QR:* الاسم والتعليق والصورة اختيارية. يُحذف الاسم بعد 90 يومًا، ويُحذف التعليق والصورة بعد 90 يومًا من الإصلاح. لا تصوّروا أي شخص.

*حقوقكم (القانون 09-08):* يمكنكم طلب الاطلاع على بياناتكم أو تصحيحها أو حذفها.

#grid(columns: 1, row-gutter: 5mm,
  [المؤسسة المسؤولة: #line-to-fill],
  [للاتصال: #line-to-fill],
  [رقم اللجنة الوطنية لمراقبة حماية المعطيات (CNDP): #line-to-fill])
