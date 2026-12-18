import { Popover, PopoverContent, PopoverTrigger } from "../components/ui/popover";

export function AboutPopover({ owners }: { owners: string[] }) {
  return (
    <Popover>
      <PopoverTrigger className="text-sm text-muted-foreground underline">About</PopoverTrigger>
      <PopoverContent>
        <p>{`Owners searched: ${owners.join(", ") || "none yet"}.`}</p>
        <p className="mt-2">
          Organizations enforcing SAML SSO need SSO authorization for the gh token, or their flows may be missing.
        </p>
      </PopoverContent>
    </Popover>
  );
}
