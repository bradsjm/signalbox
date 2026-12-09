import { useCallback, useMemo, useState } from "react";
import {
  type PromptInfo,
  type PromptPreviewBody,
  previewServerPrompt,
  type Server,
} from "@/api/gen/signalbox";
import { Badge } from "@/components/ui/badge";
import { ContentView, type McpPromptMessage } from "./mcp-content";
import {
  buildArguments,
  type FieldError,
  type FormValues,
  fieldsOf,
  initialValues,
  stringsSchema,
} from "./schema-form";
import { SchemaFormFields } from "./schema-form-fields";
import {
  disabledReason,
  ResultPanel,
  RunBar,
  submitOnModEnter,
  TrySheet,
  useConsoleRequest,
} from "./try-sheet";

/** Props of `PromptPreviewSheet`. */
type PromptPreviewSheetProps = {
  /** Server that owns the prompt. */
  server: Server;
  /** Prompt to preview. */
  prompt: PromptInfo;
  /** Closes the sheet. */
  onClose: () => void;
};

/** Prompt preview sheet: a form for the prompt arguments, then the messages that the prompt returns. */
export function PromptPreviewSheet({ server, prompt, onClose }: PromptPreviewSheetProps) {
  /** Fields of the prompt arguments; empty without arguments. */
  const fields = useMemo(
    () => fieldsOf(stringsSchema(prompt.arguments ?? [])) ?? [],
    [prompt.arguments],
  );
  /** Entered argument values. */
  const [values, setValues] = useState<FormValues>(() => initialValues(fields));
  /** Errors of the last Preview. */
  const [errors, setErrors] = useState<Record<string, FieldError>>({});
  /** Sends one prompt request. */
  const send = useCallback(
    (body: PromptPreviewBody, signal: AbortSignal) =>
      previewServerPrompt(server.id, body, { signal }),
    [server.id],
  );
  /** Runner of the prompt requests. */
  const runner = useConsoleRequest(send);
  /** Result of the last request. */
  const result = runner.response?.result;
  /** Messages of the result. */
  const messages = (result?.messages as McpPromptMessage[] | undefined) ?? [];

  return (
    <TrySheet title={prompt.name} description={prompt.description} onClose={onClose}>
      <form
        className="grid gap-4"
        aria-label={`Arguments of ${prompt.name}`}
        onKeyDown={submitOnModEnter}
        onSubmit={(event) => {
          event.preventDefault();
          /** Built arguments and their errors. */
          const built = buildArguments(fields, values);
          setErrors(built.errors);
          if (Object.keys(built.errors).length === 0) {
            void runner.run({
              name: prompt.name,
              arguments: built.args as Record<string, string>,
            });
          }
        }}
      >
        {fields.length > 0 ? (
          <SchemaFormFields
            fields={fields}
            values={values}
            errors={errors}
            onChange={setValues}
            idPrefix="try-prompt"
          />
        ) : null}
        <RunBar
          running={runner.running}
          disabledReason={disabledReason(server)}
          onCancel={runner.cancel}
          label="Preview"
        />
      </form>
      {runner.response ? (
        <ResultPanel request={runner.request} response={runner.response}>
          {typeof result?.description === "string" && result.description !== "" ? (
            <p className="text-muted-foreground">{result.description}</p>
          ) : null}
          {messages.map((message, index) => (
            // Messages have no identity; their order is the prompt order.
            // biome-ignore lint/suspicious/noArrayIndexKey: prompt messages are positional
            <div key={index} className="grid gap-1.5">
              <div>
                <Badge variant="secondary">{message.role}</Badge>
              </div>
              <ContentView block={message.content} />
            </div>
          ))}
        </ResultPanel>
      ) : null}
    </TrySheet>
  );
}
