import { useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { toast } from "sonner";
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
  /** Deletes the server; resolves true when it succeeded. */
  remove: (server: ServerRef) => Promise<boolean>;
};

/**
 * Returns the start, stop, restart, and delete actions. Each action refreshes the server queries
 * and shows an error toast that names the action when the request fails. The returned object
 * keeps its identity between renders.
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

    /** Runs one request, refreshes, and reports a failure; resolves true on success. */
    const run = async (
      action: string,
      server: ServerRef,
      request: () => Promise<unknown>,
      deleted = false,
    ): Promise<boolean> => {
      try {
        await request();
        await refresh(server.id, deleted);
        return true;
      } catch (error) {
        toast.error(
          `${action} failed for ${server.displayName}. ${error instanceof Error ? error.message : String(error)}`,
        );
        return false;
      }
    };

    return {
      start: async (server) => {
        await run("Start", server, () => sendStart({ id: server.id }));
      },
      stop: async (server) => {
        await run("Stop", server, () => sendStop({ id: server.id }));
      },
      restart: async (server) => {
        await run("Restart", server, () => sendRestart({ id: server.id }));
      },
      remove: (server) => run("Delete", server, () => sendRemove({ id: server.id }), true),
    };
  }, [queryClient, sendStart, sendStop, sendRestart, sendRemove]);
}
