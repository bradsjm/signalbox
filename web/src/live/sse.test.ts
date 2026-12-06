/**
 * Contract: `SSEParser` follows the WHATWG event-stream rules for every way a
 * network can split the text, and `streamSSE` turns a byte stream into typed
 * events, sends the request the gateway expects, and rejects a failed response
 * with an `ApiError` that holds the problem details.
 * Defect: a parser that mishandles a CR/LF pair split across chunks, a BOM,
 * a comment, or a multi-line data field drops or merges live events; a decoder
 * that is not in streaming mode corrupts a multibyte character at a chunk
 * border; a request without credentials or content type is rejected by the API.
 * No stronger test covers this: no other test reads a stream or parses SSE.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/api/errors";
import { SSEParser, streamSSE } from "./sse";

/** Stream text with a BOM, a comment, a multi-line data field, CRLF, and CR-only line ends. */
const fixture =
  "\uFEFFevent: snapshot\n" +
  ": data: comment\n" +
  'data: {"n":1}\n' +
  "\n" +
  "data: line1\n" +
  "data:line2\n" +
  "\n" +
  "event: delta\r\n" +
  'data: {"n":2}\r\n' +
  "\r\n" +
  "event: x\r" +
  "data: y\r" +
  "\r";

/** Messages that every split of the fixture must produce. */
const expected = [
  { event: "snapshot", data: '{"n":1}' },
  { event: "message", data: "line1\nline2" },
  { event: "delta", data: '{"n":2}' },
  { event: "x", data: "y" },
];

/** Parses chunks in order and returns all messages, including those from `end`. */
function parseChunks(chunks: string[]) {
  /** Parser under test. */
  const parser = new SSEParser();
  /** Messages collected so far. */
  const messages = chunks.flatMap((chunk) => parser.push(chunk));
  return [...messages, ...parser.end()];
}

describe("SSEParser", () => {
  it("parses the fixture from one chunk", () => {
    expect(parseChunks([fixture])).toEqual(expected);
  });

  it("parses the fixture split at every character offset", () => {
    for (let i = 1; i < fixture.length; i++) {
      expect(parseChunks([fixture.slice(0, i), fixture.slice(i)]), `split at ${i}`).toEqual(
        expected,
      );
    }
  });

  it("parses the fixture split between CR and LF", () => {
    /** Offset of the CR in `event: delta\r\n`. */
    const first = fixture.indexOf("event: delta\r\n") + "event: delta".length;
    /** Offset of the CR in `data: {"n":2}\r\n`. */
    const second = fixture.indexOf('{"n":2}\r\n') + '{"n":2}'.length;
    /** Offset of the CR in the blank `\r\n` line. */
    const third = fixture.indexOf("\r\n\r\n", second) + 2;
    /** Three-way splits that each put a border between a CR and its LF. */
    const splits = [
      [first + 1, first + 2],
      [second + 1, third + 1],
      [1, third + 1],
    ] as const;
    for (const [a, b] of splits) {
      expect(parseChunks([fixture.slice(0, a), fixture.slice(a, b), fixture.slice(b)])).toEqual(
        expected,
      );
    }
  });

  it("drops a message that has no closing blank line", () => {
    /** Parser under test. */
    const parser = new SSEParser();
    expect(parser.push("data: a\n\ndata: b\n")).toEqual([{ event: "message", data: "a" }]);
    expect(parser.end()).toEqual([]);
  });
});

/** Encoder that turns test text into the bytes of a response body. */
const encoder = new TextEncoder();

/** Builds a response whose body delivers each byte chunk in order. */
function streamResponse(chunks: Uint8Array[], init?: ResponseInit): Response {
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        for (const chunk of chunks) {
          controller.enqueue(chunk);
        }
        controller.close();
      },
    }),
    init,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("streamSSE", () => {
  it("delivers named events in order across a split multibyte character", async () => {
    /** Full stream bytes: a step with "é", an unnamed message, a comment, then a result. */
    const bytes = encoder.encode(
      'event: step\ndata: {"name":"é"}\n\ndata: {"ignored":true}\n\n: keep-alive\n\nevent: result\ndata: {"ok":true}\n\n',
    );
    /** Offset between the two bytes of "é". */
    const cut = bytes.indexOf(0xc3) + 1;
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => streamResponse([bytes.slice(0, cut), bytes.slice(cut)])),
    );
    /** Events that the callback received. */
    const received: unknown[] = [];
    await streamSSE<{ step: { name: string }; result: { ok: boolean } }>("/live", {
      signal: new AbortController().signal,
      onEvent: (event) => received.push(event),
    });
    expect(received).toEqual([
      { name: "step", data: { name: "é" } },
      { name: "result", data: { ok: true } },
    ]);
  });

  it("rejects a 422 problem response with an ApiError", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({
              title: "Unprocessable Entity",
              status: 422,
              errors: [{ location: "body.spec.container", message: "required" }],
            }),
            { status: 422, headers: { "Content-Type": "application/problem+json" } },
          ),
      ),
    );
    /** Error that the stream call rejected with. */
    const error = await streamSSE("/servers/test", {
      method: "POST",
      body: {},
      signal: new AbortController().signal,
      onEvent: () => {},
    }).then(
      () => undefined,
      (e: unknown) => e,
    );
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(422);
    expect((error as ApiError).problem?.errors?.[0]?.location).toBe("body.spec.container");
  });

  it("cancels the body when the callback throws, so the connection closes", async () => {
    /** Set when the stream's cancel callback runs. */
    let cancelled = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            new ReadableStream<Uint8Array>({
              start(controller) {
                controller.enqueue(encoder.encode('event: step\ndata: {"n":1}\n\n'));
              },
              cancel() {
                cancelled = true;
              },
            }),
          ),
      ),
    );
    /** Error that the stream call rejected with. */
    const error = await streamSSE<{ step: { n: number } }>("/live", {
      signal: new AbortController().signal,
      onEvent: () => {
        throw new Error("callback failed");
      },
    }).then(
      () => undefined,
      (e: unknown) => e,
    );
    expect(error).toBeInstanceOf(Error);
    expect(cancelled).toBe(true);
  });

  it("sends a POST with the JSON body, content type, and same-origin credentials", async () => {
    /** Fake fetch that records its arguments. */
    const fetchMock = vi.fn(async (_url: string, _init: RequestInit) => streamResponse([]));
    vi.stubGlobal("fetch", fetchMock);
    await streamSSE("/servers/test", {
      method: "POST",
      body: { name: "a" },
      signal: new AbortController().signal,
      onEvent: () => {},
    });
    /** URL and init of the one request. */
    const [url, init] = fetchMock.mock.calls[0] ?? [];
    /** Request headers of the call. */
    const headers = new Headers(init?.headers);
    expect(url).toBe("/api/v1/servers/test");
    expect(init?.method).toBe("POST");
    expect(init?.body).toBe('{"name":"a"}');
    expect(init?.credentials).toBe("same-origin");
    expect(headers.get("Content-Type")).toBe("application/json");
    expect(headers.get("Accept")).toBe("text/event-stream");
  });
});
