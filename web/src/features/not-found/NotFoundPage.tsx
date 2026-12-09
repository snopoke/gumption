import { Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";

export function NotFoundPage() {
  return (
    <section className="mx-auto flex max-w-md flex-col items-center gap-4 py-16 text-center">
      <h1 className="text-xl font-semibold">Nothing here</h1>
      <p className="text-muted-foreground">This page does not exist. Maybe it was never queued.</p>
      <Button asChild variant="outline">
        <Link to="/">Back to the overview</Link>
      </Button>
    </section>
  );
}
