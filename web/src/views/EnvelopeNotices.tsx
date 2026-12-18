import type { Envelope } from "../api/types";
import { Banner } from "../components/Banner";
import { WarningsControl } from "../components/WarningsControl";
import { Tooltip, TooltipContent, TooltipTrigger } from "../components/ui/tooltip";
import { useNow } from "../shell/useNow";
import { clock } from "./format";

export function EnvelopeNotices({ envelope }: { envelope: Envelope }) {
  const { banner, bannerKind, nextPollAt, drift, warnings } = envelope;
  return (
    <div className="mb-4 space-y-2">
      {bannerKind === "rate-limit" && (
        <Banner variant="warning" className="flex flex-wrap items-center gap-2">
          <span>{`GitHub rate limit reached: ${banner}. Next poll ${clock(nextPollAt)}.`}</span>
          <NextPollCountdown nextPollAt={nextPollAt} />
        </Banner>
      )}
      {bannerKind !== "rate-limit" && banner && <Banner variant="warning">{banner}</Banner>}
      {drift.status === "changed" && (
        <Banner variant="info">
          {`ship-it routing drift: pinned ${drift.pinnedVersion}, latest ${drift.latestVersion}.`}
        </Banner>
      )}
      {drift.status === "unavailable" && <Banner variant="muted">drift check unavailable</Banner>}
      {warnings.length > 0 && (
        <Banner variant="warning">
          <WarningsControl warnings={warnings} />
        </Banner>
      )}
    </div>
  );
}

function NextPollCountdown({ nextPollAt }: { nextPollAt: string | null }) {
  const now = useNow(1000);
  if (!nextPollAt) return null;
  const seconds = Math.max(0, Math.ceil((Date.parse(nextPollAt) - now) / 1000));
  return (
    <Tooltip>
      <TooltipTrigger className="underline">{`Next poll in ${seconds}s`}</TooltipTrigger>
      <TooltipContent>{clock(nextPollAt)}</TooltipContent>
    </Tooltip>
  );
}
