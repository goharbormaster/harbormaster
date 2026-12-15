/**
 * Minimal typed fetch client for the HarborMaster API.
 * Same-origin, cookie credentials; throws ApiError with the HTTP
 * status so callers can branch on 401 (login gate) etc.
 */
export class ApiError extends Error {
  status: number;
  body: string;
  constructor(status: number, body: string, message?: string) {
    super(message ?? `HTTP ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const isFormData = typeof FormData !== "undefined" && init?.body instanceof FormData;
  const res = await fetch(path, {
    credentials: "same-origin",
    headers: {
      Accept: "application/json",
      ...(init?.body && !isFormData ? { "Content-Type": "application/json" } : {}),
    },
    ...init,
  });
  const text = await res.text();
  if (!res.ok) throw new ApiError(res.status, text);
  if (!text) return undefined as T;
  try {
    return JSON.parse(text) as T;
  } catch {
    return text as T;
  }
}

export const api = {
  get: <T>(path: string, init?: RequestInit) => request<T>(path, init),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) }),
  put: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "PUT", body: body === undefined ? undefined : JSON.stringify(body) }),
  del: <T>(path: string, body?: unknown) =>
    request<T>(path, {
      method: "DELETE",
      body: body === undefined ? undefined : JSON.stringify(body),
    }),
  postForm: <T>(path: string, body: FormData, init?: RequestInit) =>
    request<T>(path, { ...init, method: "POST", body }),
};

export interface MeResponse {
  authenticated: boolean;
  subject?: string;
  username?: string;
  email?: string;
  displayName?: string;
  firstName?: string;
  lastName?: string;
  title?: string;
  bio?: string;
  showConsole?: boolean;
  provider?: string;
  groups?: string[];
  roles?: string[];
  permissions?: string[];
  avatarUrl?: string;
}

export interface ThemeFamily {
  id: string;
  label: string;
  icon?: string;
  author?: string;
  version?: string;
  description?: string;
  cssUrl: string;
  embedded: boolean;
  modes: string[];
}
