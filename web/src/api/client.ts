// The only way the UI reaches the server. Features call the public API
// through this client, which is typed by src/api/gen/schema.gen.ts
// (generated from api/openapi.yaml by `just gen`). ESLint forbids `fetch`
// and other network globals everywhere else, and dependency-cruiser forbids
// importing openapi-fetch outside src/api.
import createClient, { type Client, type ClientOptions } from "openapi-fetch";
import type { paths } from "./gen/schema.gen";

export type ApiClient = Client<paths>;

// The header that carries the session's CSRF token (api/openapi.yaml ->
// Session.csrf_token). The server refuses unsafe requests authenticated by
// the session cookie without it.
export const csrfHeader = "X-CSRF-Token";

const safeMethods = new Set(["GET", "HEAD", "OPTIONS"]);

// Each client's current CSRF token, set when a session starts or is read.
const csrfTokens = new WeakMap<ApiClient, string>();

// setCsrfToken records the session's CSRF token, which the client then sends
// on every POST, PUT, PATCH and DELETE; undefined forgets it (logout).
export function setCsrfToken(client: ApiClient, token: string | undefined): void {
  if (token === undefined) {
    csrfTokens.delete(client);
  } else {
    csrfTokens.set(client, token);
  }
}

// The SPA is served by the same binary as the API, so requests go to the
// page's own origin, and the browser sends the session cookie with them.
export function createApiClient(options: ClientOptions = {}): ApiClient {
  const client = createClient<paths>({ baseUrl: window.location.origin, ...options });
  client.use({
    onRequest({ request }) {
      const token = csrfTokens.get(client);
      if (token !== undefined && !safeMethods.has(request.method)) {
        request.headers.set(csrfHeader, token);
      }
      return request;
    },
  });
  return client;
}
