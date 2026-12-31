import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Preferences } from "../components/Preferences";
import { errorKey, I18nProvider } from "./index";
import { ar } from "./ar";
import { fr, type MessageKey } from "./fr";

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
});
afterEach(cleanup);

const placeholders = (text: string) => (text.match(/\{\w+\}/g) ?? []).sort();

test("every message is translated, with the same placeholders", () => {
  expect(Object.keys(ar).sort()).toEqual(Object.keys(fr).sort());
  for (const key of Object.keys(fr) as MessageKey[]) {
    expect(ar[key].trim(), key).not.toBe("");
    expect(placeholders(ar[key]), key).toEqual(placeholders(fr[key]));
    if (key !== "app.language") expect(ar[key], key).toMatch(/[\u0600-\u06ff]/);
  }
});

test("switching to Arabic changes the text, the language and the direction", async () => {
  render(
    <I18nProvider>
      <Preferences />
    </I18nProvider>,
  );
  expect(document.documentElement.dir).toBe("ltr");
  await userEvent.click(screen.getByRole("button", { name: "العربية" }));
  expect(document.documentElement.dir).toBe("rtl");
  expect(document.documentElement.lang).toBe("ar");
  expect(screen.getByRole("button", { name: "Français" })).toBeTruthy();
  expect(localStorage.getItem("labpulse.locale")).toBe("ar");
});

test("an unknown error code has a readable message", () => {
  expect(errorKey("email_taken")).toBe("error.email_taken");
  expect(errorKey("something_new")).toBe("error.unknown");
});
