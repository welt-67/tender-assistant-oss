import { expect, test } from "@playwright/test";
import { demoTender, demoTenderPDF } from "./stack";

test("a firm opens a tender, uploads its documents and downloads pre-filled forms", async ({ page }) => {
  await page.goto("/");
  const card = page.getByText(demoTender).locator("xpath=ancestor::div[.//*[@role='button']][1]");
  await card.getByRole("button", { name: /^(Merken und öffnen|Öffnen)$/ }).click();
  await expect(page).toHaveURL(/\/tenders\/[0-9a-f-]+$/);
  await expect(page.getByText(demoTender).first()).toBeVisible();

  const chooser = page.waitForEvent("filechooser");
  await page.getByText("Vergabeunterlagen hierher ziehen oder auswählen").click();
  await (await chooser).setFiles(demoTenderPDF);

  await expect(page.getByText("Angebotsfrist")).toBeVisible({ timeout: 45_000 });
  await expect(page.getByText("22.01.2027, 10:00").first()).toBeVisible();
  await expect(page.getByText("Qualität des Wartungskonzepts: 30 %, Preis: 70 %")).toBeVisible();
  await expect(page.getByText(/Mit Ihren Nachweisen abgeglichen: \d+ Lücken?/)).toBeVisible();
  await expect(page.getByText("Quelle S. 1").first()).toBeVisible();

  await page.getByText("Prüfen", { exact: true }).first().click();
  await expect(page.getByText(/^1 \/ \d+$/)).toBeVisible();
  await expect(page.getByText("Stimmt", { exact: true })).toBeVisible();
  await expect(page.getByText("Seite 1 von 4")).toBeVisible();

  await page.getByText("Unterlagen", { exact: true }).first().click();
  await expect(page.getByText("Eigenerklärung zur Eignung")).toBeVisible();
  await expect(page.getByText("Fehlt im Tresor: USt-IdNr.")).toBeVisible();
  const download = page.waitForEvent("download");
  await page.getByText("Entwurf herunterladen (DOCX)").first().click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/\.docx$/);
  const stream = await file.createReadStream();
  const head = await new Promise<Buffer>((resolve) => stream.once("data", (chunk) => resolve(Buffer.from(chunk))));
  expect(head.subarray(0, 2).toString()).toBe("PK");
});
