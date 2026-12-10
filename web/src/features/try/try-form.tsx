import { ChevronDown } from "lucide-react";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { ConsoleResult, Server, ToolPreset } from "@/api/gen/signalbox";
import { Outcome } from "@/components/outcome";
import { focusFirstInvalid } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { presetValues } from "@/features/server-detail/preset-form";
import {
  buildArguments,
  type FieldModel,
  type FormValues,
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
  /** Runner whose state the Run bar shows. */
  runner: { running: boolean; cancel: () => void; response?: ConsoleResult };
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
  /** Result of the last run, after the form; the outcome in the Run bar scrolls to it. */
  result?: ReactNode;
};

/**
 * Argument form of a Try sheet. Errors show after the first Run and then update on each change; a
 * Run with errors moves focus to the first invalid field. The Run bar sticks to the bottom of the
 * sheet, Ctrl+Enter or Cmd+Enter runs from any field, and the tab keeps the values in its session
 * storage under `sb:try:<serverId>:<storage>` until Reset.
 */
export function TryForm(props: TryFormProps) {
  const { server, fields, storage, runner, onRun, preview, presets, result } = props;
  /** Fields of the form, with the root JSON field for a schema without properties. */
  const model = fields ?? [ROOT_JSON_FIELD];
  /** Session storage key of the values. */
  const key = storage ? `sb:try:${server.id}:${storage}` : "";
  /** Entered values; stored values of this tab win over the schema defaults. */
  const [values, setValues] = useState<FormValues>(() => {
    try {
      /** Values that the tab stored under the key. */
      const stored: unknown = JSON.parse(sessionStorage.getItem(key) ?? "null");
      return { ...initialValues(model), ...(isRecord(stored) ? (stored as FormValues) : {}) };
    } catch {
      return initialValues(model);
    }
  });
  /** True after the first Run; from then on the errors show. */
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
  /** Wrapper of the result, the target of the outcome button. */
  const resultRef = useRef<HTMLDivElement>(null);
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
          setChecked(true);
          if (Object.keys(built.errors).length > 0) {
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
                          ...presetValues(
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
              {result && runner.response ? (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => resultRef.current?.scrollIntoView({ block: "start" })}
                >
                  <span className="sr-only">Result:</span>
                  <Outcome outcome={runner.response.outcome} />
                  <span className="tabular-nums text-muted-foreground">
                    {runner.response.durationMs} ms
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
      {result ? (
        <div ref={resultRef} className="scroll-mt-4">
          {result}
        </div>
      ) : null}
    </>
  );
}
