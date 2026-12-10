import { ChevronDown } from "lucide-react";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { ConsoleResult, Server, ToolPreset } from "@/api/gen/signalbox";
import { bannerClass } from "@/components/banner";
import { CodeBlock } from "@/components/code-block";
import { Outcome } from "@/components/outcome";
import { focusFirstInvalid } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  buildArguments,
  type FieldModel,
  type FormValues,
  formValues,
  initialValues,
  isRecord,
  ROOT_JSON_FIELD,
} from "./schema-form";
import { SchemaFormFields } from "./schema-form-fields";
import { disabledReason } from "./try-sheet";

/** True on macOS, iPadOS, and iOS, where the Run shortcut uses the Command key. */
const APPLE_PLATFORM = /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent);

/** Props of `TryForm`. */
type TryFormProps = {
  /** Server that runs the request; Run is disabled while it cannot. */
  server: Server;
  /** Fields of the schema; undefined shows one JSON field for all arguments. */
  fields: FieldModel[] | undefined;
  /** Accessible name of the form. */
  label: string;
  /** Kind and name, for example `tool:search`, under which the tab keeps the values; omit to keep none. */
  storage?: string;
  /** Runner whose state the Run bar and the result panel show. */
  runner: { running: boolean; cancel: () => void; request?: unknown; response?: ConsoleResult };
  /** Label of the Run button. */
  runLabel?: string;
  /** Receives the valid arguments of a Run. */
  onRun: (args: Record<string, unknown>) => void;
  /** Content after the fields, from the current values, for example the expanded URI. */
  preview?: (values: FormValues) => ReactNode;
  /** Buttons after Run, for example Decline. */
  actions?: ReactNode;
  /** Presets of the tool; their fixed values can fill the form. */
  presets?: ToolPreset[];
  /**
   * Formatted view of the last response for the Result tab; with it, the result panel follows the
   * form, and the outcome in the Run bar scrolls to it.
   */
  result?: ReactNode;
  /** Structured content of a tool result; adds the Structured tab when defined. */
  structured?: unknown;
};

/**
 * Argument form of a Try sheet. Errors show after the first failed Run and then update on each
 * change; a Run with errors moves focus to the first invalid field. The Run bar sticks to the
 * bottom of the sheet, Ctrl+Enter or Cmd+Enter runs from any field, and the tab keeps the values in
 * its session storage under `sb:try:<serverId>:<storage>` until Reset. The result panel follows
 * the form.
 */
export function TryForm(props: TryFormProps) {
  /** Props that the form reads more than once. */
  const { server, fields, storage, runner, onRun, preview, presets, result } = props;
  /** Response that the result panel shows; elicitation forms have no result panel. */
  const response = result === undefined ? undefined : runner.response;
  /** Fields of the form, with the root JSON field for a schema without properties. */
  const model = fields ?? [ROOT_JSON_FIELD];
  /** Session storage key of the values. */
  const key = storage ? `sb:try:${server.id}:${storage}` : "";
  /** Entered values; values that this form stored in the tab win over the schema defaults. */
  const [values, setValues] = useState<FormValues>(() => {
    /** Values that the tab stored under the key. */
    const stored: unknown = JSON.parse(sessionStorage.getItem(key) ?? "null");
    return { ...initialValues(model), ...(isRecord(stored) ? (stored as FormValues) : {}) };
  });
  /** True after the first failed Run; from then on the errors show. */
  const [checked, setChecked] = useState(false);
  // The values stay for the tab only, because arguments can hold secrets.
  useEffect(() => {
    if (key) {
      sessionStorage.setItem(key, JSON.stringify(values));
    }
  }, [key, values]);
  /** Arguments and errors of the current values. */
  const built = buildArguments(model, values);
  /** Why requests cannot run. */
  const blocked = disabledReason(server);
  /** Id of the disabled reason, which describes Run. */
  const reasonId = useId();
  /** Prefix of the field ids. */
  const idPrefix = useId();
  /** Result panel, the target of the outcome button. */
  const resultRef = useRef<HTMLElement>(null);
  return (
    <>
      <form
        noValidate
        aria-label={props.label}
        className="grid gap-4"
        onKeyDown={(event) => {
          if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
            event.preventDefault();
            event.currentTarget.requestSubmit();
          }
        }}
        onSubmit={(event) => {
          event.preventDefault();
          if (Object.keys(built.errors).length > 0) {
            setChecked(true);
            focusFirstInvalid(event.currentTarget);
          } else if (!runner.running && !blocked) {
            // The root JSON field holds the whole arguments object.
            onRun(fields ? built.args : ((built.args[""] as Record<string, unknown>) ?? {}));
          }
        }}
      >
        {key && model.length > 0 ? (
          <div className="flex flex-wrap justify-end gap-2">
            {fields && presets?.length ? (
              <DropdownMenu>
                <DropdownMenuTrigger render={<Button variant="outline" size="sm" />}>
                  Fill from preset
                  <ChevronDown aria-hidden="true" />
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  {presets.map((preset) => (
                    <DropdownMenuItem
                      key={preset.id}
                      className="font-mono"
                      onSelect={() =>
                        setValues({
                          ...values,
                          ...formValues(
                            fields.filter((field) => field.name in preset.arguments),
                            preset.arguments,
                          ),
                        })
                      }
                    >
                      {preset.name}
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            ) : null}
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setValues(initialValues(model));
                setChecked(false);
              }}
            >
              Reset
            </Button>
          </div>
        ) : null}
        <SchemaFormFields
          fields={model}
          values={values}
          errors={checked ? built.errors : {}}
          onChange={setValues}
          idPrefix={idPrefix}
        />
        {preview?.(values)}
        <div className="sticky bottom-0 z-10 -mx-5 grid gap-1.5 border-t border-border bg-popover px-5 py-3">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="submit"
              data-testid="try-run"
              busy={runner.running}
              disabled={blocked !== undefined}
              aria-describedby={blocked ? reasonId : undefined}
              aria-keyshortcuts={APPLE_PLATFORM ? "Meta+Enter" : "Control+Enter"}
            >
              {props.runLabel ?? "Run"}
            </Button>
            {runner.running ? (
              <Button variant="outline" onClick={runner.cancel}>
                Cancel
              </Button>
            ) : null}
            {props.actions}
            {/* Run names the shortcut in `aria-keyshortcuts`, so the key hint is visual only. */}
            <span aria-hidden="true" className="sb-kbd pointer-coarse:hidden">
              {APPLE_PLATFORM ? "⌘↵" : "Ctrl ↵"}
            </span>
            <div role="status" className="ml-auto">
              {response ? (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => resultRef.current?.scrollIntoView({ block: "start" })}
                >
                  <span className="sr-only">Result:</span>
                  <Outcome outcome={response.outcome} />
                  <span className="tabular-nums text-muted-foreground">
                    {response.durationMs} ms
                  </span>
                </Button>
              ) : null}
            </div>
          </div>
          {blocked ? (
            <p id={reasonId} className="text-xs text-muted-foreground">
              {blocked}
            </p>
          ) : null}
        </div>
      </form>
      {response ? (
        // The outcome and the duration show in the Run bar.
        <section
          ref={resultRef}
          className="grid scroll-mt-4 gap-3"
          data-testid="try-result"
          aria-label="Result"
        >
          {response.error ? (
            <div role="alert" className={bannerClass("fail", "grid gap-2")}>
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
              {props.structured !== undefined ? (
                <TabsTrigger value="structured">Structured</TabsTrigger>
              ) : null}
              <TabsTrigger value="raw">Raw</TabsTrigger>
            </TabsList>
            {response.result ? (
              <TabsContent value="result" className="grid gap-3 pt-2">
                {result}
              </TabsContent>
            ) : null}
            {props.structured !== undefined ? (
              <TabsContent value="structured" className="pt-2">
                <CodeBlock
                  code={JSON.stringify(props.structured, null, 2)}
                  language="json"
                  copyLabel="Copy structured content"
                />
              </TabsContent>
            ) : null}
            <TabsContent value="raw" className="grid gap-3 pt-2">
              <CodeBlock
                code={JSON.stringify(runner.request, null, 2)}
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
      ) : null}
    </>
  );
}
