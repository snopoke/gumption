// The only way the UI reaches the server. Features call the public API
// through this client, which is typed by src/api/gen/schema.gen.ts
// (generated from api/openapi.yaml by `just gen`). ESLint forbids `fetch`
// and other network globals everywhere else, and dependency-cruiser forbids
// importing openapi-fetch outside src/api.
import createClient, { type Client, type ClientOptions } from "openapi-fetch";
import type { paths } from "./gen/schema.gen";

export type ApiClient = Client<paths>;

// The SPA is served by the same binary as the API, so requests go to the
// page's own origin.
export function createApiClient(options: ClientOptions = {}): ApiClient {
  return createClient<paths>({ baseUrl: window.location.origin, ...options });
}
