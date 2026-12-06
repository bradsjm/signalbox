import { defineConfig } from "orval";

/** Input options shared by both targets: the OpenAPI document minus the SSE operations. */
const input = {
  /** Path of the OpenAPI 3.1 document that `gen:openapi` writes. */
  target: "./openapi.json",
  /** Operation filter for hook generation. */
  filters: {
    /** Excluded operations get no hooks, because `fetch` cannot read their event streams. */
    mode: "exclude" as const,
    /** Operation ids of the three SSE operations, which `src/live/sse.ts` reads instead. */
    operationIds: ["stream-live", "stream-server-logs", "test-server"],
    /** Keeps every schema, so the SSE payload types stay in the generated output. */
    includeUnreferencedSchemas: true,
  },
};

/** Orval configuration: a TanStack Query client and Zod schemas from the Huma OpenAPI document. */
export default defineConfig({
  /** Typed TanStack Query hooks that call the API through `apiFetch`. */
  signalbox: {
    /** Shared OpenAPI input. */
    input,
    /** Output options for the query client. */
    output: {
      /** Generated client file path. */
      target: "./src/api/gen/signalbox.ts",
      /** Selects the TanStack React Query output. */
      client: "react-query",
      /** Selects the native `fetch` HTTP client. */
      httpClient: "fetch",
      /** Overrides of the generated request code. */
      override: {
        /** Routes every request through the shared fetcher. */
        mutator: { path: "./src/api/fetcher.ts", name: "apiFetch" },
        /** Options of the fetch client output. */
        fetch: {
          /** Types hook data as the parsed body, not as an HTTP response wrapper. */
          includeHttpResponseReturnType: false,
        },
      },
    },
  },
  /** Zod schemas for form validation. */
  signalboxZod: {
    /** Shared OpenAPI input. */
    input,
    /** Output options for the Zod schemas. */
    output: {
      /** Generated schemas file path. */
      target: "./src/api/gen/signalbox.zod.ts",
      /** Selects the Zod schema output. */
      client: "zod",
    },
  },
});
