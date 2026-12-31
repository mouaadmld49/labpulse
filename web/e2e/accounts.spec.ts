import { expect, test } from "@playwright/test";
import { password, signIn, signOut, totp, watchConsole } from "./helpers";

test("an administrator signs in, creates a technician, and rights apply", async ({ page }) => {
  const problems = watchConsole(page);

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
  await signOut(page);
  await signIn(page, "admin@ecole.ma");
  await page.getByLabel("Code").fill(recovery);
  await page.getByRole("button", { name: "Vérifier" }).click();
  await expect(page.getByRole("heading", { name: "Salles", exact: true })).toBeVisible();
  await signOut(page);

  // The technician sees neither the menu entry nor the data.
  await signIn(page, "karim@ecole.ma");
  await expect(page.getByRole("link", { name: "Salles" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Comptes" })).toHaveCount(0);
  await page.goto("/comptes");
  await expect(page.getByRole("alert")).toHaveText("Votre rôle ne permet pas cette action.");

  expect(problems).toEqual([]);
});
