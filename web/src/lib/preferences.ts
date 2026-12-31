export type Locale = "fr" | "ar";
export type Theme = "light" | "dark";

// Storage can be blocked by the browser: the choice then lasts for the visit.
function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Nothing to do: see above.
  }
}

export function initialLocale(): Locale {
  const saved = read("labpulse.locale");
  if (saved === "fr" || saved === "ar") return saved;
  return navigator.language.startsWith("ar") ? "ar" : "fr";
}

export function initialTheme(): Theme {
  const saved = read("labpulse.theme");
  if (saved === "light" || saved === "dark") return saved;
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export function applyLocale(locale: Locale) {
  document.documentElement.lang = locale;
  document.documentElement.dir = locale === "ar" ? "rtl" : "ltr";
}

export function applyTheme(theme: Theme) {
  document.documentElement.dataset.theme = theme;
}

export const saveLocale = (locale: Locale) => write("labpulse.locale", locale);
export const saveTheme = (theme: Theme) => write("labpulse.theme", theme);
