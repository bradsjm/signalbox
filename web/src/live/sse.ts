import { readApiError } from "@/api/errors";
import type { LiveDelta, LiveSnapshot, LogLine, TestStreamEvent } from "@/api/gen/signalbox";

/** One server-sent event after parsing: its name and its raw data text. */
export type SSEMessage = {
  /** Event name; `"message"` when the stream gave none. */
  event: string;
  /** Data lines joined with a line feed. */
  data: string;
};

/**
 * Incremental parser for the WHATWG event-stream format.
 * It accepts text chunks split at any offset, including between CR and LF.
 */
export class SSEParser {
  /** Text of the current line that has no line end yet. */
  private buffer = "";
  /** True once the first non-empty chunk arrived, so only the stream start loses a BOM. */
  private started = false;
  /** True when the last chunk ended with CR, so a leading LF in the next chunk is skipped. */
  private skipLF = false;
  /** Data lines of the message that is being read. */
  private dataLines: string[] = [];
  /** Event name of the message that is being read; empty means the default name. */
  private eventName = "";

  /** Feeds one text chunk and returns the messages that it completed. */
  push(chunk: string): SSEMessage[] {
    if (chunk === "") {
      return [];
    }
    /** Pending text and the new chunk. */
    let text = this.buffer + chunk;
    this.buffer = "";
    if (!this.started) {
      this.started = true;
      if (text.startsWith("\uFEFF")) {
        text = text.slice(1);
      }
    }
    if (this.skipLF) {
      this.skipLF = false;
      if (text.startsWith("\n")) {
        text = text.slice(1);
      }
    }
    /** Messages that the lines of this chunk completed. */
    const messages: SSEMessage[] = [];
    /** Offset where the current line starts. */
    let start = 0;
    for (let i = 0; i < text.length; i++) {
      /** Character at the scan position. */
      const ch = text[i];
      if (ch !== "\n" && ch !== "\r") {
        continue;
      }
      /** Completed message for a blank line, else undefined. */
      const message = this.line(text.slice(start, i));
      if (message) {
        messages.push(message);
      }
      if (ch === "\r") {
        if (text[i + 1] === "\n") {
          i++;
        } else if (i + 1 === text.length) {
          this.skipLF = true;
        }
      }
      start = i + 1;
    }
    this.buffer = text.slice(start);
    return messages;
  }

  /** Ends the stream; an incomplete message is dropped, as the specification requires. */
  end(): SSEMessage[] {
    this.buffer = "";
    this.dataLines = [];
    this.eventName = "";
    return [];
  }

  /** Handles one complete line and returns a message when the line is blank and data exists. */
  private line(line: string): SSEMessage | undefined {
    if (line === "") {
      /** Message to send, set only when the block has data. */
      const message =
        this.dataLines.length > 0
          ? { event: this.eventName || "message", data: this.dataLines.join("\n") }
          : undefined;
      this.dataLines = [];
      this.eventName = "";
      return message;
    }
    /** Offset of the first colon, or -1 for a line without a value. A comment line starts with a colon, so its field name is empty and the line is ignored below. */
    const colon = line.indexOf(":");
    /** Field name before the colon. */
    const field = colon < 0 ? line : line.slice(0, colon);
    /** Field value after the colon, without one leading space. */
    let value = colon < 0 ? "" : line.slice(colon + 1);
    if (value.startsWith(" ")) {
      value = value.slice(1);
    }
    if (field === "data") {
      this.dataLines.push(value);
    } else if (field === "event") {
      this.eventName = value;
    }
    return undefined;
  }
}

/** One parsed event of a stream: a union over the event names of `E`, each with its data type. */
export type SSEEvent<E extends Record<string, unknown>> = {
  [K in keyof E & string]: { name: K; data: E[K] };
}[keyof E & string];

/** Events of `GET /live`. */
export type LiveEvents = { snapshot: LiveSnapshot; delta: LiveDelta };

/** Events of `GET /servers/{id}/logs`. */
export type LogEvents = { line: LogLine };

/** Events of `POST /servers/test`, derived from the members of `TestStreamEvent`. */
export type TestEvents = { [M in TestStreamEvent as M["event"]]: M["data"] };

/**
 * Opens an event stream on `/api/v1` and calls `onEvent` for each named event.
 * It resolves when the stream ends and rejects on a non-2xx response, a network error, or abort.
 */
export async function streamSSE<E extends Record<string, unknown>>(
  path: string,
  opts: {
    /** HTTP method; defaults to GET. */
    method?: "GET" | "POST";
    /** JSON request body. */
    body?: unknown;
    /** Signal that closes the stream when aborted. */
    signal: AbortSignal;
    /** Called for each event in stream order. */
    onEvent: (event: SSEEvent<E>) => void;
  },
): Promise<void> {
  /** Request headers; the JSON content type is set only with a body. */
  const headers = new Headers({ Accept: "text/event-stream" });
  if (opts.body !== undefined) {
    headers.set("Content-Type", "application/json");
  }
  /** Response whose body is the event stream. */
  const response = await fetch(`/api/v1${path}`, {
    method: opts.method ?? "GET",
    headers,
    body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
    credentials: "same-origin",
    signal: opts.signal,
  });
  if (!response.ok) {
    throw await readApiError(response);
  }
  if (!response.body) {
    return;
  }
  /** Delivers parsed messages to the caller. Events without a name cannot match a key of `E`. */
  const deliver = (messages: SSEMessage[]): void => {
    /** One parsed message. */
    for (const message of messages) {
      if (message.event === "message") {
        continue;
      }
      opts.onEvent({ name: message.event, data: JSON.parse(message.data) } as SSEEvent<E>);
    }
  };
  /** Reader of the response body bytes. */
  const reader = response.body.getReader();
  /** Decoder that keeps a split multibyte character between chunks. */
  const decoder = new TextDecoder();
  /** Parser that turns text into messages. */
  const parser = new SSEParser();
  try {
    for (;;) {
      /** Next byte chunk, or the end of the stream. */
      const { done, value } = await reader.read();
      if (done) {
        break;
      }
      deliver(parser.push(decoder.decode(value, { stream: true })));
    }
    deliver(parser.push(decoder.decode()));
    parser.end();
  } catch (error) {
    // A parse or callback error must also close the connection, so the server drops its subscriber.
    await reader.cancel().catch(() => {});
    throw error;
  }
}
