import { CircleAlert, CircleCheck, LoaderCircle } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { useHealth } from "./useHealth";

// ServerStatus shows whether the API answers its liveness probe. Healthy is
// neutral grey; only a failure gets colour, with an icon as well as colour.
export function ServerStatus() {
  const health = useHealth();
  if (health.isPending) {
    return (
      <Badge variant="outline" aria-live="polite">
        <LoaderCircle className="animate-spin" aria-hidden />
        Connecting
      </Badge>
    );
  }
  if (health.isError) {
    return (
      <Badge variant="destructive" role="status" title={health.error.message}>
        <CircleAlert aria-hidden />
        Server unreachable
      </Badge>
    );
  }
  return (
    <Badge variant="secondary" role="status">
      <CircleCheck aria-hidden />
      Server {health.data.status}
    </Badge>
  );
}
