import { useEffect, useState } from "react";
import { applyTheme, readTheme, subscribeToSystemTheme, writeTheme, type ThemeChoice } from "./theme";

const OPTIONS: readonly ThemeChoice[] = ["light", "dark", "system"];

export function ThemeToggle() {
  const [choice, setChoice] = useState<ThemeChoice>(() => readTheme());

  useEffect(() => {
    applyTheme(choice);
    if (choice !== "system") return;
    return subscribeToSystemTheme(() => applyTheme("system"));
  }, [choice]);

  function select(next: ThemeChoice) {
    writeTheme(next);
    setChoice(next);
  }

  return (
    <div
      role="group"
      aria-label="Theme"
      className="inline-flex items-center rounded-md border border-border bg-muted p-0.5 text-xs"
    >
      {OPTIONS.map((option) => {
        const active = choice === option;
        return (
          <button
            key={option}
            type="button"
            aria-pressed={active}
            onClick={() => select(option)}
            className={`rounded px-2 py-0.5 font-medium ${
              active ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"
            }`}
          >
            {option}
          </button>
        );
      })}
    </div>
  );
}
