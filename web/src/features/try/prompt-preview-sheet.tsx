import { useCallback, useMemo } from "react";
import {
  type PromptInfo,
  type PromptPreviewBody,
  previewServerPrompt,
  type Server,
} from "@/api/gen/signalbox";
import { Chip } from "@/components/ui/badge";
import { ContentView, type McpPromptMessage } from "./mcp-content";
import { fieldsOf, stringsSchema } from "./schema-form";
import { TryForm } from "./try-form";
import { ResultPanel, TrySheet, useConsoleRequest } from "./try-sheet";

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
      <TryForm
        fields={fields}
        label={`Arguments of ${prompt.name}`}
        server={server}
        storage={`prompt:${prompt.name}`}
        runner={runner}
        runLabel="Preview"
        onRun={(args) =>
          void runner.run({ name: prompt.name, arguments: args as Record<string, string> })
        }
        result={
          runner.response ? (
            <ResultPanel request={runner.request} response={runner.response}>
              {typeof result?.description === "string" && result.description !== "" ? (
                <p className="text-muted-foreground">{result.description}</p>
              ) : null}
              {messages.map((message, index) => (
                // Messages have no identity; their order is the prompt order.
                // biome-ignore lint/suspicious/noArrayIndexKey: prompt messages are positional
                <div key={index} className="grid gap-1.5">
                  <div>
                    <Chip>{message.role}</Chip>
                  </div>
                  <ContentView block={message.content} />
                </div>
              ))}
            </ResultPanel>
          ) : null
        }
      />
    </TrySheet>
  );
}
