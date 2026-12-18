import type { HTMLAttributes } from "react";

export function Alert({ className = "", ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={`rounded-md border p-3 text-sm ${className}`} {...props} />;
}
