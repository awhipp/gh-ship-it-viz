import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { Banner } from "./Banner";

describe("Banner", () => {
  it("renders the warning variant", () => {
    render(<Banner variant="warning">Rate limited</Banner>);

    expect(screen.getByText("Rate limited")).toHaveAttribute("data-variant", "warning");
  });

  it("renders the info variant", () => {
    render(<Banner variant="info">Drift found</Banner>);

    expect(screen.getByText("Drift found")).toHaveAttribute("data-variant", "info");
  });

  it("renders the muted variant", () => {
    render(<Banner variant="muted">Drift unknown</Banner>);

    expect(screen.getByText("Drift unknown")).toHaveAttribute("data-variant", "muted");
  });
});
