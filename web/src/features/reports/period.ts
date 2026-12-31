export interface Period {
  from: string;
  to: string;
}

/** Year, month and day of a local date, as the server expects them. */
export function day(date: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`;
}

export const presets = ["month", "lastMonth", "schoolYear"] as const;
export type Preset = (typeof presets)[number];

export function presetPeriod(preset: Preset, today: Date): Period {
  const y = today.getFullYear();
  const m = today.getMonth();
  switch (preset) {
    case "month":
      return { from: day(new Date(y, m, 1)), to: day(today) };
    case "lastMonth":
      return { from: day(new Date(y, m - 1, 1)), to: day(new Date(y, m, 0)) };
    case "schoolYear":
      // From the 1st of September.
      return { from: day(new Date(m >= 8 ? y : y - 1, 8, 1)), to: day(today) };
  }
}
