import { expect, test } from "@playwright/test";
import { demoTender } from "./stack";

test("inbox lists the demo firm's matching notices and leaves out the rest", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText(/\d+ Ausschreibungen passen zu Ihrem Profil/)).toBeVisible();
  await expect(page.getByText(demoTender)).toBeVisible();
  await expect(page.getByText("Merken und öffnen").first()).toBeVisible();
  await expect(page.getByText(/Bayern|Unterhaltsreinigung|Kanal/)).toHaveCount(0);
});

test("the no-legal-advice notice is on every screen", async ({ page }) => {
  for (const route of ["/", "/tenders", "/documents", "/vault", "/settings", "/agents"]) {
    await page.goto(route);
    await expect(page.getByText("Keine Rechtsberatung", { exact: false })).toBeVisible();
  }
});
