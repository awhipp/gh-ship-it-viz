export class HttpError extends Error {
  readonly status: number;

  constructor(url: string, status: number) {
    super(`${url} returned ${status}`);
    this.status = status;
  }
}

export function isNotFound(error: unknown): boolean {
  return error instanceof HttpError && error.status === 404;
}

export async function getJson<T>(url: string): Promise<T> {
  const response = await fetch(url);
  if (!response.ok) {
    throw new HttpError(url, response.status);
  }
  return (await response.json()) as T;
}

export type RefreshTarget =
  | { scope: "overview" }
  | { scope: "repo"; repo: string }
  | { scope: "flow"; repo: string; slug: string };

export type RefreshOutcome =
  | { status: "accepted" }
  | { status: "rate-limited"; retryAt: string };

export async function postRefresh(target: RefreshTarget): Promise<RefreshOutcome> {
  const params = new URLSearchParams({ scope: target.scope });
  if (target.scope === "repo" || target.scope === "flow") {
    params.set("repo", target.repo);
  }
  if (target.scope === "flow") {
    params.set("slug", target.slug);
  }
  const url = `/api/refresh?${params.toString()}`;
  const response = await fetch(url, { method: "POST" });
  if (response.status === 202) {
    return { status: "accepted" };
  }
  if (response.status === 429) {
    const body = (await response.json()) as { retryAt: string };
    return { status: "rate-limited", retryAt: body.retryAt };
  }
  throw new HttpError(url, response.status);
}
