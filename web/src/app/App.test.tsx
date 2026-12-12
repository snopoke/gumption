import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { createApiClient } from "@/api";
import { App } from "./App";

interface Call {
  method: string;
  path: string;
  csrf: string | null;
  body: string;
}

const user = {
  id: "0193e8a4-0000-7000-8000-000000000001",
  email: "ada@example.com",
  name: "Ada Lovelace",
  instance_admin: true,
  created_at: "2026-12-12T10:00:00Z",
};
const session = { user, expires_at: "2026-12-26T10:00:00Z", csrf_token: "csrf-1" };

function problem(status: number, detail: string): Response {
  return new Response(JSON.stringify({ type: "about:blank", title: "x", status, detail }), {
    status,
    headers: { "Content-Type": "application/problem+json" },
  });
}

// A fake server: one install with `users` users, `loggedIn` whether the
// browser holds a session. Records every call.
function fakeServer(state: { users: number; loggedIn: boolean }) {
  const calls: Call[] = [];
  const route = (method: string, path: string, body: string): Response => {
    if (path === "/healthz") return Response.json({ status: "ok" });
    if (path === "/api/v1/auth/setup") return Response.json({ signup_open: state.users === 0 });
    if (path === "/api/v1/auth/session" && method === "GET") {
      return state.loggedIn ? Response.json(session) : problem(401, "log in");
    }
    if (path === "/api/v1/auth/session" && method === "DELETE") {
      state.loggedIn = false;
      return new Response(null, { status: 204 });
    }
    if (path === "/api/v1/auth/signup") {
      if (state.users > 0) return problem(403, "sign-up is closed");
      state.users = 1;
      state.loggedIn = true;
      return Response.json(session, { status: 201 });
    }
    if (path === "/api/v1/auth/login") {
      const { password } = JSON.parse(body) as { password: string };
      if (password !== "correct horse battery") return problem(401, "wrong email or password");
      state.loggedIn = true;
      return Response.json(session);
    }
    return problem(404, "no such route");
  };
  const client = createApiClient({
    baseUrl: "http://gumption.test",
    fetch: async (req: Request) => {
      const body = await req.text();
      const path = new URL(req.url).pathname;
      calls.push({ method: req.method, path, csrf: req.headers.get("X-CSRF-Token"), body });
      return route(req.method, path, body);
    },
  });
  return { client, calls };
}

function fill(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

beforeEach(() => {
  window.history.replaceState(null, "", "/");
  // The router restores scroll positions; jsdom does not implement scrolling.
  window.scrollTo = () => undefined;
});
afterEach(cleanup);

describe("authentication in the app shell", () => {
  it("sends the first visitor to sign-up and lets the new admin in", async () => {
    const { client, calls } = fakeServer({ users: 0, loggedIn: false });
    render(<App client={client} />);
    expect(await screen.findByRole("heading", { name: "Set up Gumption" })).toBeDefined();
    fill("Name", "Ada Lovelace");
    fill("Email", "ada@example.com");
    fill("Password", "correct horse battery");
    fireEvent.click(screen.getByRole("button", { name: "Create admin account" }));
    expect(await screen.findByRole("heading", { name: "What's wrong, and where?" })).toBeDefined();
    expect(screen.getByText("Ada Lovelace")).toBeDefined();
    const signUp = calls.find((c) => c.path === "/api/v1/auth/signup");
    expect(JSON.parse(signUp?.body ?? "{}")).toEqual({
      name: "Ada Lovelace",
      email: "ada@example.com",
      password: "correct horse battery",
    });
  });

  it("sends a visitor to login once a user exists and shows a wrong password", async () => {
    const { client } = fakeServer({ users: 1, loggedIn: false });
    render(<App client={client} />);
    expect(await screen.findByRole("heading", { name: "Log in to Gumption" })).toBeDefined();
    expect(screen.getByText("New here? Ask an admin of this install for an invite.")).toBeDefined();
    fill("Email", "ada@example.com");
    fill("Password", "wrong password!");
    fireEvent.click(screen.getByRole("button", { name: "Log in" }));
    expect((await screen.findByRole("alert")).textContent).toContain("wrong email or password");
    fill("Password", "correct horse battery");
    fireEvent.click(screen.getByRole("button", { name: "Log in" }));
    expect(await screen.findByRole("heading", { name: "What's wrong, and where?" })).toBeDefined();
  });

  it("logs out with the session's CSRF token and returns to login", async () => {
    const { client, calls } = fakeServer({ users: 1, loggedIn: true });
    render(<App client={client} />);
    expect(await screen.findByRole("heading", { name: "What's wrong, and where?" })).toBeDefined();
    fireEvent.click(await screen.findByRole("button", { name: "Log out" }));
    expect(await screen.findByRole("heading", { name: "Log in to Gumption" })).toBeDefined();
    const del = calls.find((c) => c.method === "DELETE");
    expect(del?.csrf).toBe("csrf-1");
    expect(calls.filter((c) => c.method === "GET").every((c) => c.csrf === null)).toBe(true);
  });

  it("says so when the session cannot be checked", async () => {
    const client = createApiClient({
      baseUrl: "http://gumption.test",
      fetch: (req: Request) =>
        Promise.resolve(
          new URL(req.url).pathname === "/healthz"
            ? Response.json({ status: "ok" })
            : problem(503, "the user store is unavailable"),
        ),
    });
    render(<App client={client} />);
    expect((await screen.findByRole("alert")).textContent).toContain("the user store is unavailable");
  });
});
