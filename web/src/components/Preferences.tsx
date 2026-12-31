import { useState } from "react";
import { useI18n } from "../i18n";
import { applyTheme, initialTheme, saveTheme } from "../lib/preferences";
import { Button } from "./ui";

/** Language and theme buttons. Each one names what it switches to. */
export function Preferences() {
  const { t, locale, setLocale } = useI18n();
  const [theme, setTheme] = useState(initialTheme);
  const other = locale === "ar" ? "fr" : "ar";
  const next = theme === "dark" ? "light" : "dark";
  return (
    <div className="flex flex-wrap gap-1">
      <Button variant="quiet" lang={other} onClick={() => setLocale(other)}>
        {t("app.language")}
      </Button>
      <Button
        variant="quiet"
        onClick={() => {
          saveTheme(next);
          applyTheme(next);
          setTheme(next);
        }}
      >
        {t(`app.theme.${next}`)}
      </Button>
    </div>
  );
}
