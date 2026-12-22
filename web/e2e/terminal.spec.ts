import { expect, test } from "@playwright/test";

import { mockApi } from "./mock-api";

test("terminal page attaches to the attacker box and sends resize and keystrokes", async ({ page }) => {
  await mockApi(page);
  const received: string[] = [];
  await page.routeWebSocket(/\/v1\/runs\/[^/]+\/terminal$/, (ws) => {
    ws.onMessage((message) => {
      if (typeof message === "string") {
        received.push(message); // control message
        ws.send(Buffer.from("root@attacker:~# "));
        return;
      }
      const text = message.toString();
      received.push(text);
      if (text.includes("\r")) ws.send(Buffer.from("\r\nuid=0(root)\r\nroot@attacker:~# "));
    });
  });

  await page.goto("/terminal/?run=11111111-0000-4000-8000-000000000000");
  await expect(page.getByTestId("terminal-state")).toContainText("Connected");
  await expect(page.locator(".xterm-rows")).toContainText("root@attacker:~#");

  await page.locator(".xterm-helper-textarea").focus();
  await page.keyboard.type("id");
  await page.keyboard.press("Enter");
  await expect(page.locator(".xterm-rows")).toContainText("uid=0(root)");
  expect(received[0]).toContain('"type":"resize"');
  expect(received.join("")).toContain("id");
});
