import { useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import {
  Box,
  Boxes,
  Check,
  ChevronDown,
  ClipboardPaste,
  Globe,
  Package,
  Terminal,
} from "lucide-react";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import { fieldErrors } from "@/api/form-errors";
import {
  getListServersQueryKey,
  useCreateServer,
  useGetDockerStatus,
  useGetSettings,
  useListServers,
  useParseServerSnippet,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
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
import { cn } from "@/lib/utils";
import { ConfigurationFields } from "./configuration-fields";
import { IdentityFields } from "./identity-fields";
import {
  buildCreateBody,
  buildTestBody,
  defaultFormValues,
  formFieldName,
  formFromSnippet,
  type ServerKind,
  slugFromSource,
  stepOfField,
  validateStep,
  type WizardStep,
} from "./server-form";
import { TestPanel } from "./test-panel";
import { focusFirstInvalid, useFieldErrors, useServerForm } from "./use-server-form";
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
  /** True when the card needs Docker access. */
  needsDocker: boolean;
};

/** Source cards in display order. */
const CARDS: SourceCard[] = [
  {
    key: "container-stdio",
    title: "Docker image (stdio)",
    description: "Runs an image and talks over standard input and output.",
    icon: <Box aria-hidden="true" />,
    needsDocker: true,
  },
  {
    key: "container-http",
    title: "Docker image (HTTP)",
    description: "Runs an image that serves MCP over HTTP.",
    icon: <Boxes aria-hidden="true" />,
    needsDocker: true,
  },
  {
    key: "npm",
    title: "npm package",
    description: "Runs a package with npx.",
    icon: <Package aria-hidden="true" />,
    needsDocker: true,
  },
  {
    key: "pypi",
    title: "PyPI package",
    description: "Runs a package with uvx.",
    icon: <Terminal aria-hidden="true" />,
    needsDocker: true,
  },
  {
    key: "remote",
    title: "Remote server",
    description: "Connects to an MCP server by URL.",
    icon: <Globe aria-hidden="true" />,
    needsDocker: false,
  },
];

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
  /** Navigation function for the redirect to the login page. */
  const navigate = useNavigate();
  /** Current location, which the login redirect returns to. */
  const location = useLocation();
  /** Docker status; mode `none` disables the container cards. */
  const docker = useGetDockerStatus();
  /** Settings with the tool name separator. */
  const settings = useGetSettings();
  /** Existing servers, for the slug uniqueness check. */
  const servers = useListServers();
  /** Mutation that creates the server. */
  const create = useCreateServer();
  /** Form state of all steps. */
  const form = useServerForm(defaultFormValues());
  /** Error messages by form field. */
  const { errors, setErrors, clear } = useFieldErrors();
  /** Server test run of step 4. */
  const test = useServerTest();
  /** Current step. */
  const [step, setStep] = useState<WizardStep>(1);
  /** Counter that a re-run bumps to restart the test effect. */
  const [runKey, setRunKey] = useState(0);
  /** True when the user edited the slug, so the wizard keeps it. */
  const [slugEdited, setSlugEdited] = useState(false);
  /** Slug that the wizard last proposed; the display name follows it while the two are equal. */
  const autoSlug = useRef("");
  /** True while a create request runs. */
  const [creating, setCreating] = useState(false);
  /** Mutation that parses a pasted snippet into a server definition. */
  const parseSnippet = useParseServerSnippet();
  /** True while the snippet panel of step 1 is open. */
  const [snippetOpen, setSnippetOpen] = useState(false);
  /** Text in the snippet field. */
  const [snippetText, setSnippetText] = useState("");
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
  /** Slugs of existing servers. */
  const takenSlugs = (servers.data ?? []).map((server) => server.slug);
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

  // Runs the test while step 4 is open; leaving the step or closing the dialog aborts the stream.
  // biome-ignore lint/correctness/useExhaustiveDependencies: `runKey` restarts the run on demand
  useEffect(() => {
    if (step !== 4) {
      return;
    }
    test.start(buildTestBody(form.state.values));
    return test.abort;
  }, [step, runKey, form, test.start, test.abort]);

  /** Shows API field errors and opens the step that owns the first one. */
  const showApiErrors = (mapped: Record<string, string>) => {
    /** Messages by form field name. */
    const renamed = Object.fromEntries(
      Object.entries(mapped).map(([key, message]) => [formFieldName(key), message]),
    );
    setErrors(renamed);
    /** Name of the first invalid field. */
    const first = Object.keys(renamed)[0];
    setStep(first ? stepOfField(first) : 2);
    focusFirstInvalid('[role="dialog"]');
  };

  // A failed test request has three outcomes. A 401 sends the user to the login page, as the query
  // cache handler does. Field errors return the user to the step that owns the first one. Any other
  // problem stays in the test panel, which shows it.
  const problem = test.state.problem;
  // biome-ignore lint/correctness/useExhaustiveDependencies: the problem object is the trigger
  useEffect(() => {
    if (!problem) {
      return;
    }
    if (problem.status === 401) {
      void navigate({ to: "/login", search: { redirect: location.href } });
      return;
    }
    /** Field messages of the problem. */
    const mapped = fieldErrors(problem.problem);
    if (Object.keys(mapped).length > 0) {
      showApiErrors(mapped);
    }
  }, [problem]);

  /** Validates the current step and moves forward. */
  const next = () => {
    if (step === 1) {
      setStep(2);
      return;
    }
    if (step === 2 || step === 3) {
      /** Values of every field. */
      const values = form.state.values;
      /** Messages of the invalid fields of this step. */
      const found = validateStep(values, step, takenSlugs);
      setErrors(found);
      if (Object.keys(found).length > 0) {
        focusFirstInvalid('[role="dialog"]');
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
        if (values.displayName.trim() === "" || values.displayName === autoSlug.current) {
          form.setFieldValue("displayName", slug);
        }
        autoSlug.current = slug;
      }
      setStep((step + 1) as WizardStep);
    }
  };

  /** Creates the server and closes the wizard. */
  const submit = async (enabled: boolean) => {
    setCreating(true);
    try {
      await create.mutateAsync({ data: buildCreateBody(form.state.values, enabled) });
      await queryClient.invalidateQueries({ queryKey: getListServersQueryKey() });
      toast.success("Server created.");
      onClose();
    } catch (error) {
      reportSubmitError(error, "Create", showApiErrors);
    } finally {
      setCreating(false);
    }
  };

  /** Selects a source card and sets the kind and ecosystem. */
  const selectCard = (key: SourceCard["key"]) => {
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
    setSnippetError("");
    if (snippetText.trim() === "") {
      setSnippetError("Paste a command or config.");
      return;
    }
    try {
      /** Server definition that the gateway read from the snippet. */
      const result = await parseSnippet.mutateAsync({ data: { text: snippetText } });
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
      setErrors({});
      setSnippetWarnings(result.warnings ?? []);
      setStep(2);
    } catch (error) {
      /** Message of the snippet field error, when the gateway rejected the text. */
      const message = error instanceof ApiError ? fieldErrors(error.problem).text : undefined;
      if (message) {
        setSnippetError(message);
        return;
      }
      reportSubmitError(error, "Fill in", () => undefined);
    }
  };

  /** Closes the wizard and stops a running test. */
  const cancel = () => {
    test.abort();
    onClose();
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          cancel();
        }
      }}
    >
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
          <nav aria-label="Wizard steps" className="hidden border-r bg-muted/30 p-3 sm:block">
            <ol className="grid gap-0.5">
              {STEP_NAMES.map((name, index) => {
                /** Number of the step, from 1. */
                const number = (index + 1) as WizardStep;
                /** True for a step before the current one. */
                const done = number < step;
                /** True for the current step. */
                const current = number === step;
                /** Circle with the check of a done step or the number of another step. */
                const marker = (
                  <span
                    aria-hidden="true"
                    className={cn(
                      "inline-flex size-5 shrink-0 items-center justify-center rounded-full text-[0.6875rem] font-semibold tabular-nums",
                      done && "bg-primary text-primary-foreground",
                      current && "border border-link text-link",
                      !done && !current && "border text-muted-foreground",
                    )}
                  >
                    {done ? <Check className="size-3" strokeWidth={3} /> : number}
                  </span>
                );
                return (
                  <li key={name} aria-current={current ? "step" : undefined}>
                    {done ? (
                      <button
                        type="button"
                        disabled={creating}
                        className="flex w-full cursor-pointer items-center gap-2.5 rounded-sm px-2.5 py-2 text-left text-sm text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/45 disabled:cursor-default disabled:opacity-60"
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
                          current
                            ? "bg-card font-medium text-foreground shadow-xs"
                            : "text-muted-foreground",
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
            <h3 ref={heading} tabIndex={-1} className="sb-heading mb-4 text-base outline-none">
              {STEP_NAMES[step - 1]}
            </h3>
            {step === 1 ? (
              <form.Subscribe selector={(state) => state.values.spec}>
                {(spec) => (
                  <fieldset className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
                    <legend className="sr-only">Source</legend>
                    {CARDS.map((card) => {
                      /** True when this card matches the form state. */
                      const selected =
                        card.key === "npm" || card.key === "pypi"
                          ? spec.kind === "package" && spec.package.ecosystem === card.key
                          : spec.kind === card.key;
                      /** True when the card is unavailable without Docker. */
                      const disabled = card.needsDocker && noDocker;
                      return (
                        <label
                          key={card.key}
                          className={cn(
                            "flex cursor-pointer flex-col gap-1 rounded-lg border bg-card p-3.5 transition-colors has-focus-visible:ring-3 has-focus-visible:ring-ring/45",
                            selected
                              ? "border-primary bg-[color-mix(in_oklab,var(--primary)_6%,var(--card))]"
                              : "hover:bg-[color-mix(in_oklab,var(--card),var(--foreground)_3%)]",
                            disabled && "cursor-not-allowed opacity-60",
                          )}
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
                )}
              </form.Subscribe>
            ) : null}
            {step === 1 ? (
              <div className="mt-2.5 rounded-lg border bg-card">
                {/* The button holds only the title, so its name is its visible text; its overlay
                    makes the whole header clickable, and the description stays outside it. */}
                <div className="relative flex items-start gap-2 rounded-lg p-3.5 transition-colors hover:bg-[color-mix(in_oklab,var(--card),var(--foreground)_3%)] has-[:focus-visible]:ring-3 has-[:focus-visible]:ring-ring/45 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground">
                  <ClipboardPaste aria-hidden="true" className="mt-0.5" />
                  <div className="grid flex-1 gap-1">
                    <button
                      type="button"
                      aria-expanded={snippetOpen}
                      aria-controls={`${snippetId}-panel`}
                      aria-describedby={`${snippetId}-description`}
                      className="cursor-pointer text-left font-medium outline-none after:absolute after:inset-0 after:rounded-lg"
                      onClick={() => setSnippetOpen((open) => !open)}
                    >
                      Paste a snippet
                    </button>
                    <p id={`${snippetId}-description`} className="text-xs text-muted-foreground">
                      Fills the next steps from a docker run, npx, or uvx command, a URL, or an MCP
                      JSON config.
                    </p>
                  </div>
                  <ChevronDown
                    aria-hidden="true"
                    className={cn("mt-0.5 transition-transform", snippetOpen && "rotate-180")}
                  />
                </div>
                {snippetOpen ? (
                  <div id={`${snippetId}-panel`} className="grid gap-1.5 border-t p-3.5">
                    <Label htmlFor={`${snippetId}-text`}>Command or config</Label>
                    <Textarea
                      id={`${snippetId}-text`}
                      value={snippetText}
                      spellCheck={false}
                      aria-invalid={snippetError !== ""}
                      aria-describedby={`${snippetId}-error`}
                      className="max-h-64 min-h-24 font-mono text-xs"
                      placeholder="npx -y @modelcontextprotocol/server-everything"
                      onChange={(event) => {
                        setSnippetText(event.target.value);
                        setSnippetError("");
                      }}
                    />
                    <p
                      id={`${snippetId}-error`}
                      aria-live="polite"
                      className="text-xs text-destructive empty:hidden"
                    >
                      {snippetError}
                    </p>
                    <div>
                      <Button
                        type="button"
                        variant="outline"
                        disabled={parseSnippet.isPending}
                        onClick={() => void fillFromSnippet()}
                      >
                        Fill in
                      </Button>
                    </div>
                  </div>
                ) : null}
              </div>
            ) : null}
            {step === 2 && snippetWarnings.length > 0 ? (
              <div
                role="status"
                className="mb-4 grid gap-1 rounded-lg border border-[color-mix(in_oklab,var(--warning)_30%,transparent)] bg-[color-mix(in_oklab,var(--warning)_8%,var(--card))] p-3 text-sm"
              >
                <p className="font-medium">Snippet warnings</p>
                <ul className="grid list-disc gap-0.5 pl-5 text-xs">
                  {snippetWarnings.map((warning) => (
                    <li key={warning}>{warning}</li>
                  ))}
                </ul>
              </div>
            ) : null}
            {step === 2 ? (
              <ConfigurationFields
                form={form}
                errors={errors}
                clear={clear}
                dockerMode={dockerMode}
              />
            ) : null}
            {step === 3 ? (
              <IdentityFields
                form={form}
                errors={errors}
                clear={clear}
                onSlugEdit={() => setSlugEdited(true)}
              />
            ) : null}
            {step === 4 ? (
              <form.Subscribe selector={(state) => state.values}>
                {(values) => (
                  <TestPanel
                    state={test.state}
                    slug={values.slug}
                    separator={separator}
                    remote={values.spec.kind === "remote"}
                    onFix={() => setStep(2)}
                  />
                )}
              </form.Subscribe>
            ) : null}
          </form>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2 border-t px-5 py-3">
          <Button type="button" variant="outline" className="mr-auto" onClick={cancel}>
            Cancel
          </Button>
          {step > 1 ? (
            <Button
              type="button"
              variant="outline"
              disabled={creating}
              onClick={() => setStep((step - 1) as WizardStep)}
            >
              Back
            </Button>
          ) : null}
          {step < 4 ? (
            <Button type="submit" form={formId}>
              Next
            </Button>
          ) : (
            <>
              {test.state.phase === "failed" ? (
                <Button type="button" variant="outline" onClick={() => setRunKey((key) => key + 1)}>
                  Run test again
                </Button>
              ) : null}
              <Button
                type="button"
                variant="outline"
                disabled={creating || test.state.phase === "running"}
                onClick={() => void submit(false)}
              >
                Create disabled
              </Button>
              <Button
                type="button"
                disabled={creating || test.state.phase !== "passed"}
                onClick={() => void submit(true)}
              >
                Create and start
              </Button>
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
