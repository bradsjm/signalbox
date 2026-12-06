/**
 * Contract: `apiFetch` is the single door to `/api/v1`: it returns the parsed
 * JSON body, returns undefined for 204, and throws an `ApiError` with the
 * status and the problem details (or undefined details) for a non-2xx response.
 * Defect: a wrong URL prefix, a swallowed error status, or a crash on a
 * non-JSON error body makes every generated hook fail or hide failures.
 * No stronger test covers this: the generated client is not tested.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "./errors";
import { apiFetch } from "./fetcher";

afterEach(() => {
  vi.unstubAllGlobals();
});

/** Replaces `fetch` with a fake that returns `response` and records its calls. */
function stubFetch(response: Response) {
  /** Fake fetch under the test. */
  const fetchMock = vi.fn(async (_url: string, _init: RequestInit) => response);
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

describe("apiFetch", () => {
  it("returns undefined for 204", async () => {
    // The JSON content type with an empty body would make `response.json()` throw.
    stubFetch(new Response(null, { status: 204, headers: { "Content-Type": "application/json" } }));
    expect(await apiFetch("/auth/logout", { method: "POST" })).toBeUndefined();
  });

  it("returns the JSON body of a 200 and sends the request to /api/v1", async () => {
    /** Fake fetch that serves a JSON object. */
    const fetchMock = stubFetch(
      new Response('{"id":"abc"}', {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    expect(await apiFetch("/servers/abc", { method: "GET" })).toEqual({ id: "abc" });
    /** URL and init of the one request. */
    const [url, init] = fetchMock.mock.calls[0] ?? [];
    expect(url).toBe("/api/v1/servers/abc");
    expect(init?.method).toBe("GET");
    expect(init?.credentials).toBe("same-origin");
    expect(new Headers(init?.headers).get("Accept")).toBe("application/json");
  });

  it("throws an ApiError with the problem for a 401", async () => {
    stubFetch(
      new Response('{"title":"Unauthorized","status":401}', {
        status: 401,
        headers: { "Content-Type": "application/problem+json" },
      }),
    );
    /** Error that the call rejected with. */
    const error = await apiFetch("/auth/me", { method: "GET" }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(401);
    expect((error as ApiError).problem).toEqual({ title: "Unauthorized", status: 401 });
  });

  it("throws an ApiError without a problem for a non-JSON 500", async () => {
    stubFetch(new Response("upstream exploded", { status: 500 }));
    /** Error that the call rejected with. */
    const error = await apiFetch("/servers", { method: "GET" }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(500);
    expect((error as ApiError).problem).toBeUndefined();
  });
});
