export interface Seat {
  x: number;
  y: number;
}

/** Seats of a plan being edited. Null means beside the plan. */
export type Layout = ReadonlyMap<string, Seat | null>;

const same = (a: Seat | null, b: Seat | null) =>
  a !== null && b !== null && a.x === b.x && a.y === b.y;

/** Puts a computer on a seat. If the seat is taken, the two change places. */
export function move(layout: Layout, id: string, to: Seat | null): Layout {
  const from = layout.get(id) ?? null;
  const next = new Map(layout);
  if (to)
    for (const [other, seat] of layout) if (other !== id && same(seat, to)) next.set(other, from);
  next.set(id, to);
  return next;
}

/** Moves by one seat, without leaving the plan. From beside it, enters at the start. */
export function step(
  layout: Layout,
  id: string,
  dx: number,
  dy: number,
  columns: number,
  rows: number,
) {
  const from = layout.get(id);
  if (!from) return move(layout, id, { x: 0, y: 0 });
  const to = {
    x: Math.min(Math.max(from.x + dx, 0), columns - 1),
    y: Math.min(Math.max(from.y + dy, 0), rows - 1),
  };
  return move(layout, id, to);
}

/** After the plan becomes smaller, the computers outside go beside it. */
export function crop(layout: Layout, columns: number, rows: number): Layout {
  return new Map(
    [...layout].map(([id, seat]) => [id, seat && seat.x < columns && seat.y < rows ? seat : null]),
  );
}

/** Seats everybody in the given order, row by row. */
export function arrange(ids: string[], columns: number, rows: number): Layout {
  return new Map(
    ids.map((id, i) => [
      id,
      i < columns * rows ? { x: i % columns, y: Math.floor(i / columns) } : null,
    ]),
  );
}
