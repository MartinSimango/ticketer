import type { components, paths } from "./schema.gen";

type Method = "get" | "post" | "put" | "patch" | "delete";

/** The paths that support method M. */
type PathsFor<M extends Method> = {
  [P in keyof paths]: paths[P][M] extends { responses: unknown } ? P : never;
}[keyof paths];

type JSONContent<T> = { content: { "application/json": T } };

type PathParams<Op> = Op extends { parameters: { path: infer T } }
  ? { path: T }
  : unknown;
type QueryParams<Op> = Op extends { parameters: { query?: infer T } }
  ? [T] extends [undefined]
    ? unknown
    : { query?: T }
  : unknown;
type Body<Op> = Op extends { requestBody: JSONContent<infer T> }
  ? { body: T }
  : unknown;
type Options<Op> = PathParams<Op> & QueryParams<Op> & Body<Op>;

/** The JSON a successful request answers with; undefined for a 204. */
type Result<Op> = Op extends { responses: { 200: JSONContent<infer T> } }
  ? T
  : Op extends { responses: { 201: JSONContent<infer T> } }
    ? T
    : undefined;

type ErrorBody = components["schemas"]["Error"];

/**
 * A failed request. `message` can be shown to the user. `code` is the API's, or
 * "unreachable" or "bad_response" when no proper answer came.
 */
export class ApiError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.code = code;
  }
}

/** Calls the daemon. Paths, parameters, bodies and results follow api/spec.yaml. */
export async function request<M extends Method, P extends PathsFor<M>>(
  method: M,
  path: P,
  ...[options]: unknown extends Options<paths[P][M]>
    ? []
    : object extends Options<paths[P][M]>
      ? [Options<paths[P][M]>?]
      : [Options<paths[P][M]>]
): Promise<Result<paths[P][M]>> {
  const {
    path: pathParams = {},
    query = {},
    body,
  } = (options ?? {}) as {
    path?: Record<string, string>;
    query?: Record<string, string | undefined>;
    body?: unknown;
  };

  let url = path.replace(/\{(\w+)\}/g, (_, name: string) =>
    encodeURIComponent(pathParams[name] ?? "")
  );
  const search = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    if (value !== undefined) search.set(name, value);
  }
  if (search.size > 0) url += `?${search}`;

  let res: Response;
  try {
    res = await fetch(url, {
      method: method.toUpperCase(),
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError("unreachable", "Can't reach Ticketer. Is it running?");
  }

  if (res.status === 204) return undefined as Result<paths[P][M]>;
  const data: unknown = await res.json().catch(() => undefined);
  if (!res.ok) throw toApiError(res.status, data);
  if (data === undefined) {
    throw new ApiError("bad_response", "Ticketer sent an answer that isn't JSON.");
  }
  return data as Result<paths[P][M]>;
}

function toApiError(status: number, data: unknown): ApiError {
  const { code, message, fields } = (data ?? {}) as Partial<ErrorBody>;
  if (!code || !message) {
    return new ApiError("bad_response", `The request failed (HTTP ${status}).`);
  }
  // message only covers the first field at fault.
  return new ApiError(
    code,
    fields?.length ? fields.map((f) => f.message).join("; ") : message
  );
}

/** Text to show the user for anything a request threw. */
export function errorMessage(err: unknown): string {
  return err instanceof ApiError ? err.message : "Something went wrong.";
}
