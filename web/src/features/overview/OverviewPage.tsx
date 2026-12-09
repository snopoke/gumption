import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

// OverviewPage is the landing page. Until projects and metrics exist (M1),
// it is a friendly empty state.
export function OverviewPage() {
  return (
    <section className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">What&apos;s wrong, and where?</h1>
        <p className="text-muted-foreground">Gumption watches your background task queues.</p>
      </div>
      <Card>
        <CardHeader>
          <CardTitle>No projects yet</CardTitle>
          <CardDescription>
            All quiet. Once a project sends its first task events, its health shows up here.
          </CardDescription>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          Projects, ingest keys and the task list arrive in the next milestone.
        </CardContent>
      </Card>
    </section>
  );
}
