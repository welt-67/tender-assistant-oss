import { expect, test } from "@playwright/test";
import { mailpitURL } from "./stack";

type MailpitList = { messages: { Subject: string; To: { Address: string }[] }[] };

test("the daily digest email with the matching notices reaches the firm's mailbox", async ({ page, request }) => {
  await page.goto("/");
  await page.getByText("Tages-E-Mail jetzt senden (Demo)").click();

  await expect
    .poll(async () => {
      const list = (await (await request.get(`${mailpitURL}/api/v1/messages`)).json()) as MailpitList;
      return list.messages.filter((m) => /\d+ neue passende Ausschreibungen/.test(m.Subject)).length;
    })
    .toBeGreaterThan(0);
});
