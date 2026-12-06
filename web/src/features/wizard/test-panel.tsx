import { CircleCheck, CircleDashed, CircleX, Loader, TriangleAlert } from "lucide-react";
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
      <span className="inline-flex items-center gap-1 text-primary">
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
  /** Opens step 2. */
  onFix: () => void;
};

/** Step 4 body: the step checklist, the pull progress, and the result or the failure. */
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
      <h3 className="font-medium">Test</h3>
      <ol className="grid gap-1.5">
        {steps.map((name) => (
          <li key={name} className="flex items-center justify-between gap-4">
            <span>{STEP_LABELS[name]}</span>
            <StepStatusLabel status={state.steps[name]} />
          </li>
        ))}
      </ol>
      {state.steps.pull === "running" && pullTotal > 0 ? (
        <progress
          aria-label="Image pull progress"
          className="h-2 w-full"
          value={pullCurrent}
          max={pullTotal}
        />
      ) : null}
      {state.error ? (
        <div className="grid gap-2 rounded-lg border border-destructive/40 p-3">
          <p className="flex items-center gap-1.5 font-medium text-destructive">
            <CircleX className="size-4" aria-hidden="true" />
            The {STEP_LABELS[state.error.step].toLowerCase()} step failed.
          </p>
          <p className="break-words">{state.error.reason}</p>
          {state.error.stderrTail ? (
            <>
              <h4 className="text-sm font-medium">Last container log lines</h4>
              <pre className="max-h-48 overflow-auto rounded-md bg-muted p-2 font-mono text-xs">
                {state.error.stderrTail}
              </pre>
            </>
          ) : null}
          <div>
            <Button type="button" variant="outline" onClick={onFix}>
              Fix configuration
            </Button>
          </div>
        </div>
      ) : null}
      {state.message || state.problem ? (
        <div className="grid gap-2 rounded-lg border border-destructive/40 p-3">
          <p className="flex items-center gap-1.5 font-medium text-destructive">
            <CircleX className="size-4" aria-hidden="true" />
            The test could not finish.
          </p>
          <p className="break-words">{state.message ?? state.problem?.message}</p>
          <p className="text-muted-foreground">Run the test again, or fix the configuration.</p>
          <div>
            <Button type="button" variant="outline" onClick={onFix}>
              Fix configuration
            </Button>
          </div>
        </div>
      ) : null}
      {state.result ? (
        <div className="grid gap-3">
          <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1">
            <dt className="text-muted-foreground">Era</dt>
            <dd>{state.result.era}</dd>
            <dt className="text-muted-foreground">Protocol version</dt>
            <dd className="font-mono">{state.result.protocolVersion}</dd>
            <dt className="text-muted-foreground">Server info</dt>
            <dd>
              {state.result.serverInfo.title || state.result.serverInfo.name}{" "}
              <span className="font-mono text-muted-foreground">
                {state.result.serverInfo.version}
              </span>
            </dd>
            <dt className="text-muted-foreground">Prompts</dt>
            <dd>{state.result.prompts}</dd>
            <dt className="text-muted-foreground">Resources</dt>
            <dd>{state.result.resources}</dd>
          </dl>
          <h4 className="font-medium">Tools ({(state.result.tools ?? []).length})</h4>
          {/* The list scrolls, so it takes the keyboard focus for scrolling. */}
          <ul
            // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
            tabIndex={0}
            aria-label="Discovered tools"
            className="grid max-h-56 gap-1 overflow-auto rounded-md border p-2"
          >
            {(state.result.tools ?? []).map((tool) => (
              <li key={tool.name}>
                <span className="font-mono">{tool.name}</span>
                {tool.description ? (
                  <span className="text-muted-foreground"> {tool.description}</span>
                ) : null}
              </li>
            ))}
          </ul>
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
