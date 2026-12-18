import type { HTMLAttributes, ReactNode } from "react";
import { Alert } from "./ui/alert";

const tones = {
  warning: "border-warning-border bg-warning text-warning-foreground",
  info: "border-info-border bg-info text-info-foreground",
  muted: "border-border bg-muted text-muted-foreground",
};

export type BannerVariant = keyof typeof tones;

export function Banner({
  variant,
  className = "",
  children,
  ...props
}: { variant: BannerVariant; className?: string; children: ReactNode } & HTMLAttributes<HTMLDivElement>) {
  return (
    <Alert data-variant={variant} className={`${tones[variant]} ${className}`} {...props}>
      {children}
    </Alert>
  );
}
