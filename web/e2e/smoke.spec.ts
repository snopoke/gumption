import { expect, test } from "@playwright/test";
import { admin, collectErrors } from "./admin";

// The browser projects start logged in as the admin (signup.setup.ts).

test("the embedded SPA loads and reaches the API through the generated client", async ({ page }, info) => {
  const errors = collectErrors(page);
  const healthz = page.waitForResponse((res) => new URL(res.url()).pathname === "/healthz");
  await page.goto("/");

  await expect(page).toHaveTitle("Gumption");
  await expect(page.getByRole("heading", { name: "What's wrong, and where?" })).toBeVisible();
  await expect(page.getByText("No projects yet")).toBeVisible();
  expect((await healthz).status()).toBe(200);
  await expect(page.getByRole("status")).toHaveText("Server ok");
  await expect(page.getByText(admin.name)).toBeVisible();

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

test.describe("logged out", () => {
  test.use({ storageState: { cookies: [], origins: [] } });

  test("a visitor is sent to login, and logs in and out", async ({ page }, info) => {
    const errors = collectErrors(page);
    await page.goto("/");
    await expect(page).toHaveURL("/login");
    await expect(page.getByRole("heading", { name: "Log in to Gumption" })).toBeVisible();
    await expect(page.getByText("Ask an admin of this install for an invite")).toBeVisible();
    const shot = `test-results/screenshots/login-${info.project.name}.png`;
    await page.screenshot({ path: shot, fullPage: true });
    console.log(`screenshot: web/${shot}`);

    await page.getByLabel("Email").fill(admin.email);
    await page.getByLabel("Password").fill("not the password");
    const refused = page.waitForResponse((res) => new URL(res.url()).pathname === "/api/v1/auth/login");
    await page.getByRole("button", { name: "Log in" }).click();
    expect((await refused).status()).toBe(401);
    await expect(page.getByRole("alert")).toHaveText("wrong email or password");
    const errShot = `test-results/screenshots/login-error-${info.project.name}.png`;
    await page.screenshot({ path: errShot, fullPage: true });
    console.log(`screenshot: web/${errShot}`);

    await page.getByLabel("Password").fill(admin.password);
    await page.getByRole("button", { name: "Log in" }).click();
    await expect(page).toHaveURL("/");
    await expect(page.getByRole("heading", { name: "What's wrong, and where?" })).toBeVisible();
    const cookie = (await page.context().cookies()).find((c) => c.name === "gumption_session");
    expect(cookie?.httpOnly).toBe(true);
    expect(cookie?.sameSite).toBe("Lax");

    await page.getByRole("button", { name: "Log out" }).click();
    await expect(page).toHaveURL("/login");
    expect((await page.request.get("/api/v1/auth/session")).status()).toBe(401);
    expect(errors.filter((e) => !e.includes("status of 401"))).toEqual([]);
  });

  test("the API refuses requests without a session", async ({ request }) => {
    const res = await request.get("/api/v1/auth/session");
    expect(res.status()).toBe(401);
    expect(res.headers()["content-type"]).toContain("application/problem+json");
  });
});
