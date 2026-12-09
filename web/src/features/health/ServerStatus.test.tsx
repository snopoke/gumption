import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { ApiProvider, createApiClient } from "@/api";
import { ServerStatus } from "./ServerStatus";

// A client whose fetch answers every request with `respond`, recording URLs.
function stubClient(respond: () => Response) {
  const urls: string[] = [];
  const client = createApiClient({
    baseUrl: "http://gumption.test",
    fetch: (req: Request) => {
      urls.push(req.url);
      return Promise.resolve(respond());
    },
  });
  return { client, urls };
}

function renderWith(respond: () => Response) {
  const { client, urls } = stubClient(respond);
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <ApiProvider client={client}>
      <QueryClientProvider client={queryClient}>
        <ServerStatus />
      </QueryClientProvider>
    </ApiProvider>,
  );
  return urls;
}

afterEach(cleanup);

describe("ServerStatus", () => {
  it("calls GET /healthz through the generated client and shows the status", async () => {
    const urls = renderWith(() => Response.json({ status: "ok" }));
    expect(await screen.findByText("Server ok")).toBeDefined();
    expect(urls).toEqual(["http://gumption.test/healthz"]);
  });

  it("shows the server as unreachable when the probe fails", async () => {
    renderWith(
      () =>
        new Response(JSON.stringify({ type: "about:blank", title: "Bad Gateway", status: 502 }), {
          status: 502,
          headers: { "Content-Type": "application/problem+json" },
        }),
    );
    const badge = await screen.findByText("Server unreachable");
    expect(badge.getAttribute("title")).toBe("GET /healthz answered 502");
  });
});
