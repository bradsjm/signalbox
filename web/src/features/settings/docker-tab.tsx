import { useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, XCircle } from "lucide-react";
import { toast } from "sonner";
import {
  getGetDockerStatusQueryKey,
  useGetDockerStatus,
  usePruneDockerOrphans,
} from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";

/** Notice that replaces the status when Docker access is off. */
const NO_DOCKER_NOTICE =
  "No Docker access. Container servers are not available. Start Signalbox with a Compose file from the deploy folder to enable them.";

/** Docker tab: read-only runtime status and the orphan cleanup action. */
export function DockerTab() {
  /** Query client that refreshes the status after a cleanup. */
  const queryClient = useQueryClient();
  /** Container runtime status. */
  const docker = useGetDockerStatus();
  /** Mutation that removes orphaned containers, networks, and cache volumes. */
  const prune = usePruneDockerOrphans();
  if (!docker.data) {
    return docker.isError ? (
      <LoadError queries={[docker]} className="max-w-xl" />
    ) : (
      <Skeleton className="h-40 max-w-xl" />
    );
  }
  /** Runtime status as a list of label and value pairs. */
  const rows: [string, string][] = [
    ["Mode", docker.data.mode],
    ["Engine version", docker.data.engineVersion || "Unknown"],
    ["API version", docker.data.apiVersion || "Unknown"],
    ["Last error", docker.data.lastError || "None"],
  ];
  if (docker.data.mode === "none") {
    return <p className="max-w-xl">{NO_DOCKER_NOTICE}</p>;
  }
  return (
    <div className="grid max-w-xl gap-4">
      <p className="flex items-center gap-2">
        {docker.data.connected ? (
          <CheckCircle2 className="size-4 text-success" aria-hidden="true" />
        ) : (
          <XCircle className="size-4 text-destructive" aria-hidden="true" />
        )}
        {docker.data.connected ? "Connected" : "Not connected"}
      </p>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1">
        {rows.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="font-mono">{value}</dd>
          </div>
        ))}
      </dl>
      <div>
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button variant="outline" disabled={!docker.data.connected}>
              Remove orphaned containers
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Remove orphaned containers?</AlertDialogTitle>
              <AlertDialogDescription>
                Stopped Signalbox containers, empty networks, and cache volumes of deleted servers
                are removed.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                onClick={async () => {
                  try {
                    /** Counts of the removed objects. */
                    const removed = await prune.mutateAsync();
                    toast.success(
                      `Removed ${removed.containers} containers, ${removed.networks} networks, and ${removed.volumes} volumes.`,
                    );
                    await queryClient.invalidateQueries({ queryKey: getGetDockerStatusQueryKey() });
                  } catch (error) {
                    toast.error(
                      `Cleanup failed. ${error instanceof Error ? error.message : String(error)}`,
                    );
                  }
                }}
              >
                Remove
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
    </div>
  );
}
