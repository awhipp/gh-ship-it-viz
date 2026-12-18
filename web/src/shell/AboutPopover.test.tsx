import { describe, it, expect } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { AboutPopover } from "./AboutPopover";

describe("AboutPopover", () => {
  it("lists the owners searched and the SAML SSO note", async () => {
    render(<AboutPopover owners={["acme", "beta"]} />);

    fireEvent.click(screen.getByRole("button", { name: "About" }));

    expect(await screen.findByText(/Owners searched: acme, beta\./)).toBeInTheDocument();
    expect(screen.getByText(/Organizations enforcing SAML SSO/)).toBeInTheDocument();
  });

  it("says none yet when no owners are searched", async () => {
    render(<AboutPopover owners={[]} />);

    fireEvent.click(screen.getByRole("button", { name: "About" }));

    expect(await screen.findByText(/Owners searched: none yet\./)).toBeInTheDocument();
  });
});
