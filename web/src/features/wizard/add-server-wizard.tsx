import { useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { Box, Boxes, Globe, Package, Terminal } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { fieldErrors } from "@/api/form-errors";
import {
  getListServersQueryKey,
  useCreateServer,
  useGetDockerStatus,
  useGetSettings,
  useListServers,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { cn } from "@/lib/utils";
import { ConfigurationFields } from "./configuration-fields";
import { IdentityFields } from "./identity-fields";
import {
  buildCreateBody,
  buildTestBody,
  defaultFormValues,
  formFieldName,
  type ServerKind,
  slugFromSource,
  stepOfField,
  validateStep,
  type WizardStep,
} from "./server-form";
import { TestPanel } from "./test-panel";
import { focusFirstInvalid, useFieldErrors, useServerForm } from "./use-server-form";
import { useServerTest } from "./use-server-test";

/** Step names in the list on the left. */
const STEP_NAMES = ["Source", "Configuration", "Identity, access", "Test and create"] as const;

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

/** Full-height dialog with the four wizard steps (TDS 6.4.5): source, configuration, identity, and test. */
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
  /** Heading of the current step; focus moves here when the step changes. */
  const heading = useRef<HTMLHeadingElement>(null);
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
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          test.abort();
          onClose();
        }
      }}
    >
      <DialogContent className="h-[calc(100svh-2rem)] grid-rows-[auto_1fr_auto] sm:max-w-5xl">
        <DialogHeader>
          <DialogTitle>Add server</DialogTitle>
          <DialogDescription className="sr-only">
            Four steps: source, configuration, identity and access, then test and create.
          </DialogDescription>
        </DialogHeader>
        <div className="grid min-h-0 gap-6 sm:grid-cols-[12rem_1fr]">
          <nav aria-label="Wizard steps">
            <ol className="grid gap-1">
              {STEP_NAMES.map((name, index) => (
                <li
                  key={name}
                  aria-current={step === index + 1 ? "step" : undefined}
                  className={cn(
                    "rounded-md px-3 py-2 text-sm",
                    step === index + 1 ? "bg-muted font-medium" : "text-muted-foreground",
                  )}
                >
                  {index + 1}. {name}
                </li>
              ))}
            </ol>
          </nav>
          <form
            noValidate
            className="min-h-0 overflow-y-auto pr-2"
            onSubmit={(event) => {
              event.preventDefault();
              if (step !== 4) {
                next();
              }
            }}
          >
            <h3 ref={heading} tabIndex={-1} className="mb-4 text-lg font-medium outline-none">
              {step === 1
                ? "How does this server run?"
                : step === 2
                  ? "Configuration"
                  : step === 3
                    ? "Identity and access"
                    : "Test and create"}
            </h3>
            {step === 1 ? (
              <form.Subscribe selector={(state) => state.values.spec}>
                {(spec) => (
                  <fieldset className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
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
                            "flex cursor-pointer flex-col gap-1 rounded-xl border p-4 has-focus-visible:ring-3 has-focus-visible:ring-ring/50",
                            selected && "border-primary bg-primary/5",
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
                          <span className="flex items-center gap-2 font-medium [&_svg]:size-5">
                            {card.icon}
                            {card.title}
                          </span>
                          {/* The selected card tints its background, so its text uses the full foreground color to keep the WCAG AA contrast (axe rule color-contrast). */}
                          <span
                            className={cn(
                              "text-sm",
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
            <DialogFooter className="sticky bottom-0 mt-6 bg-popover pt-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  test.abort();
                  onClose();
                }}
              >
                Cancel
              </Button>
              {step > 1 ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setStep((step - 1) as WizardStep)}
                >
                  Back
                </Button>
              ) : null}
              {step < 4 ? <Button type="submit">Next</Button> : null}
              {step === 4 ? (
                <>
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
                  {test.state.phase === "failed" ? (
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => setRunKey((key) => key + 1)}
                    >
                      Run test again
                    </Button>
                  ) : null}
                </>
              ) : null}
            </DialogFooter>
          </form>
        </div>
      </DialogContent>
    </Dialog>
  );
}
