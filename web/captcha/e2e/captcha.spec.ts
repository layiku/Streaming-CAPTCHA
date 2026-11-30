import { test, expect } from "@playwright/test";

// All tests load the fixture page which calls solveCaptcha() automatically.
// The fixture exposes two DOM signals:
//   #status  — "loading" → "connecting" → "done" | "error:<msg>"
//   #result  — JSON-stringified VerifyResult on success, empty otherwise

test("canvas is rendered into the container", async ({ page }) => {
  await page.goto("/");
  // solveCaptcha() appends a <canvas> to #captcha-container.
  const canvas = page.locator("#captcha-container canvas");
  await expect(canvas).toBeVisible({ timeout: 15_000 });
  await expect(canvas).toHaveAttribute("width", "320");
  await expect(canvas).toHaveAttribute("height", "240");
});

test("status transitions to connecting after WebRTC offer is sent", async ({
  page,
}) => {
  await page.goto("/");
  // #status moves to 'connecting' once the DataChannel is registered
  // (i.e. after the SDP offer/answer exchange completes).
  await expect(page.locator("#status")).toHaveText("connecting", {
    timeout: 15_000,
  });
});

test("click produces a VerifyResult with expected fields", async ({ page }) => {
  await page.goto("/");

  const canvas = page.locator("#captcha-container canvas");

  // Wait until the server has sent SessionMeta — the fixture sets
  // data-state="ready" on the canvas when the challenge message arrives.
  // This ensures dc and meta are both set before we click.
  await expect(canvas).toHaveAttribute("data-state", "ready", {
    timeout: 15_000,
  });

  // Move the mouse across the canvas to generate behavioral samples.
  const box = await canvas.boundingBox();
  if (!box) throw new Error("canvas bounding box is null");

  // Sweep horizontally to accumulate mouse-move samples.
  for (let x = box.x + 20; x < box.x + box.width - 20; x += 30) {
    await page.mouse.move(x, box.y + box.height / 2);
  }

  // Click the canvas — this sends the VerifyMessage.
  await canvas.click({ position: { x: box.width / 2, y: box.height / 2 } });

  // Wait for the VerifyResult to arrive (status = 'done').
  await expect(page.locator("#status")).toHaveText("done", { timeout: 20_000 });

  // Parse the result and assert structural correctness.
  const raw = await page.locator("#result").textContent();
  expect(raw).not.toBeNull();
  const result = JSON.parse(raw!);

  expect(result).toHaveProperty("type", "result");
  expect(typeof result.pass).toBe("boolean");
  expect(typeof result.reason).toBe("string");
  expect(typeof result.escalate).toBe("boolean");
});
