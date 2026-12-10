import { useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, XCircle } from "lucide-react";
import type { ReactNode } from "react";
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
import { InsetFacts } from "./inset-rows";
import { RegistriesSection } from "./registries-section";

/** Notice that replaces the status when Docker access is off. */
const NO_DOCKER_NOTICE =
  "No Docker access. Container servers are not available. Start Signalbox with a Compose file from the deploy folder to enable them.";

/**
 * Docker tab: the runtime status as inset fact rows, the orphan cleanup row, then the registry
 * credentials. Without Docker access the tab shows only a notice, because no image is pulled.
 */
export function DockerTab() {
  /** Query client that refreshes the status after a cleanup. */
  const queryClient = useQueryClient();
  /** Container runtime status. */
  const docker = useGetDockerStatus();
  /** Mutation that removes orphaned containers, networks, and cache volumes. */
  const prune = usePruneDockerOrphans();
  if (!docker.data) {
    return docker.isError ? (
      <LoadError queries={[docker]} className="max-w-2xl" />
    ) : (
      <Skeleton className="h-64 max-w-2xl" />
    );
  }
  if (docker.data.mode === "none") {
    return (
      <p className="sb-inset-group max-w-2xl px-4 py-3 text-sm text-muted-foreground">
        {NO_DOCKER_NOTICE}
      </p>
    );
  }
  /** Runtime status as label and value rows. */
  const rows: [string, ReactNode][] = [
    [
      "Status",
      <span key="status" className="inline-flex items-center gap-1.5">
        {docker.data.connected ? (
          <CheckCircle2 className="size-4 text-success" aria-hidden="true" />
        ) : (
          <XCircle className="size-4 text-destructive" aria-hidden="true" />
        )}
        {docker.data.connected ? "Connected" : "Not connected"}
      </span>,
    ],
    ["Mode", <code key="mode">{docker.data.mode}</code>],
    ["Engine version", <code key="engine">{docker.data.engineVersion || "Unknown"}</code>],
    ["API version", <code key="api">{docker.data.apiVersion || "Unknown"}</code>],
    [
      "Last error",
      docker.data.lastError ? (
        <code key="error" className="text-destructive">
          {docker.data.lastError}
        </code>
      ) : (
        "None"
      ),
    ],
  ];
  return (
    <div className="grid max-w-2xl gap-6">
      <InsetFacts rows={rows} />
      <div className="sb-inset-group flex min-h-14 flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
        <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
          <p className="text-sm font-medium">Orphaned containers</p>
          <p className="text-xs text-muted-foreground">
            Stopped Signalbox containers, empty networks, and cache volumes of deleted servers.
          </p>
        </div>
        <AlertDialog>
          <AlertDialogTrigger
            render={
              <Button
                variant="outline"
                aria-label="Remove orphaned containers"
                disabled={!docker.data.connected}
              />
            }
          >
            Remove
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
      <RegistriesSection />
    </div>
  );
}
