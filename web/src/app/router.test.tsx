import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "react-router";
import { router } from "./router";
import { overviewFixture, repoFixture } from "../test/fixtures";

function jsonResponse(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
}

describe("router", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("serves the repo level at its URL", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) =>
        jsonResponse(String(input).startsWith("/api/repos/") ? repoFixture() : overviewFixture()),
      ),
    );
    await router.navigate("/repos/acme/widgets");

    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );

    expect(await screen.findByRole("link", { name: "alpha" })).toBeInTheDocument();
  });
});
