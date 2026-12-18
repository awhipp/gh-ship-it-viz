import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { ThemeToggle } from "./ThemeToggle";
import { THEME_KEY, parseTheme, readTheme, resolveTheme, writeTheme } from "./theme";

function stubMatchMedia(initialDark: boolean) {
  let matches = initialDark;
  const listeners = new Set<(event: MediaQueryListEvent) => void>();

  const media: MediaQueryList = {
    get matches() {
      return matches;
    },
    media: "(prefers-color-scheme: dark)",
    onchange: null,
    addEventListener: vi.fn((type: string, listener: EventListenerOrEventListenerObject) => {
      if (type === "change" && typeof listener === "function") {
        listeners.add(listener as (event: MediaQueryListEvent) => void);
      }
    }),
    removeEventListener: vi.fn((type: string, listener: EventListenerOrEventListenerObject) => {
      if (type === "change" && typeof listener === "function") {
        listeners.delete(listener as (event: MediaQueryListEvent) => void);
      }
    }),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  };

  vi.stubGlobal("matchMedia", vi.fn(() => media));

  return {
    media,
    setDark(next: boolean) {
      matches = next;
      const event = { matches: next, media: media.media } as MediaQueryListEvent;
      for (const listener of [...listeners]) {
        listener(event);
      }
    },
    listenerCount() {
      return listeners.size;
    },
  };
}

function readBootScript(): string {
  const html = readFileSync(resolve(import.meta.dirname, "../../index.html"), "utf8");
  const match = html.match(/<head>[\s\S]*?<script>([\s\S]*?)<\/script>[\s\S]*?<\/head>/);
  if (!match) {
    throw new Error("Expected an inline boot script inside <head> of web/index.html");
  }
  return match[1];
}

describe("theme helpers", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.classList.remove("dark");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("treats missing and invalid stored values as system", () => {
    expect(readTheme()).toBe("system");
    expect(parseTheme(null)).toBe("system");
    expect(parseTheme("sepia")).toBe("system");

    localStorage.setItem(THEME_KEY, "invalid");
    expect(readTheme()).toBe("system");
  });

  it("writes and reads each of the three choices", () => {
    for (const choice of ["light", "dark", "system"] as const) {
      writeTheme(choice);
      expect(localStorage.getItem(THEME_KEY)).toBe(choice);
      expect(readTheme()).toBe(choice);
    }
  });

  it("resolves explicit choices and delegates system to prefers-color-scheme", () => {
    expect(resolveTheme("light", true)).toBe("light");
    expect(resolveTheme("light", false)).toBe("light");
    expect(resolveTheme("dark", true)).toBe("dark");
    expect(resolveTheme("dark", false)).toBe("dark");
    expect(resolveTheme("system", true)).toBe("dark");
    expect(resolveTheme("system", false)).toBe("light");
  });
});

describe("ThemeToggle", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.classList.remove("dark");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("offers light, dark, and system options", () => {
    stubMatchMedia(false);
    render(createElement(ThemeToggle));

    expect(screen.getByRole("button", { name: "light" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "dark" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "system" })).toBeInTheDocument();
  });

  it("follows the OS scheme when no choice is stored and updates on OS change", () => {
    const os = stubMatchMedia(true);
    const { unmount } = render(createElement(ThemeToggle));

    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(screen.getByRole("button", { name: "system" })).toHaveAttribute("aria-pressed", "true");

    act(() => {
      os.setDark(false);
    });
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    unmount();
    expect(os.listenerCount()).toBe(0);
  });

  it("persists light and dark across remount regardless of OS scheme", () => {
    const os = stubMatchMedia(true);
    const first = render(createElement(ThemeToggle));

    fireEvent.click(screen.getByRole("button", { name: "light" }));
    expect(localStorage.getItem(THEME_KEY)).toBe("light");
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(os.listenerCount()).toBe(0);

    first.unmount();

    const second = render(createElement(ThemeToggle));
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(screen.getByRole("button", { name: "light" })).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(screen.getByRole("button", { name: "dark" }));
    expect(localStorage.getItem(THEME_KEY)).toBe("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);

    second.unmount();

    os.setDark(false);
    render(createElement(ThemeToggle));
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(screen.getByRole("button", { name: "dark" })).toHaveAttribute("aria-pressed", "true");
  });

  it("persists system and follows the OS scheme after remount", () => {
    const os = stubMatchMedia(false);
    const first = render(createElement(ThemeToggle));

    fireEvent.click(screen.getByRole("button", { name: "dark" }));
    expect(document.documentElement.classList.contains("dark")).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "system" }));
    expect(localStorage.getItem(THEME_KEY)).toBe("system");
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    first.unmount();

    os.setDark(true);
    render(createElement(ThemeToggle));
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(screen.getByRole("button", { name: "system" })).toHaveAttribute("aria-pressed", "true");

    act(() => {
      os.setDark(false);
    });
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });

  it("resolves an invalid stored value to system", () => {
    stubMatchMedia(true);
    localStorage.setItem(THEME_KEY, "neon");

    render(createElement(ThemeToggle));

    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(screen.getByRole("button", { name: "system" })).toHaveAttribute("aria-pressed", "true");
  });
});

describe("index.html boot script", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.classList.remove("dark");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("sets the dark class before first paint for each stored state", () => {
    const script = readBootScript();
    const run = () => new Function(script)();

    const os = stubMatchMedia(true);
    run();
    expect(document.documentElement.classList.contains("dark")).toBe(true);

    localStorage.setItem(THEME_KEY, "invalid");
    run();
    expect(document.documentElement.classList.contains("dark")).toBe(true);

    localStorage.setItem(THEME_KEY, "light");
    run();
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    os.setDark(false);
    localStorage.setItem(THEME_KEY, "dark");
    run();
    expect(document.documentElement.classList.contains("dark")).toBe(true);

    localStorage.setItem(THEME_KEY, "system");
    run();
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });
});
