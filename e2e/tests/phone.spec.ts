import { expect, test } from "@playwright/test";
import { demoTender } from "./stack";

test("the inbox works on a phone", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText(demoTender)).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(1);
});
