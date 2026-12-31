import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { devices, expect, test } from "@playwright/test";
import { firstSignIn, signIn, signOut, watchConsole } from "./helpers";

// Runs after rooms.spec.ts, which creates the room SIM1 and its six computers.
test("from the QR code on a phone to the end of the repair", async ({ page, browser }) => {
  test.setTimeout(90_000);
  const problems = watchConsole(page);
  await page.goto("/");
  await firstSignIn(page, "tickets@ecole.ma");

  // The labels to print.
  await page.goto("/salles/SIM1/etiquettes");
  await expect(page.getByText("SIM1-PC01")).toBeVisible();
  await expect(page.getByRole("alert")).toContainText("localhost");
  const url = await page.evaluate(async () => {
    const rooms = (await (await fetch("/api/v1/rooms")).json()) as {
      items: { id: string; code: string }[];
    };
    const room = rooms.items.find((r) => r.code === "SIM1");
    const codes = (await (await fetch(`/api/v1/rooms/${room?.id}/qr-codes`)).json()) as {
      items: { label: string; url: string }[];
    };
    return codes.items.find((c) => c.label === "SIM1-PC01")?.url ?? "";
  });
  expect(url).toMatch(/^http:\/\/localhost:\d+\/r\/[a-z0-9]{16}$/);
  await page.getByRole("link", { name: "Salles" }).click();

  // A pupil's phone: no account, no cookie, the separate HTTP port.
  const { userAgent, viewport, isMobile, hasTouch, deviceScaleFactor } = devices["Pixel 5"];
  const pixel = { userAgent, viewport, isMobile, hasTouch, deviceScaleFactor };
  const visitor = await browser.newContext({ ...pixel, locale: "fr-FR" });
  const phone = await visitor.newPage();
  const phoneProblems = watchConsole(phone);
  // A photo as large as those of a real phone, drawn by the browser.
  const big = await phone.evaluate(async () => {
    const canvas = document.createElement("canvas");
    canvas.width = 4000;
    canvas.height = 3000;
    const c = canvas.getContext("2d");
    if (!c) return [];
    const noise = c.createImageData(4000, 3000);
    for (let i = 0; i < noise.data.length; i++)
      noise.data[i] = i % 4 === 3 ? 255 : Math.random() * 255;
    c.putImageData(noise, 0, 0);
    const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, "image/jpeg", 0.9));
    return blob ? [...new Uint8Array(await blob.arrayBuffer())] : [];
  });
  expect(big.length).toBeGreaterThan(5 * 1024 * 1024); // refused without the reduction
  let weight = 0;
  phone.on("response", async (r) => {
    if (r.url().startsWith("http") && r.request().method() === "GET")
      weight += (await r.body().catch(() => "")).length;
  });
  const started = Date.now();
  await phone.goto(url);
  await expect(phone.getByText("SIM1-PC01")).toBeVisible();
  await phone.getByText("Ne démarre pas").click();
  await phone.getByText("Ajouter une photo").click();
  await phone
    .getByLabel("Photo")
    .setInputFiles({ name: "IMG_1.jpg", mimeType: "image/jpeg", buffer: Buffer.from(big) });
  await phone.getByLabel("Commentaire").fill("Aucune lumière ne s'allume");
  await phone.getByRole("button", { name: "Envoyer" }).click();
  await expect(phone.getByRole("heading", { name: "Merci" })).toBeVisible();
  console.log(`report sent in ${Date.now() - started} ms, page of ${Math.round(weight / 1024)} KB`);
  expect(weight).toBeLessThan(100 * 1024);
  expect(phoneProblems).toEqual([]);

  // An old phone, without JavaScript: the photo is too large, but nothing else is lost.
  const old = await browser.newContext({ ...pixel, locale: "ar-MA", javaScriptEnabled: false });
  const oldPhone = await old.newPage();
  await oldPhone.goto(url);
  await oldPhone.getByText("لوحة المفاتيح أو الفأرة").click();
  await oldPhone.getByText("إضافة صورة أو تعليق").click();
  await oldPhone
    .getByLabel("صورة")
    .setInputFiles({ name: "IMG_2.jpg", mimeType: "image/jpeg", buffer: Buffer.from(big) });
  await oldPhone.getByLabel("تعليق").fill("المفتاح A لا يعمل");
  await oldPhone.getByRole("button", { name: "إرسال" }).click();
  await expect(oldPhone.getByRole("alert")).toContainText("5 ميغابايت");
  await expect(oldPhone.getByLabel("تعليق")).toHaveValue("المفتاح A لا يعمل");
  await oldPhone.getByRole("button", { name: "إرسال" }).click();
  await expect(oldPhone.getByRole("heading", { name: "شكرًا" })).toBeVisible();
  await old.close();

  // Nothing else is served without encryption.
  const base = new URL(url).origin;
  for (const path of ["/", "/api/v1/auth/session", "/ca.crt", "/healthz", "/r/../api/v1/rooms"])
    expect((await visitor.request.get(base + path)).status(), path).toBe(404);
  await visitor.close();

  // The ticket arrives by itself on the manager's screen.
  await expect(page.getByRole("link", { name: "Tickets 2" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Tickets urgents" })).toBeVisible();
  await page.getByRole("link", { name: /SIM1-PC01.*Ne démarre pas/ }).click();
  await expect(page.getByText("Aucune lumière ne s'allume")).toBeVisible();
  const photo = page.getByRole("img", { name: "Photo du problème 1" });
  await expect
    .poll(() => photo.evaluate((i) => (i instanceof HTMLImageElement ? i.naturalWidth : 0)))
    .toBe(1600);
  await page.getByLabel("Confié à").selectOption({ label: "Tarik" });
  await expect(page.getByText("Confié à Tarik")).toBeVisible();
  await signOut(page);

  // The technician repairs.
  await signIn(page, "tarik@ecole.ma");
  await page.getByRole("link", { name: "Tickets 2" }).click();
  await page.getByRole("button", { name: "Mes tickets" }).click();
  await page.getByRole("link", { name: /SIM1-PC01/ }).click();
  await page.getByRole("button", { name: "Commencer" }).click();
  await page.getByLabel("Ajouter un commentaire").fill("Alimentation hors service");
  await page.getByRole("button", { name: "Envoyer" }).click();
  await expect(page.getByRole("list").getByText("Alimentation hors service")).toBeVisible();
  await page.getByRole("button", { name: "Fermer le ticket" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Panne réparée").check();
  await dialog.getByLabel("Ce qui a été fait").fill("Alimentation remplacée");
  await dialog.getByRole("button", { name: "Fermer le ticket" }).click();
  await expect(page.getByText("Ticket fermé : Panne réparée")).toBeVisible();
  await page.getByRole("link", { name: "Tickets" }).click();
  await page.getByRole("button", { name: "Mes tickets" }).click();
  await expect(page.getByText("Aucun ticket ne correspond")).toBeVisible();
  await page.getByRole("button", { name: "Fermés" }).click();
  await expect(page.getByRole("link", { name: /SIM1-PC01.*Panne réparée/ })).toBeVisible();

  expect(problems).toEqual([]);
});

test("a room is checked before an exam, then the report is exported in Arabic", async ({
  page,
}, info) => {
  test.setTimeout(90_000);
  const problems = watchConsole(page);
  // The power is back since rooms.spec.ts.
  execFileSync("docker", ["start", process.env.LABPULSE_SIMULATOR ?? ""]);
  await page.goto("/salles/SIM1");
  await firstSignIn(page, "examens@ecole.ma");
  await expect(page.getByRole("button", { name: "En ligne 6" })).toBeVisible({ timeout: 40_000 });

  await page.getByRole("link", { name: "Examens" }).click();
  await page.getByLabel("Salle").selectOption({ label: "Salle de test" });
  await page.getByRole("button", { name: "Lancer le contrôle" }).click();
  await expect(page.getByText("Prêts : 6 sur 6")).toBeVisible();
  await expect(page.getByText("Tous les postes sont prêts.")).toBeVisible();

  // One computer is taken away for repair.
  await page.getByRole("link", { name: "Salles" }).click();
  await page.getByRole("link", { name: /Salle de test SIM1/ }).click();
  await page.getByRole("link", { name: "PC03" }).click();
  await page.getByRole("button", { name: "Mettre en maintenance" }).click();
  await expect(page.getByRole("button", { name: "Remettre en service" })).toBeVisible();

  // Tomorrow's exam.
  await page.getByRole("link", { name: "Examens" }).click();
  await page.getByRole("button", { name: "Annoncer un examen" }).click();
  const tomorrow = await page.evaluate(() => {
    const d = new Date(Date.now() + 24 * 3600_000);
    const two = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
  });
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Nom de l'examen").fill("Examen régional");
  await dialog.getByLabel("Salle").selectOption({ label: "Salle de test" });
  await dialog.getByLabel("Début").fill(`${tomorrow}T09:00`);
  await dialog.getByLabel("Fin").fill(`${tomorrow}T11:00`);
  await dialog.getByRole("button", { name: "Enregistrer" }).click();
  await expect(page.getByText("Bientôt ou en cours")).toBeVisible();
  await page.getByRole("button", { name: "Contrôler", exact: true }).click();
  await page.getByRole("button", { name: "Refaire le contrôle" }).click();
  await expect(page.getByText("Prêts : 5 sur 6")).toBeVisible();
  await expect(page.getByRole("listitem").filter({ hasText: "SIM1-PC03" })).toContainText(
    "En maintenance",
  );
  await expect(page.getByText(/Dernier contrôle : 5 sur 6/)).toBeVisible();

  // The keyboard ticket of the old phone, normal until now, has become urgent.
  await page.getByRole("link", { name: /^Tickets/ }).click();
  await expect(page.getByRole("link", { name: /SIM1-PC01.*Clavier/ })).toContainText("P2 Urgent");
  await expect(page.getByRole("link", { name: /SIM1-PC01.*Clavier/ })).toContainText(
    "Examen bientôt",
  );

  // The report, in Arabic.
  await page.getByRole("link", { name: "Rapports" }).click();
  await expect(page.getByRole("heading", { name: "Postes à surveiller" })).toBeVisible();
  await page.getByLabel("Langue du fichier").selectOption("ar");
  for (const [button, extension, start] of [
    ["Télécharger en PDF", "pdf", "%PDF-"],
    ["Télécharger en Excel", "xlsx", "PK"],
  ] as const) {
    const [file] = await Promise.all([
      page.waitForEvent("download"),
      page.getByRole("button", { name: button }).click(),
    ]);
    expect(file.suggestedFilename()).toMatch(
      new RegExp(`^labpulse_\\d{4}-\\d\\d-\\d\\d_\\d{4}-\\d\\d-\\d\\d\\.${extension}$`),
    );
    const path = info.outputPath(`report.${extension}`);
    await file.saveAs(path);
    const data = readFileSync(path);
    expect(data.subarray(0, start.length).toString()).toBe(start);
    expect(data.length).toBeGreaterThan(5_000);
  }
  expect(problems).toEqual([]);
});
