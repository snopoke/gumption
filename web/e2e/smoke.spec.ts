import { expect, test, type Page } from "@playwright/test";

// Fail on any console error or page error, which includes Content Security
// Policy violations reported by the browser.
function collectErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(err.message));
  return errors;
}

test("the embedded SPA loads and reaches the API through the generated client", async ({ page }, info) => {
  const errors = collectErrors(page);
  const healthz = page.waitForResponse((res) => new URL(res.url()).pathname === "/healthz");
  await page.goto("/");

  await expect(page).toHaveTitle("Gumption");
  await expect(page.getByRole("heading", { name: "What's wrong, and where?" })).toBeVisible();
  await expect(page.getByText("No projects yet")).toBeVisible();
  expect((await healthz).status()).toBe(200);
  await expect(page.getByRole("status")).toHaveText("Server ok");

  const shot = `test-results/screenshots/overview-${info.project.name}.png`;
  await page.screenshot({ path: shot, fullPage: true });
  console.log(`screenshot: web/${shot}`);
  expect(errors).toEqual([]);
});

test("client routes are served index.html and the router shows not found", async ({ page }, info) => {
  const errors = collectErrors(page);
  const res = await page.goto("/projects/nope/runs");
  expect(res?.status()).toBe(200);
  await expect(page.getByRole("heading", { name: "Nothing here" })).toBeVisible();
  await page.getByRole("link", { name: "Back to the overview" }).click();
  await expect(page).toHaveURL("/");
  await expect(page.getByRole("heading", { name: "What's wrong, and where?" })).toBeVisible();

  const shot = `test-results/screenshots/not-found-${info.project.name}.png`;
  await page.goto("/projects/nope/runs");
  await expect(page.getByRole("heading", { name: "Nothing here" })).toBeVisible();
  await page.screenshot({ path: shot, fullPage: true });
  console.log(`screenshot: web/${shot}`);
  expect(errors).toEqual([]);
});

test("API paths stay with the API", async ({ request }) => {
  const res = await request.get("/api/v1/does-not-exist");
  expect(res.status()).toBe(404);
  expect(res.headers()["content-type"]).toContain("application/problem+json");
});
