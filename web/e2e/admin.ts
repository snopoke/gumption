import type { Page } from "@playwright/test";

// The install's first user, created by signup.setup.ts.
export const admin = {
  name: "Ada Lovelace",
  email: "ada@example.com",
  password: "correct horse battery staple",
};

// Where signup.setup.ts saves the admin's session for the browser projects.
export const adminState = "test-results/.auth/admin.json";

// collectErrors records console and page errors, which include Content
// Security Policy violations. The browser logs a refused request as an
// error; a 401 from GET /api/v1/auth/session is how an anonymous visitor is
// told to log in, so only that one is expected and left out.
export function collectErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (msg) => {
    const expected401 =
      msg.text().includes("status of 401") && msg.location().url.endsWith("/api/v1/auth/session");
    if (msg.type() === "error" && !expected401) errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(err.message));
  return errors;
}
