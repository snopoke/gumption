// Routes, composed from features. Features never import each other
// (dependency-cruiser); the app shell is where they meet.
import { createRootRoute, createRoute, createRouter, Link, Outlet } from "@tanstack/react-router";
import { ServerStatus } from "@/features/health";
import { NotFoundPage } from "@/features/not-found";
import { OverviewPage } from "@/features/overview";

function RootLayout() {
  return (
    <div className="flex min-h-svh flex-col">
      <header className="border-b">
        <div className="mx-auto flex h-14 w-full max-w-5xl items-center justify-between px-4">
          <Link to="/" className="flex items-center gap-2 font-semibold tracking-tight">
            <img src="/favicon.svg" alt="" className="size-6 dark:invert" />
            Gumption
          </Link>
          <ServerStatus />
        </div>
      </header>
      <main className="flex w-full flex-1 px-4 py-8">
        <Outlet />
      </main>
    </div>
  );
}

const rootRoute = createRootRoute({
  component: RootLayout,
  notFoundComponent: NotFoundPage,
});

const overviewRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  component: OverviewPage,
});

const routeTree = rootRoute.addChildren([overviewRoute]);

export function createAppRouter() {
  return createRouter({ routeTree, defaultPreload: "intent" });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}
