import { useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { toast } from "sonner";
import { errorMessage } from "@/api/errors";
import {
  getGetServerCapabilitiesQueryKey,
  getGetServerQueryKey,
  getListServersQueryKey,
  useDeleteServer,
  useRestartServer,
  useStartServer,
  useStopServer,
} from "@/api/gen/signalbox";

/** Server fields that the actions need. */
type ServerRef = { id: string; displayName: string };

/** Lifecycle actions of one server that the Servers grid and the server header share. */
export type ServerActions = {
  /** Enables the server. */
  start: (server: ServerRef) => Promise<void>;
  /** Disables the server. */
  stop: (server: ServerRef) => Promise<void>;
  /** Restarts an enabled server. */
  restart: (server: ServerRef) => Promise<void>;
  /**
   * Deletes the server. It resolves true when the server is gone, so a caller can follow up on
   * success, and rejects when the request fails, so the confirm dialog shows the error.
   */
  remove: (server: ServerRef) => Promise<true>;
};

/**
 * Returns the start, stop, restart, and delete actions. Each action refreshes the server queries.
 * Start, stop, and restart show an error toast that names the action when the request fails;
 * delete rejects instead. The returned object keeps its identity between renders.
 */
export function useServerActions(): ServerActions {
  /** Query client that refreshes server data after an action. */
  const queryClient = useQueryClient();
  /** Mutation that enables a server. */
  const startMutation = useStartServer();
  /** Mutation that disables a server. */
  const stopMutation = useStopServer();
  /** Mutation that restarts a server. */
  const restartMutation = useRestartServer();
  /** Mutation that deletes a server. */
  const removeMutation = useDeleteServer();

  /** Function that sends the start request. */
  const sendStart = startMutation.mutateAsync;
  /** Function that sends the stop request. */
  const sendStop = stopMutation.mutateAsync;
  /** Function that sends the restart request. */
  const sendRestart = restartMutation.mutateAsync;
  /** Function that sends the delete request. */
  const sendRemove = removeMutation.mutateAsync;

  return useMemo(() => {
    /**
     * Reloads the list and the detail queries of one server. After a delete the detail queries
     * are dropped instead, because the server no longer exists and a refetch would return 404.
     */
    const refresh = async (id: string, deleted: boolean) => {
      await queryClient.invalidateQueries({ queryKey: getListServersQueryKey() });
      if (deleted) {
        queryClient.removeQueries({ queryKey: getGetServerQueryKey(id) });
        queryClient.removeQueries({ queryKey: getGetServerCapabilitiesQueryKey(id) });
        return;
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: getGetServerQueryKey(id) }),
        queryClient.invalidateQueries({ queryKey: getGetServerCapabilitiesQueryKey(id) }),
      ]);
    };

    /** Runs one request and refreshes; a failure shows an error toast that names the action. */
    const run = async (action: string, server: ServerRef, request: () => Promise<unknown>) => {
      try {
        await request();
        await refresh(server.id, false);
      } catch (error) {
        toast.error(`${action} failed for ${server.displayName}. ${errorMessage(error)}`);
      }
    };

    return {
      start: (server) => run("Start", server, () => sendStart({ id: server.id })),
      stop: (server) => run("Stop", server, () => sendStop({ id: server.id })),
      restart: (server) => run("Restart", server, () => sendRestart({ id: server.id })),
      remove: async (server) => {
        await sendRemove({ id: server.id });
        await refresh(server.id, true);
        return true;
      },
    };
  }, [queryClient, sendStart, sendStop, sendRestart, sendRemove]);
}
