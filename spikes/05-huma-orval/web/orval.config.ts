// Orval configuration for spike 5: it generates the TanStack Query client
// and the Zod schemas from the Huma OpenAPI document.
const config = {
  // signalbox generates the typed TanStack Query client.
  signalbox: {
    // input is the Huma OpenAPI 3.1 document.
    input: "./openapi.json",
    // output controls the generated query client file.
    output: {
      // target is the generated client file path.
      target: "./src/gen/api.ts",
      // client selects the TanStack React Query output.
      client: "react-query",
    },
  },
  // signalboxZod generates the Zod schemas for wizard forms.
  signalboxZod: {
    // input is the same Huma OpenAPI 3.1 document.
    input: "./openapi.json",
    // output controls the generated Zod schema file.
    output: {
      // target is the generated schemas file path.
      target: "./src/gen/schemas.ts",
      // client selects the Zod schema output.
      client: "zod",
    },
  },
};

export default config;
