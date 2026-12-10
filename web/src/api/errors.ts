/** RFC 9457 problem details that the API returns for a failed request. */
export type Problem = {
  /** Short summary of the problem type. */
  title?: string;
  /** HTTP status code of the response. */
  status?: number;
  /** Explanation specific to this occurrence. */
  detail?: string;
  /** Field errors; a location starts with `body.` for a request body field. */
  errors?: {
    /** Location of the invalid field, for example `body.spec.container`. */
    location?: string;
    /** Message that describes the error. */
    message?: string;
    /** Rejected value. */
    value?: unknown;
  }[];
};

/** Error that a request throws for a non-2xx response. */
export class ApiError extends Error {
  /** HTTP status code of the response. */
  readonly status: number;
  /** Parsed problem details, or undefined when the body is not a problem object. */
  readonly problem: Problem | undefined;

  /** Creates an error from a response status and its parsed problem details. */
  constructor(status: number, problem: Problem | undefined) {
    super(problem?.detail ?? problem?.title ?? `Request failed with status ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.problem = problem;
  }
}

/** Reads the body of a non-2xx response and returns the matching `ApiError`. */
export async function readApiError(response: Response): Promise<ApiError> {
  /** Raw body text; an unreadable body counts as empty. */
  const text = await response.text().catch(() => "");
  /** Parsed problem, set only when the body is a JSON object. */
  let problem: Problem | undefined;
  try {
    /** Parsed JSON value of the body. */
    const parsed: unknown = JSON.parse(text);
    if (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)) {
      problem = parsed as Problem;
    }
  } catch {
    problem = undefined;
  }
  return new ApiError(response.status, problem);
}

/** Returns the message of a caught value: the `message` of an `Error`, else the value as text. */
export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
