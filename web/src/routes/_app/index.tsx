import { createFileRoute, Link } from "@tanstack/react-router";
import { CheckCircle2, Circle } from "lucide-react";
import { useListClients, useListServers } from "@/api/gen/signalbox";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

/** ID of the built-in anonymous client, which does not count as a created client. */
const ANONYMOUS_CLIENT_ID = "anonymous";

/** Dashboard route; slice 7 adds the live cards. */
export const Route = createFileRoute("/_app/")({
  /** Renders the dashboard. */
  component: Dashboard,
});

/** One first-run checklist item. */
type ChecklistItem = {
  /** Item label. */
  label: string;
  /** True when the step is complete. */
  done: boolean;
  /** Page that completes the step. */
  to: "/servers" | "/clients";
};

/** Dashboard page with the heading and the first-run checklist. */
function Dashboard() {
  /** Servers, used for the first checklist item. */
  const servers = useListServers();
  /** Clients, used for the second and third checklist items. */
  const clients = useListClients();
  /** Checklist items once both lists loaded. */
  const items: ChecklistItem[] | undefined =
    servers.data && clients.data
      ? [
          { label: "Add a server", done: servers.data.length > 0, to: "/servers" },
          {
            label: "Create a client",
            done: clients.data.some((client) => client.id !== ANONYMOUS_CLIENT_ID),
            to: "/clients",
          },
          {
            label: "Connect your client",
            done: clients.data.some((client) => client.lastSeenAt),
            to: "/clients",
          },
        ]
      : undefined;
  return (
    <div className="grid gap-6">
      <h1 className="text-xl font-semibold">Dashboard</h1>
      {items === undefined ? (
        <Skeleton className="h-32 max-w-md" />
      ) : items.every((item) => item.done) ? null : (
        <Card className="max-w-md">
          <CardHeader>
            <h2 className="font-medium">Get started</h2>
          </CardHeader>
          <CardContent>
            <ol className="grid gap-2">
              {items.map((item) => (
                <li key={item.label} className="flex items-center gap-2">
                  {item.done ? (
                    <CheckCircle2 className="size-4 text-success" aria-hidden="true" />
                  ) : (
                    <Circle className="size-4 text-muted-foreground" aria-hidden="true" />
                  )}
                  <Link to={item.to} className="text-link hover:underline">
                    {item.label}
                  </Link>
                  {item.done ? <span className="text-xs text-muted-foreground">Done</span> : null}
                </li>
              ))}
            </ol>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
