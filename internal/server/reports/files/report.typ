// Report of a period. All the texts and numbers come from data.json: nothing here
// depends on the language, except the direction that Typst deduces from it.
#let d = json("data.json")

#let ink = rgb("#1b1d2a")
#let muted = rgb("#585c6e")
#let line-color = rgb("#d5d8d6")
#let accent = rgb("#4338b8")
#let soft = rgb("#f3f4f1")

#set document(title: d.title, author: "LabPulse")
#set text(font: "IBM Plex Sans Arabic", size: 10pt, lang: d.lang, fill: ink)
#set page(
  paper: "a4",
  margin: (x: 18mm, top: 18mm, bottom: 20mm),
  footer: context {
    set text(size: 8pt, fill: muted)
    grid(
      columns: (1fr, auto),
      [LabPulse · #d.place · #d.period],
      [#d.page #counter(page).display() / #counter(page).final().first()],
    )
  },
)
#set table(stroke: none, inset: (x: 6pt, y: 6pt))
#show heading.where(level: 1): set text(size: 20pt, weight: "semibold")
#show heading.where(level: 2): it => block(above: 22pt, below: 9pt, sticky: true, text(size: 13pt, weight: "semibold", it.body))

// Codes, numbers and dates keep their own direction inside an Arabic line.
#let latin(body) = box(text(dir: ltr, body))

#let data-table(columns, header, rows, ends: ()) = table(
  columns: columns,
  align: (x, y) => (if x in ends { end } else { start }) + horizon,
  fill: (x, y) => if y == 0 { soft },
  table.header(..header.map(h => text(size: 8.5pt, weight: "semibold", fill: muted, h))),
  table.hline(stroke: 0.6pt + line-color),
  ..rows.map(r => (..r, table.hline(stroke: 0.4pt + line-color))).flatten(),
)

#let bars(lines) = {
  let top = calc.max(1, ..lines.map(l => l.count))
  grid(
    columns: (38%, 1fr, 28pt),
    row-gutter: 7pt,
    column-gutter: 8pt,
    align: (start + horizon, start + horizon, end + horizon),
    ..lines.map(l => (l.label, rect(width: l.count / top * 100%, height: 9pt, radius: 2pt, fill: accent), str(l.count))).flatten(),
  )
}

= #d.title
#v(-4pt)
#text(size: 12pt)[#d.place · #d.period]
#linebreak()
#text(size: 8.5pt, fill: muted)[#d.madeAt]

#v(8pt)
#grid(
  columns: (1fr,) * 4,
  gutter: 8pt,
  ..d.figures.map(f => block(width: 100%, inset: 10pt, radius: 4pt, stroke: 0.6pt + line-color)[
    #text(size: 8.5pt, fill: muted, f.label) \
    #text(size: 17pt, weight: "semibold", f.value)
    #if f.note != "" [\ #text(size: 8pt, fill: muted, f.note)]
  ]),
)
#v(2pt)
#text(size: 8.5pt, fill: muted, d.repairNote)

#if d.empty [
  #v(14pt)
  #block(width: 100%, inset: 14pt, radius: 4pt, fill: soft, d.emptyText)
]

#if d.rooms.rows.len() > 1 [
  == #d.rooms.title
  #data-table((1fr, auto, auto, auto, auto, auto, auto), d.rooms.header, d.rooms.rows, ends: (1, 2, 3, 4, 5, 6))
]

#if d.alertKinds.lines.len() > 0 [
  == #d.alertKinds.title
  #bars(d.alertKinds.lines)
]

#if d.ticketKinds.lines.len() > 0 [
  == #d.ticketKinds.title
  #bars(d.ticketKinds.lines)
]

#if d.weakest.rows.len() > 0 [
  == #d.weakest.title
  #data-table((1fr, auto, auto, auto), d.weakest.header, d.weakest.rows.map(r => (latin(r.at(0)), ..r.slice(1))), ends: (1, 2, 3))
  #text(size: 8.5pt, fill: muted, d.weakest.note)
]

#if d.tickets.rows.len() > 0 [
  == #d.tickets.title
  #data-table(
    (auto, auto, 1fr, auto, auto, auto, auto),
    d.tickets.header,
    d.tickets.rows.map(r => (r.at(0), latin(r.at(1)), r.at(2), latin(r.at(3)), r.at(4), latin(r.at(5)), latin(r.at(6)))),
  )
]
