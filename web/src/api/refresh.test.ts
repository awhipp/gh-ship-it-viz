import { afterEach, describe, expect, it, vi } from "vitest";
import { HttpError, postRefresh } from "./client";

describe("postRefresh", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("posts overview refresh and returns accepted on 202", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 202 }));
    vi.stubGlobal("fetch", fetchMock);

    const outcome = await postRefresh({ scope: "overview" });

    expect(outcome).toEqual({ status: "accepted" });
    expect(fetchMock).toHaveBeenCalledWith("/api/refresh?scope=overview", { method: "POST" });
  });

  it("encodes repo query parameter for repo scope", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 202 }));
    vi.stubGlobal("fetch", fetchMock);

    const outcome = await postRefresh({ scope: "repo", repo: "acme/widgets" });

    expect(outcome).toEqual({ status: "accepted" });
    expect(fetchMock).toHaveBeenCalledWith("/api/refresh?scope=repo&repo=acme%2Fwidgets", {
      method: "POST",
    });
  });

  it("encodes repo and slug query parameters for flow scope", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 202 }));
    vi.stubGlobal("fetch", fetchMock);

    const outcome = await postRefresh({ scope: "flow", repo: "acme/widgets", slug: "alpha" });

    expect(outcome).toEqual({ status: "accepted" });
    expect(fetchMock).toHaveBeenCalledWith("/api/refresh?scope=flow&repo=acme%2Fwidgets&slug=alpha", {
      method: "POST",
    });
  });

  it("returns rate-limited outcome with retryAt on 429", async () => {
    const retryAt = "2026-12-18T10:01:30Z";
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ retryAt }), {
        status: 429,
        headers: { "Content-Type": "application/json", "Retry-After": "30" },
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const outcome = await postRefresh({ scope: "overview" });

    expect(outcome).toEqual({ status: "rate-limited", retryAt });
  });

  it("throws HttpError on non-202 non-429 responses", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response("bad request", { status: 400 }));
    vi.stubGlobal("fetch", fetchMock);

    await expect(postRefresh({ scope: "overview" })).rejects.toEqual(
      expect.objectContaining({ name: "Error", status: 400 }),
    );
    await expect(postRefresh({ scope: "overview" })).rejects.toBeInstanceOf(HttpError);
  });
});
