import { useState } from "react";

export function WarningsControl({ warnings }: { warnings: string[] }) {
  const [open, setOpen] = useState(false);
  const label = warnings.length === 1 ? "1 warning" : `${warnings.length} warnings`;

  return (
    <div>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="underline">
        {label}
      </button>
      {open && (
        <ul className="mt-2 list-disc pl-5">
          {warnings.map((warning, index) => (
            <li key={index}>{warning}</li>
          ))}
        </ul>
      )}
    </div>
  );
}
