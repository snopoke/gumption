import { expect, test as setup } from "@playwright/test";
import { admin, adminState, collectErrors } from "./admin";

// A new install sends its first visitor to sign-up; that user becomes the
// instance admin, and sign-up closes. Runs once, before the browser
// projects, which reuse the saved session.
setup("the first user signs up and becomes instance admin", async ({ page, request }) => {
  const errors = collectErrors(page);

  await page.goto("/");
  await expect(page).toHaveURL("/signup");
  await expect(page.getByRole("heading", { name: "Set up Gumption" })).toBeVisible();
  for (const scheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    const shot = `test-results/screenshots/signup-${scheme}.png`;
    await page.screenshot({ path: shot, fullPage: true });
    console.log(`screenshot: web/${shot}`);
  }
  await page.emulateMedia({ colorScheme: "light" });

  await page.getByLabel("Name").fill(admin.name);
  await page.getByLabel("Email").fill(admin.email);
  await page.getByLabel("Password").fill(admin.password);
  await page.getByRole("button", { name: "Create admin account" }).click();
  await expect(page).toHaveURL("/");
  await expect(page.getByRole("heading", { name: "What's wrong, and where?" })).toBeVisible();
  await expect(page.getByText(admin.name)).toBeVisible();

  const session = await page.request.get("/api/v1/auth/session");
  expect(session.status()).toBe(200);
  expect((await session.json()) as unknown).toMatchObject({ user: { email: admin.email, instance_admin: true } });

  // Sign-up is closed now, for everyone.
  const setup = await request.get("/api/v1/auth/setup");
  expect((await setup.json()) as unknown).toEqual({ signup_open: false });
  const second = await request.post("/api/v1/auth/signup", {
    data: { name: "Bob", email: "bob@example.com", password: admin.password },
  });
  expect(second.status()).toBe(403);

  await page.context().storageState({ path: adminState });
  expect(errors).toEqual([]);
});
