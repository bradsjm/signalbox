import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import type { ConsoleResult, Server } from "@/api/gen/signalbox";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";

/** Props of `TrySheet`. */
type TrySheetProps = {
  /** Name of the tool, resource, or prompt; shown in monospace. */
  title: string;
  /** Description of the item, or a visually hidden fallback. */
  description?: string;
  /** Badges under the title. */
  chips?: ReactNode;
  /** Form and result. */
  children: ReactNode;
  /** Closes the sheet. */
  onClose: () => void;
};

/** Right-side sheet of the Try runner: title, badges, description, then the form and result. */
export function TrySheet({ title, description, chips, children, onClose }: TrySheetProps) {
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="data-[side=right]:sm:max-w-2xl">
        <SheetHeader className="pr-14">
          <SheetTitle className="font-mono break-all">{title}</SheetTitle>
          {chips ? <div className="flex flex-wrap gap-1">{chips}</div> : null}
          <SheetDescription className={description ? "max-w-prose text-sm" : "sr-only"}>
            {description || `Run ${title} against the upstream server.`}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-5 px-5 pb-5">{children}</div>
      </SheetContent>
    </Sheet>
  );
}

/** Returns the reason why requests cannot run on the server, or undefined when they can. */
export function disabledReason(server: Server): string | undefined {
  if (!server.enabled) {
    return "Start the server to run requests.";
  }
  if (server.status.state !== "Ready") {
    return "Server is not ready.";
  }
  return undefined;
}

/** Last request and response of one runner. */
export type ConsoleState<TBody> = {
  /** Body of the last request. */
  request?: TBody;
  /** Response of the last request. */
  response?: ConsoleResult;
};

/**
 * Runs console requests of one server one at a time with an abort controller. `send` is the
 * generated API call. An aborted request keeps the previous response; an API error (404, 409, 422)
 * shows a toast.
 */
export function useConsoleRequest<TBody>(
  send: (serverId: string, body: TBody, options: { signal: AbortSignal }) => Promise<ConsoleResult>,
  serverId: string,
  initial: ConsoleState<TBody> = {},
) {
  /** Last request and response; `initial` restores the last run of a reopened sheet. */
  const [state, setState] = useState<ConsoleState<TBody>>(initial);
  /** True while a request runs. */
  const [running, setRunning] = useState(false);
  /** Controller of the running request. */
  const controller = useRef<AbortController | undefined>(undefined);
  // An unmounted runner aborts its request, which ends the upstream call.
  useEffect(() => () => controller.current?.abort(), []);
  /** Sends one request and stores its response. */
  const run = useCallback(
    async (body: TBody) => {
      controller.current?.abort();
      /** Controller of this request. */
      const current = new AbortController();
      controller.current = current;
      setRunning(true);
      try {
        /** Response of the request. */
        const response = await send(serverId, body, { signal: current.signal });
        setState({ request: body, response });
        return response;
      } catch (error) {
        if (!current.signal.aborted) {
          toast.error(error instanceof ApiError ? error.message : String(error));
        }
        return undefined;
      } finally {
        if (controller.current === current) {
          controller.current = undefined;
          setRunning(false);
        }
      }
    },
    [send, serverId],
  );
  /** Aborts the running request. */
  const cancel = useCallback(() => controller.current?.abort(), []);
  return { run, cancel, running, ...state };
}
