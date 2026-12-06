# Spike 5: Huma to Orval round trip

Question: does the `ServerSpec` Go type produce usable TypeScript types and Zod schemas, with Huma field paths mapping to form fields?

Method: `spikes/05-huma-orval/api/` defines the TDS 5.7 types with Huma tags plus a `ResolverWithPath` for kind/source matching, exactly-one-of literal/secretId, the env name regex, and the bearer secret rule. `POST /api/v1/servers/validate` returns 204 (empty output struct, Huma defaults to 204). `go run . openapi` writes OpenAPI 3.1; orval generates `src/gen/api.ts` (TanStack Query) and `src/gen/schemas.ts` (Zod); `src/roundtrip.ts` runs both validators per payload.

Versions: Go 1.26 (go.mod 1.26.10), huma v2.41.0, orval 8.52.0, zod 4.6.7, typescript 7.0.2, @tanstack/react-query 5.108.5.

## Results

| Case | Zod | Huma | Huma `errors[].location` | Strip `body.` maps? |
| --- | --- | --- | --- | --- |
| (a) valid container-stdio | accept | 204 | - | n/a |
| (b) valid remote, bearer | accept | 204 | - | n/a |
| (c) container-stdio, no container | accept | 422 | `body.container` | yes |
| (d) literal and secretId | accept | 422 | `body.env[0]` | yes |
| (e) env name `1BAD` | reject `env[0].name` | 422 | `body.env[0].name` | yes |
| (f) network `bridge` | reject `runtime.network` | 422 | `body.runtime.network` | yes |
| (g) memoryMiB as string | reject `runtime.memoryMiB` | 422 | `body.runtime.memoryMiB` | yes |

## What each side enforces

Zod (from Huma tags): enums (`kind`, `ecosystem`, `transport`, auth `type`, `network`, mount `type`), `format:uri` as `zod.url()`, `minLength`/`minimum`/`maximum`, scalar types, the required/optional shape, and the env name `pattern`.
Huma-only (Resolver): kind-to-source matching, exactly one of literal/secretId, and secretId for bearer auth. The Resolver still checks env names too, so case (e) reports the same location twice (schema pattern plus Resolver).

## Problems found

1. Zod schemas are per-operation (`ValidateServerSpecBody`), not a shared `ServerSpec` schema; the TS `ServerSpec` interface is shared.
2. No `kind` discriminated union in Zod: all source fields are optional, so case (c) passes client-side and fails only server-side.
3. Required slices (`env`, `headers`, `mounts`, `args`) render `.nullable()` (key required, null allowed); `omitempty` slices render `.nullish()`; the wizard must send `[]`, not omit them.
4. Missing nested required property reports at the parent (probe: absent `package.name` gave `body.package`, not `body.package.name`).
5. `override.query.useQuery: true` silently turned the POST into a `useQuery` hook; the orval default correctly gives `useMutation`.
6. Orval 8 uses native `fetch`; no axios dependency is needed.
7. TypeScript 7.0.2 compiles the generated code (`tsc --noEmit` clean); no 6.x fallback was needed.

## Round-trip output (quoted)

```
(a) valid container-stdio
  zod: accept
  huma: status=204
(b) valid remote with bearer auth
  zod: accept
  huma: status=204
(c) missing container for container-stdio
  zod: accept
  huma: status=422 locations=[body.container -> container]
(d) env var with literal and secretId
  zod: accept
  huma: status=422 locations=[body.env[0] -> env[0]]
(e) env name 1BAD
  zod: reject issue=env[0].name
  huma: status=422 locations=[body.env[0].name -> env[0].name, body.env[0].name -> env[0].name]
(f) runtime.network bridge
  zod: reject issue=runtime.network
  huma: status=422 locations=[body.runtime.network -> runtime.network]
(g) memoryMiB as string
  zod: reject issue=runtime.memoryMiB
  huma: status=422 locations=[body.runtime.memoryMiB -> runtime.memoryMiB]
```

## Verdict

Pass with changes: gate wizard source sections by `kind`, alias the validate body schema as the form schema, strip the `body.` prefix for TanStack Form field names, and keep orval's default mutation output.
