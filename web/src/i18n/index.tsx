import { Direction } from "radix-ui";
import { createContext, use, useLayoutEffect, useMemo, useState, type ReactNode } from "react";
import { applyLocale, initialLocale, saveLocale, type Locale } from "../lib/preferences";
import { ar } from "./ar";
import { fr, type MessageKey, type Messages } from "./fr";

export type { MessageKey } from "./fr";

const catalogs: Record<Locale, Messages> = { fr, ar };

interface I18n {
  locale: Locale;
  setLocale: (locale: Locale) => void;
  t: (key: MessageKey, values?: Record<string, string>) => string;
}

const Context = createContext<I18n | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocale] = useState(initialLocale);
  useLayoutEffect(() => applyLocale(locale), [locale]);
  const value = useMemo<I18n>(
    () => ({
      locale,
      setLocale: (next) => {
        saveLocale(next);
        setLocale(next);
      },
      t: (key, values = {}) =>
        catalogs[locale][key].replace(/\{(\w+)\}/g, (match, name: string) => values[name] ?? match),
    }),
    [locale],
  );
  return (
    <Context value={value}>
      <Direction.Provider dir={locale === "ar" ? "rtl" : "ltr"}>{children}</Direction.Provider>
    </Context>
  );
}

export function useI18n(): I18n {
  const value = use(Context);
  if (!value) throw new Error("I18nProvider is missing");
  return value;
}

/** Message for an API error code, or a general one when the code has no text. */
export function errorKey(code: string): MessageKey {
  const key = `error.${code}`;
  return key in fr ? (key as MessageKey) : "error.unknown";
}
