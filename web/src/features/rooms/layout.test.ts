import { expect, test } from "vitest";
import { arrange, crop, move, step, type Layout } from "./layout";

const start: Layout = new Map([
  ["a", { x: 0, y: 0 }],
  ["b", { x: 1, y: 0 }],
  ["c", null],
]);

test("a taken seat is exchanged, never shared", () => {
  expect(move(start, "a", { x: 1, y: 0 })).toEqual(
    new Map([
      ["a", { x: 1, y: 0 }],
      ["b", { x: 0, y: 0 }],
      ["c", null],
    ]),
  );
  // From beside the plan: the former occupant goes beside it.
  expect(move(start, "c", { x: 0, y: 0 }).get("a")).toBeNull();
  expect(move(start, "a", null).get("a")).toBeNull();
  expect(start.get("a")).toEqual({ x: 0, y: 0 });
});

test("arrow keys stay on the plan", () => {
  expect(step(start, "a", -1, 0, 2, 2)).toEqual(start);
  expect(step(start, "a", 0, 1, 2, 2).get("a")).toEqual({ x: 0, y: 1 });
  expect(step(start, "b", 1, 0, 2, 2).get("b")).toEqual({ x: 1, y: 0 });
  expect(step(start, "c", 0, 1, 2, 2).get("c")).toEqual({ x: 0, y: 0 });
});

test("a smaller plan loses nobody", () => {
  const next = crop(start, 1, 1);
  expect(next.size).toBe(3);
  expect(next.get("b")).toBeNull();
  expect(next.get("a")).toEqual({ x: 0, y: 0 });
});

test("arranging fills the rows, and leaves the others beside the plan", () => {
  expect([...arrange(["a", "b", "c", "d", "e"], 2, 2).values()]).toEqual([
    { x: 0, y: 0 },
    { x: 1, y: 0 },
    { x: 0, y: 1 },
    { x: 1, y: 1 },
    null,
  ]);
});
