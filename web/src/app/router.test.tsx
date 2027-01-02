import { describe, it, expect, vi, afterEach } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "react-router";
import { router } from "./router";
import { flowFixture, overviewFixture, repoFixture } from "../test/fixtures";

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
  it("navigates from a repo flow card to the flow level and back through the breadcrumb", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/flows/")) return jsonResponse(flowFixture());
      if (url.startsWith("/api/repos/")) return jsonResponse(repoFixture());
      return jsonResponse(overviewFixture());
    });
    vi.stubGlobal("fetch", fetchMock);
    await router.navigate("/repos/acme/widgets");

    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );

    fireEvent.click(await screen.findByRole("link", { name: "alpha" }));
    expect(await screen.findByRole("heading", { name: "Issues" })).toBeInTheDocument();
    expect(window.location.pathname).toBe("/repos/acme/widgets/flows/alpha");

    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    fireEvent.click(within(breadcrumb).getByRole("link", { name: "acme/widgets" }));
    expect(await screen.findByRole("link", { name: "alpha" })).toBeInTheDocument();
    expect(window.location.pathname).toBe("/repos/acme/widgets");
    expect(fetchMock.mock.calls.every(([input]) => String(input).startsWith("/api/"))).toBe(true);
  });
});
