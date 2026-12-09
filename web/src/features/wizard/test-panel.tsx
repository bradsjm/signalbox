import { CircleCheck, CircleDashed, CircleX, Loader, TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import type { TestErrorEvent } from "@/api/gen/signalbox";
import { CodeBlock } from "@/components/code-block";
import { Button } from "@/components/ui/button";
import { longToolNames } from "./server-form";
import { type StepStatus, TEST_STEPS, type TestState, type TestStepName } from "./use-server-test";

/** Visible name of each test step. */
const STEP_LABELS: Record<TestStepName, string> = {
  pull: "Pull image",
  start: "Start container",
  connect: "Connect",
  discover: "Discover capabilities",
  list: "List tools, prompts, and resources",
};

/** Text label of each step status. */
const STATUS_TEXT: Record<StepStatus, string> = {
  pending: "Waiting",
  running: "Running",
  ok: "Done",
  failed: "Failed",
};

/** Props of `StepStatusLabel`. */
type StepStatusLabelProps = {
  /** Status of the step. */
  status: StepStatus;
};

/** Icon and text of one step status; the text keeps the status readable without color. */
function StepStatusLabel({ status }: StepStatusLabelProps) {
  if (status === "ok") {
    return (
      <span className="inline-flex items-center gap-1 text-success">
        <CircleCheck className="size-4" aria-hidden="true" />
        {STATUS_TEXT[status]}
      </span>
    );
  }
  if (status === "failed") {
    return (
      <span className="inline-flex items-center gap-1 text-destructive">
        <CircleX className="size-4" aria-hidden="true" />
        {STATUS_TEXT[status]}
      </span>
    );
  }
  if (status === "running") {
    return (
      <span className="inline-flex items-center gap-1 text-link">
        <Loader className="size-4 motion-safe:animate-spin" aria-hidden="true" />
        {STATUS_TEXT[status]}
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 text-muted-foreground">
      <CircleDashed className="size-4" aria-hidden="true" />
      {STATUS_TEXT[status]}
    </span>
  );
}

/** Classes of a failure notice: a tinted danger surface, as in the call details sheet. */
const FAILURE_NOTICE =
  "grid gap-2 rounded-lg border border-[color-mix(in_oklab,var(--destructive)_30%,transparent)] bg-[color-mix(in_oklab,var(--destructive)_7%,var(--card))] p-3";

/** Reason phrases of the HTTP statuses that MCP servers and proxies commonly return. */
const HTTP_REASONS: Record<number, string> = {
  400: "Bad Request",
  401: "Unauthorized",
  403: "Forbidden",
  404: "Not Found",
  405: "Method Not Allowed",
  406: "Not Acceptable",
  408: "Request Timeout",
  415: "Unsupported Media Type",
  429: "Too Many Requests",
  500: "Internal Server Error",
  502: "Bad Gateway",
  503: "Service Unavailable",
  504: "Gateway Timeout",
};

/** Names of the standard JSON-RPC error codes. */
const RPC_CODE_NAMES: Record<number, string> = {
  [-32700]: "Parse error",
  [-32600]: "Invalid request",
  [-32601]: "Method not found",
  [-32602]: "Invalid params",
  [-32603]: "Internal error",
};

/** Headline and optional recovery hint of one test failure. */
type FailureText = {
  /** What failed. */
  title: string;
  /** What to check or change, when the failure kind points to a fix. */
  hint?: string;
};

/**
 * Returns the headline and the recovery hint of a failure from its kind, step, and HTTP status.
 * `remote` selects the hint of a network failure: URL checks for a remote server, port and path
 * checks for a container.
 */
function describeFailure(error: TestErrorEvent, remote: boolean): FailureText {
  switch (error.kind) {
    case "config":
      return {
        title: "A secret is missing or cannot be decrypted.",
        hint: "Select an existing secret for each secret value.",
      };
    case "auth":
      return {
        title: "The server rejected the credentials (HTTP 401).",
        hint: "Check the bearer token and the auth headers.",
      };
    case "mcp":
      return { title: "The MCP server returned an error." };
    case "http": {
      /** Status with its reason phrase, when known. */
      const status =
        `${error.httpStatus ?? ""} ${HTTP_REASONS[error.httpStatus ?? 0] ?? ""}`.trim();
      return {
        title: `The server returned HTTP ${status}.`,
        hint: remote ? "Check the URL path and the transport." : "Check the container path.",
      };
    }
    case "container":
      if (error.step === "pull") {
        return {
          title: "The image pull failed.",
          hint: "Check the image name, the tag, and the registry access.",
        };
      }
      if (error.step === "start") {
        return { title: "The container did not start." };
      }
      return { title: "The server process exited." };
    case "timeout":
      return {
        title: "The server did not respond within the time limit.",
        hint:
          error.step === "connect"
            ? "Check that the server is running and reachable."
            : "Increase Call timeout for slow servers.",
      };
    case "network":
      return {
        title: "The server is unreachable.",
        hint: remote
          ? "Check the URL, the DNS name, the port, and the TLS certificate."
          : "Check the container port and path.",
      };
    default:
      return { title: `The ${STEP_LABELS[error.step].toLowerCase()} step failed.` };
  }
}

/** Props of `TestFailure`. */
type TestFailureProps = {
  /** Failure that the server reported. */
  error: TestErrorEvent;
  /** True for a remote server. */
  remote: boolean;
  /** Opens the configuration, when the screen has a separate configuration step. */
  onFix?: () => void;
};

/**
 * Failure report of a test: a headline from the failure kind, the JSON-RPC error of an MCP
 * failure, a recovery hint, then the full error text and the container log tail.
 */
function TestFailure({ error, remote, onFix }: TestFailureProps) {
  /** Headline and hint of the failure. */
  const text = describeFailure(error, remote);
  /** Name of a standard JSON-RPC code, empty for other codes. */
  const codeName = error.mcpCode === undefined ? "" : (RPC_CODE_NAMES[error.mcpCode] ?? "");
  return (
    <div className="grid gap-3" data-testid="test-failure" data-kind={error.kind}>
      <div className={FAILURE_NOTICE}>
        <p className="flex items-center gap-1.5 font-medium text-destructive">
          <CircleX className="size-4 shrink-0" aria-hidden="true" />
          {text.title}
        </p>
        {error.kind === "mcp" ? (
          <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            {error.mcpMessage ? (
              <>
                <dt className="text-muted-foreground">Message</dt>
                <dd className="m-0 min-w-0 break-words">{error.mcpMessage}</dd>
              </>
            ) : null}
            {error.mcpCode !== undefined ? (
              <>
                <dt className="text-muted-foreground">Code</dt>
                <dd className="m-0">
                  <span className="font-mono">{error.mcpCode}</span>
                  {codeName ? <span className="text-muted-foreground"> ({codeName})</span> : null}
                </dd>
              </>
            ) : null}
          </dl>
        ) : null}
        {text.hint ? <p className="text-muted-foreground">{text.hint}</p> : null}
        {onFix ? (
          <div>
            <Button type="button" variant="outline" size="sm" onClick={onFix}>
              Fix configuration
            </Button>
          </div>
        ) : null}
      </div>
      <CodeBlock
        code={error.reason}
        language="text"
        title="Error text"
        copyLabel="Copy error text"
        className="[&_.sb-scroll]:max-h-40 [&_pre]:whitespace-pre-wrap [&_pre]:break-words"
      />
      {error.stderrTail ? (
        <CodeBlock
          code={error.stderrTail}
          language="text"
          title="Last container log lines"
          copyLabel="Copy log lines"
          className="[&_.sb-scroll]:max-h-48"
        />
      ) : null}
    </div>
  );
}

/** Props of `TestPanel`. */
type TestPanelProps = {
  /** State of the test run. */
  state: TestState;
  /** Slug of the server, for the exposed name check. */
  slug: string;
  /** Tool name separator from the settings. */
  separator: string;
  /** True for a remote server, which has no pull and start steps. */
  remote: boolean;
  /** Opens the configuration step; omitted where the fields share the screen with the test. */
  onFix?: () => void;
};

/** Test body: the step checklist, the pull progress, and the result or the failure. */
export function TestPanel({ state, slug, separator, remote, onFix }: TestPanelProps) {
  /** Steps that this kind runs. */
  const steps = TEST_STEPS.filter((name) => !(remote && (name === "pull" || name === "start")));
  /** Sum of the layer sizes that the pull reported. */
  const pullTotal = Object.values(state.pull).reduce((sum, layer) => sum + layer.total, 0);
  /** Sum of the downloaded bytes of all layers. */
  const pullCurrent = Object.values(state.pull).reduce((sum, layer) => sum + layer.current, 0);
  /** Exposed tool names above 64 characters. */
  const longNames = state.result ? longToolNames(slug, separator, state.result.tools ?? []) : [];
  return (
    <div className="grid gap-4" aria-live="polite">
      <ol aria-label="Test steps" className="sb-inset-group m-0 list-none p-0">
        {steps.map((name) => (
          <li key={name} className="sb-inset-row flex items-center justify-between gap-4 px-3 py-2">
            <span>{STEP_LABELS[name]}</span>
            <StepStatusLabel status={state.steps[name]} />
          </li>
        ))}
      </ol>
      {state.steps.pull === "running" && pullTotal > 0 ? (
        <progress
          aria-label="Image pull progress"
          className="h-1.5 w-full accent-primary"
          value={pullCurrent}
          max={pullTotal}
        />
      ) : null}
      {state.error ? <TestFailure error={state.error} remote={remote} onFix={onFix} /> : null}
      {state.message || state.problem ? (
        <div className={FAILURE_NOTICE}>
          <p className="flex items-center gap-1.5 font-medium text-destructive">
            <CircleX className="size-4" aria-hidden="true" />
            The test could not finish.
          </p>
          <p className="break-words">{state.message ?? state.problem?.message}</p>
          <p className="text-muted-foreground">Run the test again, or fix the configuration.</p>
          {onFix ? (
            <div>
              <Button type="button" variant="outline" size="sm" onClick={onFix}>
                Fix configuration
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {state.result ? (
        <div className="grid gap-4">
          <dl className="sb-inset-group m-0">
            {(
              [
                ["Era", state.result.era],
                [
                  "Protocol version",
                  <span key="pv" className="font-mono">
                    {state.result.protocolVersion}
                  </span>,
                ],
                [
                  "Server info",
                  <span key="si">
                    {state.result.serverInfo.title || state.result.serverInfo.name}{" "}
                    <span className="font-mono text-muted-foreground">
                      {state.result.serverInfo.version}
                    </span>
                  </span>,
                ],
                ...(state.result.serverInfo.description
                  ? [["Description", state.result.serverInfo.description] as [string, ReactNode]]
                  : []),
                ...(state.result.serverInfo.websiteUrl
                  ? [
                      [
                        "Website",
                        <a
                          key="web"
                          href={state.result.serverInfo.websiteUrl}
                          target="_blank"
                          rel="noreferrer"
                          className="break-all text-link underline-offset-2 hover:underline"
                        >
                          {state.result.serverInfo.websiteUrl}
                        </a>,
                      ] as [string, ReactNode],
                    ]
                  : []),
                ["Prompts", state.result.prompts],
                ["Resources", state.result.resources],
              ] satisfies [string, ReactNode][]
            ).map(([label, value]) => (
              <div
                key={label}
                className="sb-inset-row grid grid-cols-[minmax(7rem,10rem)_1fr] gap-4 px-3 py-2"
              >
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="m-0 min-w-0">{value}</dd>
              </div>
            ))}
          </dl>
          {state.result.instructions ? (
            <CodeBlock
              code={state.result.instructions}
              language="text"
              title="Instructions"
              copyLabel="Copy instructions"
              className="[&_.sb-scroll]:max-h-48 [&_pre]:whitespace-pre-wrap [&_pre]:break-words"
            />
          ) : null}
          <div className="grid gap-2">
            <h4 className="sb-heading">Tools ({(state.result.tools ?? []).length})</h4>
            {/* The list scrolls, so it takes the keyboard focus for scrolling. */}
            <ul
              // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
              tabIndex={0}
              aria-label="Discovered tools"
              className="sb-inset-group m-0 max-h-56 list-none overflow-auto overscroll-contain p-0 outline-none focus-visible:ring-3 focus-visible:ring-ring/45"
            >
              {(state.result.tools ?? []).map((tool) => (
                <li key={tool.name} className="sb-inset-row px-3 py-1.5">
                  <span className="font-mono text-xs">{tool.name}</span>
                  {tool.description ? (
                    <span className="text-muted-foreground"> {tool.description}</span>
                  ) : null}
                </li>
              ))}
            </ul>
          </div>
          {longNames.map((name) => (
            <p key={name} className="flex items-start gap-1.5 text-warning">
              <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              <span>
                <span className="font-mono">{name}</span> is longer than 64 characters. Some clients
                reject it.
              </span>
            </p>
          ))}
        </div>
      ) : null}
    </div>
  );
}
