import { execFileSync } from "node:child_process";
import { expect, test } from "@playwright/test";
import { firstSignIn, password, signIn, signOut, watchConsole } from "./helpers";

const simulator = process.env.LABPULSE_SIMULATOR ?? "";

test("from an empty school to a live room, until the power is cut", async ({ page }) => {
  test.setTimeout(150_000);
  const problems = watchConsole(page);
  await page.goto("/");
  await firstSignIn(page, "salles@ecole.ma");

  // Six computers wait for a place; creating their room is enough.
  await expect(page.getByRole("link", { name: "À placer 6" })).toBeVisible({ timeout: 20_000 });
  await page.getByRole("button", { name: "Ajouter une salle" }).click();
  await page.getByLabel("Code de la salle").fill("sim1");
  await page.getByLabel("Nom", { exact: true }).fill("Salle de test");
  await page.getByLabel("Postes par rangée").fill("3");
  await page.getByLabel("Nombre de rangées").fill("3");
  await page.getByRole("button", { name: "Enregistrer" }).click();
  await expect(page.getByRole("heading", { name: "Salle de test" })).toBeVisible();
  await expect(page.getByRole("button", { name: "En ligne 6" })).toBeVisible({ timeout: 20_000 });

  // The plan: mouse, then keyboard.
  await page.getByRole("link", { name: "Modifier le plan" }).click();
  const seat = (row: number, place: number) =>
    page.getByRole("button", { name: `Rangée ${row}, place ${place}, libre` });
  await page.getByRole("button", { name: "Ranger par code" }).click();
  await page.getByRole("button", { name: "PC01" }).dragTo(seat(3, 3));
  await expect(page.getByRole("status")).toHaveText("SIM1-PC01 : rangée 3, place 3");
  await page.getByRole("button", { name: "PC02" }).focus();
  await page.keyboard.press("ArrowLeft");
  await expect(page.getByRole("status")).toHaveText("SIM1-PC02 : rangée 1, place 1");
  await page.getByRole("button", { name: "PC03" }).click();
  await seat(3, 1).click();
  await expect(page.getByRole("status")).toHaveText("SIM1-PC03 : rangée 3, place 1");
  await page.getByRole("button", { name: "Enregistrer" }).click();
  await expect(page.getByRole("link", { name: "Modifier le plan" })).toBeVisible();
  await page.reload();
  const box = async (name: string) => {
    const b = await page.getByRole("link", { name }).boundingBox();
    if (!b) throw new Error(`${name} is not displayed`);
    return b;
  };
  expect((await box("PC01")).x).toBeGreaterThan((await box("PC03")).x);
  // The plan is a picture of the room: it must not be mirrored in Arabic.
  await page.getByRole("button", { name: "العربية" }).click();
  await expect(page.locator("html")).toHaveAttribute("dir", "rtl");
  expect((await box("PC01")).x).toBeGreaterThan((await box("PC03")).x);
  await page.getByRole("button", { name: "Français" }).click();

  // Open all week, so that this test can run at any time.
  await page.getByRole("link", { name: "Alertes et horaires" }).click();
  await page.getByRole("checkbox", { name: "dimanche" }).check();
  for (const day of ["lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi", "dimanche"]) {
    await page.getByLabel(`${day}, ouverture`).fill("00:00");
    await page.getByLabel(`${day}, fermeture`).fill("23:59");
  }
  const save = page.getByRole("button", { name: "Enregistrer" });
  await save.first().click();
  await expect(page.getByText("Enregistré.")).toHaveCount(1);
  await page
    .getByRole("group", { name: /Disque plein/ })
    .getByLabel("Fin en dessous de")
    .fill("97");
  await save.last().click();
  await expect(page.getByRole("alert")).toContainText("Un seuil n'est pas possible");
  await page
    .getByRole("group", { name: /Disque plein/ })
    .getByLabel("Fin en dessous de")
    .fill("88");
  await save.last().click();
  await expect(page.getByText("Enregistré.")).toHaveCount(2);
  await page.getByRole("link", { name: "Salle de test" }).click();

  // One computer.
  await page.getByRole("link", { name: "PC01" }).click();
  await expect(page.getByRole("heading", { name: "SIM1-PC01" })).toBeVisible();
  await expect(page.getByText("Simulated processor")).toBeVisible();
  await expect(page.getByText("100 sur 100")).toBeVisible();
  await page.getByRole("button", { name: "Modifier l'année" }).click();
  await page.getByRole("spinbutton", { name: "Année d'achat" }).fill("2015");
  await save.click();
  await expect(page.getByText("90 sur 100")).toBeVisible();
  await page.getByRole("button", { name: "Mettre en maintenance" }).click();
  await expect(page.getByText("En maintenance", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Remettre en service" }).click();
  await expect(page.getByText("En ligne", { exact: true })).toBeVisible();

  // An installation key, and a technician who sees this room only.
  await page.getByRole("link", { name: "À placer" }).click();
  await page.getByRole("button", { name: "Installer l'agent" }).click();
  await page.getByRole("button", { name: "Créer la clé" }).click();
  await expect(page.getByText("labpulse-agent.exe install -server https://")).toBeVisible();
  await page.getByRole("button", { name: "Fermer" }).click();
  await page.getByRole("link", { name: "Salles" }).click();
  await page.getByRole("button", { name: "Ajouter une salle" }).click();
  await page.getByLabel("Code de la salle").fill("S2");
  await page.getByLabel("Nom", { exact: true }).fill("Salle interdite");
  await page.getByRole("button", { name: "Enregistrer" }).click();
  await expect(page.getByText("Aucun poste dans cette salle")).toBeVisible();
  await page.getByRole("link", { name: "Comptes" }).click();
  await page.getByRole("button", { name: "Ajouter un compte" }).click();
  await page.getByLabel("Nom", { exact: true }).fill("Tarik");
  await page.getByLabel("Adresse e-mail").fill("tarik@ecole.ma");
  await page.getByLabel("Mot de passe").fill(password);
  await page.getByLabel("Salle de test").check();
  await page.getByRole("button", { name: "Enregistrer" }).click();
  await expect(page.getByRole("row", { name: /Tarik/ })).toBeVisible();
  await signOut(page);
  await signIn(page, "tarik@ecole.ma");
  await expect(page.getByText("Tout fonctionne normalement.")).toBeVisible();
  await expect(page.getByText("Salle interdite")).toHaveCount(0);

  // The end of phase 3: an unplugged computer is shown in less than 45 s,
  // without touching the page.
  execFileSync("docker", ["kill", simulator]);
  const cut = Date.now();
  await expect(page.getByText("Postes à vérifier : 6")).toBeVisible({ timeout: 45_000 });
  console.log(`power cut shown after ${Math.round((Date.now() - cut) / 1000)} s`);

  // One incident for the room, not six alerts.
  await expect(page.getByText("Salle : réseau ou courant")).toBeVisible({ timeout: 20_000 });
  await page.getByRole("link", { name: "Alertes 1" }).click();
  await expect(page.getByText("Postes touchés : 6.")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole("button", { name: /Je m'occupe/ })).toHaveCount(0); // a technician
  await signOut(page);

  expect(problems).toEqual([]);
});
