import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Box, Boxes, CircleCheck, Globe, Package, Terminal } from "lucide-react";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { toast } from "sonner";
import {
  getListServersQueryKey,
  parseServerSnippet,
  type SnippetResult,
  useCreateServer,
  useGetDockerStatus,
  useGetSettings,
  useListServers,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import { bannerClass } from "@/components/banner";
import { useDiscardGuard } from "@/components/confirm-dialog";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useDebounced } from "@/lib/use-debounced";
import { cn } from "@/lib/utils";
import { resetServerProfiles } from "../profiles/profile-cache";
import { ConfigurationFields } from "./configuration-fields";
import { IdentityFields } from "./identity-fields";
import {
  buildCreateBody,
  buildTestBody,
  defaultFormValues,
  formFieldName,
  formFromSnippet,
  readableName,
  type ServerKind,
  slugFromSource,
  stepOfField,
  validateStep,
  type WizardStep,
} from "./server-form";
import { TestPanel } from "./test-panel";
import { type FieldErrors, useServerForm, useStepErrors } from "./use-server-form";
import { useServerTest } from "./use-server-test";

/** Step names in the step list and in the step headings. */
const STEP_NAMES = ["Source", "Configuration", "Identity and access", "Test and create"] as const;

/** One source card of step 1; npm and PyPI are two cards of the package kind. */
type SourceCard = {
  /** Card key that the form state maps to. */
  key: "container-stdio" | "container-http" | "npm" | "pypi" | "remote";
  /** Card title. */
  title: string;
  /** One-line description. */
  description: string;
  /** Icon of the card. */
  icon: ReactNode;
};

/** Source cards in display order. */
const CARDS: SourceCard[] = [
  {
    key: "container-stdio",
    title: "Docker image (stdio)",
    description: "Runs an image and talks over standard input and output.",
    icon: <Box aria-hidden="true" />,
  },
  {
    key: "container-http",
    title: "Docker image (HTTP)",
    description: "Runs an image that serves MCP over HTTP.",
    icon: <Boxes aria-hidden="true" />,
  },
  {
    key: "npm",
    title: "npm package",
    description: "Runs a package with npx.",
    icon: <Package aria-hidden="true" />,
  },
  {
    key: "pypi",
    title: "PyPI package",
    description: "Runs a package with uvx.",
    icon: <Terminal aria-hidden="true" />,
  },
  {
    key: "remote",
    title: "Remote server",
    description: "Connects to an MCP server by URL.",
    icon: <Globe aria-hidden="true" />,
  },
];

/** Wait after the last keystroke before the gateway reads the snippet text, in milliseconds. */
const DETECT_DEBOUNCE_MS = 300;

/**
 * Query of the server definition in a snippet text. The text can hold a secret value, so the cache
 * drops an unused result at once, and a text that the gateway cannot read is not retried.
 */
function snippetQuery(text: string) {
  return {
    queryKey: ["parse-snippet", text],
    queryFn: ({ signal }: { signal: AbortSignal }) => parseServerSnippet({ text }, { signal }),
    retry: false,
    gcTime: 0,
    staleTime: Number.POSITIVE_INFINITY,
  };
}

/** Returns the source card title and the source of a snippet server, for example "npm package" and its name. */
function detected(result: SnippetResult): { title: string; source: string } {
  /** Key of the source card for the result. */
  const key = result.kind === "package" ? result.spec.package?.ecosystem : result.kind;
  return {
    title: CARDS.find((card) => card.key === key)?.title ?? "",
    source:
      result.spec.package?.name ?? result.spec.container?.image ?? result.spec.remote?.url ?? "",
  };
}

/** Props of `AddServerWizard`. */
type AddServerWizardProps = {
  /** Closes the wizard. */
  onClose: () => void;
};

/**
 * Dialog with the four wizard steps (TDS 6.4.5): source, configuration, identity, and test. The
 * header and the footer stay in place, and only the step body scrolls.
 */
export function AddServerWizard({ onClose }: AddServerWizardProps) {
  /** Query client that refreshes the grid after a create. */
  const queryClient = useQueryClient();
  /** Docker status; mode `none` disables the container cards. */
  const docker = useGetDockerStatus();
  /** Settings with the tool name separator. */
  const settings = useGetSettings();
  /** Existing servers, for the slug uniqueness check. */
  const servers = useListServers();
  /** Mutation that creates the server; its variables tell which create button is busy. */
  const create = useCreateServer();
  /** Form state of all steps. */
  const form = useServerForm(defaultFormValues());
  /** Server test run of step 4. */
  const test = useServerTest();
  /** Undefined until the first advance, so returning to Source cannot clear the discard guard. */
  const [visitedStep, setStep] = useState<WizardStep>();
  /** Current step, starting at Source. */
  const step = visitedStep ?? 1;
  /** Step form, which holds the controls that can be invalid. */
  const stepForm = useRef<HTMLFormElement>(null);
  /** Slugs of existing servers. */
  const takenSlugs = (servers.data ?? []).map((server) => server.slug);
  /** Form values, and the messages of the current step and of the last rejected request. */
  const { values, errors, reveal, showApiErrors } = useStepErrors(
    form,
    (values) => (step === 2 || step === 3 ? validateStep(values, step, takenSlugs) : {}),
    stepForm,
  );
  /** Counter that a re-run bumps to restart the test effect. */
  const [runKey, setRunKey] = useState(0);
  /** True when the user edited the slug, so the wizard keeps it. */
  const [slugEdited, setSlugEdited] = useState(false);
  /** Slug that the wizard last proposed; the display name follows it while it matches. */
  const autoSlug = useRef("");
  /** Text in the snippet field. */
  const [snippetText, setSnippetText] = useState("");
  /**
   * True while Next reads the snippet; typing in the field sets it. False while Next uses the
   * selected source card, which a card selection and a filled snippet set.
   */
  const [useSnippet, setUseSnippet] = useState(false);
  /** True while Next waits for the gateway to read the snippet. */
  const [filling, setFilling] = useState(false);
  /** Snippet text after a typing pause, for the detected source. */
  const settledText = useDebounced(snippetText, DETECT_DEBOUNCE_MS);
  /** Server that the gateway reads from the snippet; an unreadable text shows its error on Next. */
  const detection = useQuery({
    ...snippetQuery(settledText),
    enabled: step === 1 && settledText.trim() !== "",
  });
  /** Detected source of the current text; undefined while the user types or without a result. */
  const source =
    detection.data && settledText === snippetText ? detected(detection.data) : undefined;
  /** Error under the snippet field, empty when there is none. */
  const [snippetError, setSnippetError] = useState("");
  /** Warnings of the last filled snippet; step 2 shows them. */
  const [snippetWarnings, setSnippetWarnings] = useState<string[]>([]);
  /** Element ID prefix of the snippet panel. */
  const snippetId = useId();
  /** Heading of the current step; focus moves here when the step changes. */
  const heading = useRef<HTMLHeadingElement>(null);
  /** ID of the step form, which the footer buttons submit through their `form` attribute. */
  const formId = useId();
  /** Docker mode, or an empty string while it loads. */
  const dockerMode = docker.data?.mode ?? "";
  /** True when no Docker access exists. */
  const noDocker = dockerMode === "none";
  /** Tool name separator from the settings. */
  const separator = settings.data?.toolSeparator ?? "__";

  // Without Docker access only the remote kind works, so select it once the status is known.
  useEffect(() => {
    if (noDocker) {
      form.setFieldValue("spec.kind", "remote");
    }
  }, [noDocker, form]);

  // Moves focus to the heading of the new step, as the multi-page form guide requires.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the step number is the trigger
  useEffect(() => {
    heading.current?.focus();
  }, [step]);

  /** Shows the field errors of a rejected request, by API location, on the step of the first one. */
  const showFieldErrors = (fields: FieldErrors) => {
    showApiErrors(fields);
    /** API location of the first error. */
    const first = Object.keys(fields)[0];
    setStep(first ? stepOfField(formFieldName(first)) : 2);
  };

  // Runs the test while step 4 is open; leaving the step or closing the dialog aborts the stream.
  // A rejected request with field errors returns to the step that owns the first one; any other
  // problem stays in the test panel, which shows it.
  // biome-ignore lint/correctness/useExhaustiveDependencies: `runKey` restarts the run on demand
  useEffect(() => {
    if (step !== 4) {
      return;
    }
    test.start(buildTestBody(form.state.values), showFieldErrors);
    return test.abort;
  }, [step, runKey, form, test.start, test.abort]);

  /** Validates the current step and moves forward. */
  const next = () => {
    if (step === 1) {
      if (useSnippet) {
        void fillFromSnippet();
      } else {
        setStep(2);
      }
      return;
    }
    if (step === 2 || step === 3) {
      if (!reveal()) {
        return;
      }
      if (step === 2 && !slugEdited) {
        /** Source text that names the server. */
        const spec = values.spec;
        /** Source field of the selected kind. */
        const source =
          spec.kind === "package"
            ? spec.package.name
            : spec.kind === "remote"
              ? spec.remote.url
              : spec.container.image;
        /** Slug proposed from the source. */
        const slug = slugFromSource(spec.kind, source);
        form.setFieldValue("slug", slug);
        if (
          values.displayName.trim() === "" ||
          values.displayName === readableName(autoSlug.current)
        ) {
          form.setFieldValue("displayName", readableName(slug));
        }
        autoSlug.current = slug;
      }
      setStep((step + 1) as WizardStep);
    }
  };

  /** Creates the server, closes the wizard, and refreshes the grid. */
  const submit = async (enabled: boolean) => {
    try {
      /** Submitted profile IDs determine which cached rules are obsolete. */
      const data = buildCreateBody(form.state.values, enabled);
      await create.mutateAsync({ data });
      void resetServerProfiles(queryClient, data.profileIds ?? []);
      void queryClient.invalidateQueries({ queryKey: getListServersQueryKey() });
      toast.success("Server created.");
      onClose();
    } catch (error) {
      reportSubmitError(error, "Create", undefined, { onUnmatched: showFieldErrors });
    }
  };

  /** Selects a source card and sets the kind and ecosystem. */
  const selectCard = (key: SourceCard["key"]) => {
    setUseSnippet(false);
    setSnippetError("");
    /** Kind that the card stands for. */
    const kind: ServerKind = key === "npm" || key === "pypi" ? "package" : key;
    form.setFieldValue("spec.kind", kind);
    if (key === "npm" || key === "pypi") {
      form.setFieldValue("spec.package.ecosystem", key);
    }
    // An HTTP container always needs the network, and step 2 shows that choice as fixed text.
    if (key === "container-http") {
      form.setFieldValue("spec.runtime.network", "network");
    }
  };

  /**
   * Parses the snippet text and fills the form with the result: the kind, the source, the
   * environment and headers (secret rows without a selected secret), and the slug and display
   * name. Then it opens step 2 with the snippet warnings.
   */
  const fillFromSnippet = async () => {
    if (filling) {
      return;
    }
    setSnippetError("");
    setFilling(true);
    try {
      /** Server definition that the gateway read from the snippet. */
      const result = await queryClient.fetchQuery(snippetQuery(snippetText));
      if (noDocker && result.kind !== "remote") {
        setSnippetError("The snippet runs a container, which requires Docker access.");
        return;
      }
      /** Form values of the snippet server. */
      const filled = formFromSnippet(result);
      // Each field is set, not reset: setting marks the form touched, so the defaults that the
      // form hook receives on the next render do not replace the snippet values.
      for (const key of Object.keys(filled) as (keyof typeof filled)[]) {
        form.setFieldValue(key, filled[key]);
      }
      // The snippet names the server, so the wizard keeps its slug instead of proposing one.
      setSlugEdited(true);
      autoSlug.current = result.slug;
      setSnippetWarnings(result.warnings ?? []);
      // Back and Next then keep the edits of step 2 instead of filling the form again.
      setUseSnippet(false);
      setStep(2);
    } catch (error) {
      // The gateway reports text that it cannot read as a field error of `text`.
      reportSubmitError(error, "Reading the snippet", undefined, {
        onUnmatched: (fields) => {
          setSnippetError(Object.values(fields).join(" "));
          document.getElementById(`${snippetId}-text`)?.focus();
        },
      });
    } finally {
      setFilling(false);
    }
  };

  /** Asks before a close drops the input: after step 1, or with snippet text (A3). */
  const guard = useDiscardGuard({
    dirty: visitedStep !== undefined || snippetText.trim() !== "",
    title: "Discard this server?",
    onDiscard: () => {
      test.abort();
      onClose();
    },
  });

  return (
    <Dialog open {...guard.rootProps}>
      <DialogContent
        // The top edge stays where a 44rem dialog would be centered, so a taller step grows only
        // downward and the title and step list never move. The minimum height keeps the short
        // steps at one size, so the footer stays in place between them. Only the step body
        // scrolls, so the dialog itself reserves no scrollbar gutter.
        className="top-[max(1rem,calc(50svh-22rem))] max-h-[min(calc(100svh-2rem),calc(50svh+21rem))] min-h-[min(36rem,calc(100svh-2rem))] translate-y-0 grid-rows-[auto_minmax(0,1fr)_auto] gap-0 overflow-hidden p-0 sm:max-w-4xl"
      >
        <DialogHeader className="border-b px-5 py-3.5 pr-14">
          <DialogTitle>Add server</DialogTitle>
          <DialogDescription className="sr-only">
            Four steps: source, configuration, identity and access, then test and create.
          </DialogDescription>
        </DialogHeader>
        <div className="grid min-h-0 sm:grid-cols-[13rem_minmax(0,1fr)]">
          <nav aria-label="Wizard steps" className="hidden border-r p-3 sm:block">
            <ol className="grid gap-0.5">
              {STEP_NAMES.map((name, index) => {
                /** Number of the step, from 1. */
                const number = (index + 1) as WizardStep;
                /** True for a step before the current one. */
                const done = number < step;
                /** True for the current step. */
                const current = number === step;
                /** Pass stamp glyph of a done step, or the number circle of another step. */
                const marker = done ? (
                  <CircleCheck aria-hidden="true" className="size-5 shrink-0 text-success" />
                ) : (
                  <span
                    aria-hidden="true"
                    className={cn(
                      "inline-flex size-5 shrink-0 items-center justify-center rounded-full border text-2xs font-semibold tabular-nums",
                      current ? "border-selection text-link" : "border-input text-muted-foreground",
                    )}
                  >
                    {number}
                  </span>
                );
                return (
                  <li key={name} aria-current={current ? "step" : undefined}>
                    {done ? (
                      <button
                        type="button"
                        disabled={create.isPending}
                        className="flex w-full cursor-pointer items-center gap-2.5 rounded-sm px-2.5 py-2 text-left text-sm text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring disabled:cursor-default disabled:text-ink-4"
                        onClick={() => setStep(number)}
                      >
                        {marker}
                        {name}
                        <span className="sr-only"> (completed)</span>
                      </button>
                    ) : (
                      <div
                        className={cn(
                          "flex items-center gap-2.5 rounded-sm px-2.5 py-2 text-sm",
                          current ? "font-medium text-link" : "text-muted-foreground",
                        )}
                      >
                        {marker}
                        {name}
                      </div>
                    )}
                  </li>
                );
              })}
            </ol>
          </nav>
          <form
            ref={stepForm}
            id={formId}
            noValidate
            className="sb-scroll min-h-0 overflow-y-auto px-5 py-5 sm:px-6"
            onSubmit={(event) => {
              event.preventDefault();
              if (step !== 4) {
                next();
              }
            }}
          >
            <p className="mb-1 text-xs text-muted-foreground sm:hidden">Step {step} of 4</p>
            <h3 ref={heading} tabIndex={-1} className="sb-heading mb-4 outline-none">
              {STEP_NAMES[step - 1]}
            </h3>
            {step === 1 ? (
              <div className="mb-5 grid gap-1.5">
                <Label htmlFor={`${snippetId}-text`}>Paste a command, URL, or MCP config</Label>
                <Textarea
                  id={`${snippetId}-text`}
                  value={snippetText}
                  spellCheck={false}
                  // Next fills the form from the text that it reads, so the text must not change
                  // while it waits. A read-only field keeps the focus.
                  readOnly={filling}
                  aria-invalid={snippetError !== ""}
                  aria-describedby={`${snippetId}-result ${snippetId}-error`}
                  className="max-h-64 min-h-20 font-mono text-xs"
                  placeholder="npx -y @modelcontextprotocol/server-everything"
                  onChange={(event) => {
                    setSnippetText(event.target.value);
                    setUseSnippet(event.target.value.trim() !== "");
                    setSnippetError("");
                  }}
                  onKeyDown={(event) => {
                    if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && useSnippet) {
                      event.preventDefault();
                      void fillFromSnippet();
                    }
                  }}
                />
                <p
                  id={`${snippetId}-result`}
                  role="status"
                  className="text-xs text-muted-foreground empty:hidden"
                  data-testid="snippet-result"
                >
                  {source ? (
                    <>
                      <span className="font-medium text-foreground">{source.title}</span>{" "}
                      <span className="font-mono wrap-anywhere">{source.source}</span>
                    </>
                  ) : null}
                </p>
                <p
                  id={`${snippetId}-error`}
                  aria-live="polite"
                  className="text-xs text-destructive empty:hidden"
                >
                  {snippetError}
                </p>
              </div>
            ) : null}
            {step === 1 ? (
              <fieldset className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3" disabled={filling}>
                <legend className="mb-2.5 text-sm font-medium">Or choose a source</legend>
                {CARDS.map((card) => {
                  /** True when Next uses this card: it matches the form state, and no snippet waits. */
                  const selected =
                    !useSnippet &&
                    (card.key === "npm" || card.key === "pypi"
                      ? values.spec.kind === "package" && values.spec.package.ecosystem === card.key
                      : values.spec.kind === card.key);
                  /** True when the card runs a container, which requires Docker access. */
                  const disabled = card.key !== "remote" && noDocker;
                  return (
                    // biome-ignore lint/a11y/useKeyWithClickEvents: the radio inside handles the keyboard, and Enter submits the step
                    <label
                      key={card.key}
                      className={cn(
                        "flex cursor-pointer flex-col gap-1 rounded-md border bg-card p-3.5 shadow-1 transition-colors duration-150 has-focus-visible:ring-3 has-focus-visible:ring-ring",
                        selected ? "border-selection bg-selection-soft" : "hover:bg-muted",
                        disabled && "cursor-not-allowed opacity-60",
                      )}
                      onClick={(event) => {
                        // A pointer click (detail > 0) selects the card and opens step 2. The
                        // arrow keys fire clicks with detail 0, so they only move the selection.
                        if (event.detail > 0 && !disabled) {
                          selectCard(card.key);
                          setStep(2);
                        }
                      }}
                    >
                      <input
                        type="radio"
                        name="source"
                        className="sr-only"
                        checked={selected}
                        disabled={disabled}
                        onChange={() => selectCard(card.key)}
                      />
                      <span className="flex items-center gap-2 font-medium [&_svg]:size-4 [&_svg]:text-muted-foreground">
                        {card.icon}
                        {card.title}
                      </span>
                      {/* The selected card tints its background, so its text uses the full foreground color to keep the WCAG AA contrast (axe rule color-contrast). */}
                      <span
                        className={cn(
                          "text-xs",
                          selected ? "text-foreground" : "text-muted-foreground",
                        )}
                      >
                        {card.description}
                      </span>
                      {disabled ? (
                        <span className="text-xs text-muted-foreground">
                          Requires Docker access
                        </span>
                      ) : null}
                    </label>
                  );
                })}
              </fieldset>
            ) : null}
            {step === 2 && snippetWarnings.length > 0 ? (
              <div role="status" className={bannerClass("caution", "mb-4 grid gap-1")}>
                <p className="font-medium text-warning">Snippet warnings</p>
                <ul className="grid list-disc gap-0.5 pl-5 text-xs">
                  {snippetWarnings.map((warning) => (
                    <li key={warning}>{warning}</li>
                  ))}
                </ul>
              </div>
            ) : null}
            {step === 2 ? (
              <ConfigurationFields form={form} errors={errors} dockerMode={dockerMode} />
            ) : null}
            {step === 3 ? (
              <IdentityFields
                form={form}
                errors={errors}
                takenSlugs={takenSlugs}
                onSlugEdit={() => setSlugEdited(true)}
              />
            ) : null}
            {step === 4 ? (
              <TestPanel
                state={test.state}
                slug={values.slug}
                separator={separator}
                remote={values.spec.kind === "remote"}
                onFix={() => setStep(2)}
              />
            ) : null}
          </form>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2 border-t px-5 py-3">
          <Button type="button" variant="outline" className="mr-auto" onClick={guard.requestClose}>
            Cancel
          </Button>
          {step > 1 ? (
            <Button
              type="button"
              variant="outline"
              disabled={create.isPending}
              onClick={() => setStep((step - 1) as WizardStep)}
            >
              Back
            </Button>
          ) : null}
          {step < 4 ? (
            <Button type="submit" form={formId} busy={filling}>
              Next
            </Button>
          ) : (
            <>
              {test.state.phase === "failed" ? (
                <Button type="button" variant="outline" onClick={() => setRunKey((key) => key + 1)}>
                  Run test again
                </Button>
              ) : null}
              {/* A busy create keeps the focus; the other create button ignores clicks meanwhile. */}
              <Button
                type="button"
                variant="outline"
                busy={create.isPending && !create.variables?.data.enabled}
                aria-disabled={create.isPending}
                disabled={test.state.phase === "running"}
                onClick={() => void submit(false)}
              >
                Create disabled
              </Button>
              <Button
                type="button"
                busy={create.isPending && create.variables?.data.enabled}
                aria-disabled={create.isPending}
                disabled={test.state.phase !== "passed"}
                onClick={() => void submit(true)}
              >
                Create and start
              </Button>
            </>
          )}
        </div>
      </DialogContent>
      {guard.confirm}
    </Dialog>
  );
}
