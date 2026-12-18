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
  const response = await fetch(url, { cache: "no-store" });
  if (!response.ok) {
    throw new HttpError(url, response.status);
  }
  return (await response.json()) as T;
}
