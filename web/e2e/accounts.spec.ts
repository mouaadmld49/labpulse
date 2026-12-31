import { createHmac } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";

const password = "mot de passe de test";

/** Plays the part of the authenticator app. */
function totp(secret: string, now = Date.now()) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const bits = [...secret.replaceAll(" ", "")]
    .map((c) => alphabet.indexOf(c).toString(2).padStart(5, "0"))
    .join("");
  const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => parseInt(b, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(now / 30_000)));
  const mac = createHmac("sha1", key).update(step).digest();
  const offset = (mac.at(-1) ?? 0) & 15;
  return String((mac.readUInt32BE(offset) & 0x7fffffff) % 1_000_000).padStart(6, "0");
}

async function signIn(page: Page, email: string, secret = password) {
  await page.getByLabel("Adresse e-mail").fill(email);
  await page.getByLabel("Mot de passe").fill(secret);
  await page.getByRole("button", { name: "Se connecter" }).click();
}

test("an administrator signs in, creates a technician, and rights apply", async ({ page }) => {
  const problems: string[] = [];
  page.on("console", (m) => {
    // The browser logs expected 4xx responses as errors.
    if (m.type() === "error" && !m.text().startsWith("Failed to load resource"))
      problems.push(m.text());
  });
  page.on("pageerror", (e) => problems.push(e.message));

  // The requested page is kept through the whole sign-in.
  await page.goto("/comptes");
  await signIn(page, "admin@ecole.ma", "mauvais mot de passe");
  await expect(page.getByRole("alert")).toHaveText("Adresse e-mail ou mot de passe incorrect.");
  await signIn(page, "admin@ecole.ma");

  await expect(page.getByRole("heading", { name: "Protéger votre compte" })).toBeVisible();
  const secret = (await page.locator("code").textContent()) ?? "";
  await page.getByLabel("Code").fill("000000");
  await page.getByRole("button", { name: "Activer" }).click();
  await expect(page.getByRole("alert")).toBeVisible();
  await page.getByLabel("Code").fill(totp(secret));
  await page.getByRole("button", { name: "Activer" }).click();

  await expect(page.getByRole("heading", { name: "Vos codes de secours" })).toBeVisible();
  await expect(page.getByRole("listitem")).toHaveCount(10);
  const recovery = (await page.getByRole("listitem").first().textContent()) ?? "";
  await page.getByRole("button", { name: "J'ai noté mes codes" }).click();

  await expect(page.getByRole("heading", { name: "Comptes" })).toBeVisible();
  await page.getByRole("button", { name: "Ajouter un compte" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Nom").fill("Karim");
  await dialog.getByLabel("Adresse e-mail").fill("karim@ecole.ma");
  await dialog.getByLabel("Mot de passe").fill(password);
  await dialog.getByRole("button", { name: "Enregistrer" }).click();
  await expect(page.getByRole("row", { name: /Karim.*Technicien/ })).toBeVisible();

  // Arabic layout, kept after a reload.
  await page.getByRole("button", { name: "العربية" }).click();
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("dir", "rtl");
  await expect(page.getByRole("heading", { name: "الحسابات" })).toBeVisible();
  await page.getByRole("button", { name: "Français" }).click();

  // Second sign-in, with a recovery code.
  await page.getByRole("button", { name: "Se déconnecter" }).click();
  await signIn(page, "admin@ecole.ma");
  await page.getByLabel("Code").fill(recovery);
  await page.getByRole("button", { name: "Vérifier" }).click();
  await expect(page.getByRole("heading", { name: "Comptes" })).toBeVisible();
  await page.getByRole("button", { name: "Se déconnecter" }).click();

  // The technician sees neither the menu entry nor the data.
  await signIn(page, "karim@ecole.ma");
  await expect(page.getByRole("link", { name: "Salles" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Comptes" })).toHaveCount(0);
  await expect(page.getByRole("alert")).toHaveText("Votre rôle ne permet pas cette action.");

  expect(problems).toEqual([]);
});
