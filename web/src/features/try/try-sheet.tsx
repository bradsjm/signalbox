import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import type { ConsoleResult, Server } from "@/api/gen/signalbox";
import { CodeBlock } from "@/components/code-block";
import { Outcome } from "@/components/outcome";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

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

/** Submits the enclosing form on Ctrl+Enter or Cmd+Enter; attach to a form's `onKeyDown`. */
export function submitOnModEnter(event: React.KeyboardEvent<HTMLFormElement>) {
  if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
    event.preventDefault();
    event.currentTarget.requestSubmit();
  }
}

/** Props of `RunBar`. */
type RunBarProps = {
  /** True while a request runs. */
  running: boolean;
  /** Why the request cannot run; disables Run when set. */
  disabledReason?: string;
  /** Aborts the running request. */
  onCancel: () => void;
  /** Label of the submit button. */
  label?: string;
};

/** Submit button with Cancel while a request runs, and the reason when requests cannot run. */
export function RunBar({ running, disabledReason, onCancel, label = "Run" }: RunBarProps) {
  return (
    <div className="grid gap-1.5">
      <div className="flex items-center gap-2">
        <Button type="submit" data-testid="try-run" disabled={running || Boolean(disabledReason)}>
          {running ? "Running..." : label}
        </Button>
        {running ? (
          <Button type="button" variant="outline" onClick={onCancel}>
            Cancel
          </Button>
        ) : null}
      </div>
      {disabledReason ? <p className="text-xs text-muted-foreground">{disabledReason}</p> : null}
    </div>
  );
}

/** Props of `ResultPanel`. */
type ResultPanelProps = {
  /** Body that the runner sent. */
  request: unknown;
  /** Console response. */
  response: ConsoleResult;
  /** Formatted view of the result for the Result tab. */
  children?: ReactNode;
  /** Structured content of a tool result; adds the Structured tab when defined. */
  structured?: unknown;
};

/** Outcome, duration, error, and the Result, Structured, and Raw tabs of one response. */
export function ResultPanel({ request, response, children, structured }: ResultPanelProps) {
  return (
    <section className="grid gap-3" data-testid="try-result" aria-label="Result">
      <div className="flex items-center gap-3 text-sm">
        <Outcome outcome={response.outcome} />
        <span className="font-mono text-xs tabular-nums text-muted-foreground">
          {response.durationMs} ms
        </span>
      </div>
      {response.error ? (
        <div
          role="alert"
          className="grid gap-2 rounded-md border border-destructive/40 bg-destructive/5 p-3"
        >
          <p className="break-words">
            {response.error.code ? `Error ${response.error.code}: ` : ""}
            {response.error.message}
          </p>
          {response.error.data !== undefined ? (
            <CodeBlock code={JSON.stringify(response.error.data, null, 2)} language="json" />
          ) : null}
        </div>
      ) : null}
      <Tabs defaultValue={response.result ? "result" : "raw"}>
        <TabsList variant="line">
          {response.result ? <TabsTrigger value="result">Result</TabsTrigger> : null}
          {structured !== undefined ? (
            <TabsTrigger value="structured">Structured</TabsTrigger>
          ) : null}
          <TabsTrigger value="raw">Raw</TabsTrigger>
        </TabsList>
        {response.result ? (
          <TabsContent value="result" className="grid gap-3 pt-2">
            {children}
          </TabsContent>
        ) : null}
        {structured !== undefined ? (
          <TabsContent value="structured" className="pt-2">
            <CodeBlock
              code={JSON.stringify(structured, null, 2)}
              language="json"
              copyLabel="Copy structured content"
            />
          </TabsContent>
        ) : null}
        <TabsContent value="raw" className="grid gap-3 pt-2">
          <CodeBlock
            code={JSON.stringify(request, null, 2)}
            language="json"
            title="Request"
            copyLabel="Copy request"
          />
          <CodeBlock
            code={JSON.stringify(response, null, 2)}
            language="json"
            title="Response"
            copyLabel="Copy response"
          />
        </TabsContent>
      </Tabs>
    </section>
  );
}

/** Last request and response of one runner. */
export type ConsoleState<TBody> = {
  /** Body of the last request. */
  request?: TBody;
  /** Response of the last request. */
  response?: ConsoleResult;
};

/**
 * Runs console requests one at a time with an abort controller. An aborted request keeps the
 * previous response; an API error (404, 409, 422) shows a toast.
 */
export function useConsoleRequest<TBody>(
  send: (body: TBody, signal: AbortSignal) => Promise<ConsoleResult>,
  initial: ConsoleState<TBody> = {},
) {
  /** Last request and response. */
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
        const response = await send(body, current.signal);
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
    [send],
  );
  /** Aborts the running request. */
  const cancel = useCallback(() => controller.current?.abort(), []);
  return { run, cancel, running, ...state, setState };
}
