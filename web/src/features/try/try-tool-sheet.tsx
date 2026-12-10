import { useCallback, useEffect, useMemo, useState } from "react";
import { callServerTool, type Server, type ToolCallBody, type ToolInfo } from "@/api/gen/signalbox";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Chip, Pill } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { annotationChips } from "@/features/server-detail/annotation-chips";
import { ContentView, type McpContent } from "./mcp-content";
import {
  buildArguments,
  type FieldError,
  type FormValues,
  fieldsOf,
  initialValues,
  rootJsonArguments,
} from "./schema-form";
import { RootJsonField, SchemaFormFields } from "./schema-form-fields";
import {
  type ConsoleState,
  disabledReason,
  ResultPanel,
  RunBar,
  submitOnModEnter,
  TrySheet,
  useConsoleRequest,
} from "./try-sheet";

/** Form values and the last run of one tool, kept while the Tools tab stays open. */
export type ToolDraft = {
  /** Values of the generated form. */
  values: FormValues;
  /** Text of the root JSON field. */
  json: string;
  /** Last request and response. */
  state: ConsoleState<ToolCallBody>;
};

/** Answer to one input request: the elicitation result that the retry sends. */
type InputAnswer = {
  /** Elicitation action. */
  action: "accept" | "decline" | "cancel";
  /** Entered content of an accepted request. */
  content?: Record<string, unknown>;
};

/** One input request of an input-required result. */
type InputRequest = {
  /** Request method, for example `elicitation/create`. */
  method?: string;
  /** Request parameters. */
  params?: {
    /** Question for the user. */
    message?: string;
    /** Schema of the requested content. */
    requestedSchema?: Record<string, unknown>;
  };
};

/** Props of `ElicitationForm`. */
type ElicitationFormProps = {
  /** Input request ID. */
  id: string;
  /** Input request. */
  request: InputRequest;
  /** True while the retry runs. */
  running: boolean;
  /** Receives the answer. */
  onAnswer: (answer: InputAnswer) => void;
};

/** Form for one elicitation request with Submit, Decline, and Cancel. */
function ElicitationForm({ id, request, running, onAnswer }: ElicitationFormProps) {
  /** Fields of the requested schema; elicitation schemas are flat objects. */
  const fields = useMemo(
    () => fieldsOf(request.params?.requestedSchema ?? {}) ?? [],
    [request.params?.requestedSchema],
  );
  /** Entered values. */
  const [values, setValues] = useState<FormValues>(() => initialValues(fields));
  /** Errors of the last Submit. */
  const [errors, setErrors] = useState<Record<string, FieldError>>({});
  return (
    <form
      className="grid gap-3 rounded-md border p-3"
      onKeyDown={submitOnModEnter}
      onSubmit={(event) => {
        event.preventDefault();
        /** Built content and its errors. */
        const built = buildArguments(fields, values);
        setErrors(built.errors);
        if (Object.keys(built.errors).length === 0) {
          onAnswer({ action: "accept", content: built.args });
        }
      }}
    >
      {request.params?.message ? <p className="font-medium">{request.params.message}</p> : null}
      <SchemaFormFields
        fields={fields}
        values={values}
        errors={errors}
        onChange={setValues}
        idPrefix={`try-input-${id}`}
      />
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={running}>
          Submit
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={running}
          onClick={() => onAnswer({ action: "decline" })}
        >
          Decline
        </Button>
        <Button
          type="button"
          variant="ghost"
          disabled={running}
          onClick={() => onAnswer({ action: "cancel" })}
        >
          Cancel
        </Button>
      </div>
    </form>
  );
}

/** Props of `TryToolSheet`. */
type TryToolSheetProps = {
  /** Server that owns the tool. */
  server: Server;
  /** Tool to run. */
  tool: ToolInfo;
  /** Saved values and last run of the tool, if any. */
  draft: ToolDraft | undefined;
  /** Receives the current values and last run, so reopening the tool restores them. */
  onDraft: (draft: ToolDraft) => void;
  /** Opens a resource link of the result. */
  onReadResource: (uri: string) => void;
  /** Closes the sheet. */
  onClose: () => void;
};

/**
 * Try tool sheet: a form generated from the input schema, a confirmation for destructive tools,
 * the formatted result, and forms for elicitation requests that retry the call.
 */
export function TryToolSheet({
  server,
  tool,
  draft,
  onDraft,
  onReadResource,
  onClose,
}: TryToolSheetProps) {
  /** Fields of the input schema, or undefined for one root JSON field. */
  const fields = useMemo(() => fieldsOf(tool.inputSchema), [tool.inputSchema]);
  /** Values of the generated form. */
  const [values, setValues] = useState<FormValues>(
    () => draft?.values ?? initialValues(fields ?? []),
  );
  /** Text of the root JSON field. */
  const [json, setJson] = useState(draft?.json ?? "");
  /** Errors of the last Run by field path; the root JSON field uses the empty path. */
  const [errors, setErrors] = useState<Record<string, FieldError>>({});
  /** Arguments that wait for the destructive confirmation. */
  const [confirming, setConfirming] = useState<Record<string, unknown>>();
  /** Answers to the input requests of the current result by request ID. */
  const [answers, setAnswers] = useState<Record<string, InputAnswer>>({});
  /** Sends one tool call. */
  const send = useCallback(
    (body: ToolCallBody, signal: AbortSignal) => callServerTool(server.id, body, { signal }),
    [server.id],
  );
  /** Runner of the tool calls. */
  const runner = useConsoleRequest(send, draft?.state);
  /** Last request and response. */
  const { request, response } = runner;
  // The Tools tab keeps the values and the last run of each tool while it stays open.
  useEffect(() => {
    onDraft({ values, json, state: { request, response } });
  }, [onDraft, values, json, request, response]);
  /** Reason why the tool cannot run. */
  const blocked = disabledReason(server);

  /** Sends the first call with new arguments. */
  const start = (args: Record<string, unknown>) => {
    setAnswers({});
    void runner.run({ name: tool.name, arguments: args });
  };

  /** Records one input answer and retries when every request has an answer. */
  const answer = (id: string, value: InputAnswer) => {
    /** Answers including this one. */
    const next = { ...answers, [id]: value };
    setAnswers(next);
    /** Input requests of the current result. */
    const pending = Object.keys(
      (response?.result?.inputRequests as Record<string, unknown> | undefined) ?? {},
    );
    if (request && pending.every((key) => key in next)) {
      setAnswers({});
      void runner.run({
        name: tool.name,
        arguments: request.arguments,
        inputResponses: next,
        requestState: response?.result?.requestState as string | undefined,
      });
    }
  };

  /** Input requests of an input-required result. */
  const inputRequests =
    response?.outcome === "input_required"
      ? Object.entries(
          (response.result?.inputRequests as Record<string, InputRequest> | undefined) ?? {},
        )
      : [];
  /** Content blocks of the result. */
  const content = (response?.result?.content as McpContent[] | undefined) ?? [];

  return (
    <TrySheet
      title={tool.name}
      description={tool.description}
      onClose={onClose}
      chips={
        annotationChips(tool).length > 0 || !tool.enabled ? (
          <>
            {annotationChips(tool).map((chip) => (
              <Chip key={chip} tone={chip === "Destructive" ? "caution" : "neutral"}>
                {chip}
              </Chip>
            ))}
            {tool.enabled ? null : <Pill>Disabled</Pill>}
          </>
        ) : undefined
      }
    >
      <form
        className="grid gap-4"
        aria-label={`Arguments of ${tool.name}`}
        onKeyDown={submitOnModEnter}
        onSubmit={(event) => {
          event.preventDefault();
          /** Built arguments and their errors. */
          const built: { args: Record<string, unknown>; errors: Record<string, FieldError> } =
            fields
              ? buildArguments(fields, values)
              : (() => {
                  /** Parsed root JSON text. */
                  const parsed = rootJsonArguments(json);
                  return {
                    args: parsed.args ?? {},
                    errors: parsed.error
                      ? { "": parsed.error }
                      : ({} as Record<string, FieldError>),
                  };
                })();
          setErrors(built.errors);
          if (Object.keys(built.errors).length > 0) {
            return;
          }
          if (tool.destructive) {
            setConfirming(built.args);
            return;
          }
          start(built.args);
        }}
      >
        {fields ? (
          <SchemaFormFields
            fields={fields}
            values={values}
            errors={errors}
            onChange={setValues}
            idPrefix="try-arg"
          />
        ) : (
          <RootJsonField id="try-arg-json" value={json} error={errors[""]} onChange={setJson} />
        )}
        <RunBar running={runner.running} disabledReason={blocked} onCancel={runner.cancel} />
      </form>
      {response ? (
        <ResultPanel
          request={request}
          response={response}
          structured={response.result?.structuredContent}
        >
          {inputRequests.length > 0 ? (
            inputRequests.map(([id, item]) =>
              item.method === "elicitation/create" ? (
                id in answers ? null : (
                  <ElicitationForm
                    key={id}
                    id={id}
                    request={item}
                    running={runner.running}
                    onAnswer={(value) => answer(id, value)}
                  />
                )
              ) : (
                <p key={id} className="text-muted-foreground">
                  Input request {item.method} is not supported.
                </p>
              ),
            )
          ) : content.length === 0 ? (
            <p className="text-muted-foreground">No content.</p>
          ) : (
            content.map((block, index) => (
              // Content blocks have no identity; their order is the result order.
              // biome-ignore lint/suspicious/noArrayIndexKey: result blocks are positional
              <ContentView key={index} block={block} onReadResource={onReadResource} />
            ))
          )}
        </ResultPanel>
      ) : null}
      <AlertDialog
        open={confirming !== undefined}
        onOpenChange={(open) => !open && setConfirming(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Run {tool.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              This tool is marked destructive. It can change or delete data on {server.displayName}.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            {/* Running a tool is not a delete or a rotate, so it uses the primary look. */}
            <AlertDialogAction
              variant="default"
              onClick={() => {
                if (confirming) {
                  start(confirming);
                }
                setConfirming(undefined);
              }}
            >
              Run
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </TrySheet>
  );
}
