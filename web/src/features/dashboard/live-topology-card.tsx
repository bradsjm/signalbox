import { Link } from "@tanstack/react-router";
import type { Client, Profile, Server } from "@/api/gen/signalbox";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { TopologyGraph } from "@/features/topology/topology-graph";
import { useLive } from "@/live/live-store";

/** Height of the graph in pixels. */
const GRAPH_HEIGHT = 260;

/** Props of `LiveTopologyCard`. */
type LiveTopologyCardProps = {
  /** Clients that the UI shows. */
  clients: Client[];
  /** Servers of the gateway. */
  servers: Server[];
  /** Profiles, for the routes of each client. */
  profiles: Profile[];
};

/** Card with the small read-only topology graph of the last five minutes and a link to the Topology page. */
export function LiveTopologyCard({ clients, servers, profiles }: LiveTopologyCardProps) {
  /** Live state. */
  const live = useLive((state) => state);
  return (
    <Card size="sm">
      <CardHeader className="flex flex-row items-center justify-between">
        <h2 className="font-medium">Live topology</h2>
        <Link to="/topology" className="text-link hover:underline">
          Open
        </Link>
      </CardHeader>
      <CardContent>
        <TopologyGraph
          compact
          height={GRAPH_HEIGHT}
          clients={clients}
          servers={servers}
          profiles={profiles}
          live={live}
          window="5m"
          activeOnly={false}
        />
      </CardContent>
    </Card>
  );
}
