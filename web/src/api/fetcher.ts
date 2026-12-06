import { type ApiError, readApiError } from "./errors";

/** Error type of every generated hook: `apiFetch` throws `ApiError`, never the raw problem body. */
export type ErrorType<_Body> = ApiError;

/** Orval mutator that sends a request to `/api/v1` and returns the parsed body. */
export async function apiFetch<T>(url: string, options: RequestInit): Promise<T> {
  /** Headers from the generated client, with the JSON accept header added. */
  const headers = new Headers(options.headers);
  headers.set("Accept", "application/json");
  /** Response from the gateway. */
  const response = await fetch(`/api/v1${url}`, {
    ...options,
    credentials: "same-origin",
    headers,
  });
  if (!response.ok) {
    throw await readApiError(response);
  }
  if (response.status === 204) {
    return undefined as T;
  }
  if (response.headers.get("Content-Type")?.includes("json")) {
    return (await response.json()) as T;
  }
  return undefined as T;
}
