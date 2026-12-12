// Public surface of the API layer: what features may import.
export { createApiClient, csrfHeader, setCsrfToken, type ApiClient } from "./client";
export { ApiProvider, useApi } from "./context";
export type { components, operations, paths } from "./gen/schema.gen";
