import { useEffect, useState } from "react";
import { useI18n } from "../i18n";

// "ar-MA" writes Western digits, as in Morocco.
const tags = { fr: "fr-MA", ar: "ar-MA" };

/** The current time, refreshed every 20 s, for "5 min ago". */
function useNow(): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 20_000);
    return () => clearInterval(timer);
  }, []);
  return now;
}

const units = [
  ["day", 86_400],
  ["hour", 3_600],
  ["minute", 60],
  ["second", 1],
] as const;

export function useFormat() {
  const { locale } = useI18n();
  const now = useNow();
  const tag = tags[locale];
  return {
    time: (date: Date) => date.toLocaleTimeString(tag, { timeStyle: "short" }),
    date: (iso: string) => new Date(iso).toLocaleDateString(tag, { dateStyle: "long" }),
    dateTime: (iso: string) =>
      new Date(iso).toLocaleString(tag, { dateStyle: "short", timeStyle: "short" }),
    ago: (iso: string) => {
      const seconds = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
      const [unit, size] = units.find(([, s]) => seconds >= s) ?? (["second", 1] as const);
      return new Intl.RelativeTimeFormat(tag, { numeric: "auto" }).format(
        -Math.floor(seconds / size),
        unit,
      );
    },
    number: (value: number) => value.toLocaleString(tag, { maximumFractionDigits: 0 }),
    percent: (value: number) => (value / 100).toLocaleString(tag, { style: "percent" }),
    celsius: (value: number) =>
      value.toLocaleString(tag, { style: "unit", unit: "celsius", maximumFractionDigits: 0 }),
    bytes: (value: number) =>
      value >= 1e12
        ? (value / 1e12).toLocaleString(tag, {
            style: "unit",
            unit: "terabyte",
            maximumFractionDigits: 1,
          })
        : (value / 1e9).toLocaleString(tag, {
            style: "unit",
            unit: "gigabyte",
            maximumFractionDigits: 0,
          }),
    /** Memory modules are sold in powers of two. */
    memory: (value: number) =>
      (value / 2 ** 30).toLocaleString(tag, {
        style: "unit",
        unit: "gigabyte",
        maximumFractionDigits: 0,
      }),
  };
}
