import { expect, test } from "@playwright/test";

test("settings show the AI budget of 100 euros and its usage", async ({ page }) => {
  await page.goto("/settings");
  await expect(page.getByText(/von 100\s€ KI-Budget verbraucht/)).toBeVisible();
  await expect(page.getByText("Letzte KI-Aufrufe")).toBeVisible();
});
