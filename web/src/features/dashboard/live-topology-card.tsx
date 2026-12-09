import { Link } from "@tanstack/react-router";
import type { Client, Profile, Server } from "@/api/gen/signalbox";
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
    <section
      aria-labelledby="live-topology-heading"
      className="sb-surface flex flex-col overflow-hidden"
    >
      <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-3">
        <h2
          id="live-topology-heading"
          className="text-sm font-semibold tracking-[-0.01em] text-foreground"
        >
          Live topology
        </h2>
        <Link to="/topology" className="text-xs font-medium text-link hover:underline">
          Open full view
        </Link>
      </div>
      <div className="p-3">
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
      </div>
    </section>
  );
}
