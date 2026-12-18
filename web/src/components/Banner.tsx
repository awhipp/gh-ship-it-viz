import type { ReactNode } from "react";
import { Alert } from "./ui/alert";

const tones = {
  warning: "border-amber-400 bg-amber-50 text-amber-900",
  info: "border-blue-400 bg-blue-50 text-blue-900",
  muted: "border-border bg-muted text-muted-foreground",
};

export type BannerVariant = keyof typeof tones;

export function Banner({ variant, className = "", children }: { variant: BannerVariant; className?: string; children: ReactNode }) {
  return (
    <Alert data-variant={variant} className={`${tones[variant]} ${className}`}>
      {children}
    </Alert>
  );
}
