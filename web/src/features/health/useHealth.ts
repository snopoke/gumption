import { useQuery } from "@tanstack/react-query";
import { useApi, type components } from "@/api";

export type Health = components["schemas"]["Health"];

// useHealth polls GET /healthz, the liveness probe, through the generated
// client.
export function useHealth() {
  const api = useApi();
  return useQuery({
    queryKey: ["healthz"],
    queryFn: async ({ signal }): Promise<Health> => {
      const { data, response } = await api.GET("/healthz", { signal });
      if (data === undefined) {
        throw new Error(`GET /healthz answered ${String(response.status)}`);
      }
      return data;
    },
    refetchInterval: 15_000,
    retry: false,
  });
}
