import { expect, test } from "vitest";
import { presetPeriod } from "./period";

test("periods of the calendar", () => {
  const march = new Date(2027, 2, 31, 23, 30);
  expect(presetPeriod("month", march)).toEqual({ from: "2027-03-01", to: "2027-03-31" });
  expect(presetPeriod("lastMonth", march)).toEqual({ from: "2027-02-01", to: "2027-02-28" });
  expect(presetPeriod("schoolYear", march)).toEqual({ from: "2026-09-01", to: "2027-03-31" });
  const january = new Date(2027, 0, 1);
  expect(presetPeriod("lastMonth", january)).toEqual({ from: "2026-12-01", to: "2026-12-31" });
  expect(presetPeriod("schoolYear", new Date(2026, 8, 1)).from).toBe("2026-09-01");
  expect(presetPeriod("schoolYear", new Date(2026, 7, 31)).from).toBe("2025-09-01");
});
