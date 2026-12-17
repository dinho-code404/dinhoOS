// Typed client for the DinhoOS Core API.
//
// Every response uses the { data, meta } envelope. Mutating requests must
// carry the session CSRF token; it is supplied by the auth context.

export class ApiError extends Error {
  code: string;
  status: number;
  constructor(code: string, message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
  }
}

let csrfToken = "";

export function setCsrfToken(token: string | undefined) {
  csrfToken = token ?? "";
}

export function getCsrfToken(): string {
  return csrfToken;
}

function emitUnauthorized() {
  window.dispatchEvent(new CustomEvent("dinhoos:unauthorized"));
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  form?: FormData;
  signal?: AbortSignal;
  raw?: boolean;
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = opts.method ?? "GET";
  const headers: Record<string, string> = { Accept: "application/json" };
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  if (!["GET", "HEAD"].includes(method) && csrfToken) {
    headers["X-CSRF-Token"] = csrfToken;
  }
  const response = await fetch(path, {
    method,
    headers,
    credentials: "same-origin",
    body: opts.form ?? (opts.body !== undefined ? JSON.stringify(opts.body) : undefined),
    signal: opts.signal,
  });

  if (response.status === 401) {
    emitUnauthorized();
  }
  if (opts.raw) {
    if (!response.ok) {
      throw new ApiError("request_failed", `request failed with status ${response.status}`, response.status);
    }
    return response as unknown as T;
  }
  const text = await response.text();
  let payload: unknown = null;
  if (text) {
    try {
      payload = JSON.parse(text);
    } catch {
      throw new ApiError("invalid_response", "the server returned an invalid response", response.status);
    }
  }
  if (!response.ok) {
    const shape = payload as { error?: { code?: string; message?: string } } | null;
    const code = shape?.error?.code ?? "request_failed";
    const message = shape?.error?.message ?? `request failed with status ${response.status}`;
    throw new ApiError(code, message, response.status);
  }
  if (payload && typeof payload === "object" && "data" in payload) {
    return (payload as { data: T }).data;
  }
  return payload as T;
}

export const api = {
  get: <T>(path: string, signal?: AbortSignal) => request<T>(path, { signal }),
  post: <T>(path: string, body?: unknown) => request<T>(path, { method: "POST", body }),
  put: <T>(path: string, body?: unknown) => request<T>(path, { method: "PUT", body }),
  patch: <T>(path: string, body?: unknown) => request<T>(path, { method: "PATCH", body }),
  del: <T>(path: string) => request<T>(path, { method: "DELETE" }),
  upload: <T>(path: string, form: FormData) => request<T>(path, { method: "POST", form }),
};

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error) return err.message;
  return "An unexpected error occurred";
}
