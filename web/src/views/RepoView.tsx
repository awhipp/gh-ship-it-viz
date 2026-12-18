import { memo } from "react";
import { Link, useParams } from "react-router";
import { isNotFound } from "../api/client";
import { useRepo } from "../api/repo";
import type { FlowCard, StageGroup } from "../api/types";
import { Banner } from "../components/Banner";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { NotFoundView } from "./NotFoundView";
import { RepoSkeleton } from "./RepoSkeleton";
import { groupHeading } from "./format";

export function RepoView() {
  const { owner = "", repo = "" } = useParams();
  const repository = `${owner}/${repo}`;
  const { data, error } = useRepo(owner, repo);

  if (error && isNotFound(error)) return <NotFoundView name={repository} />;

  const notice = error ? (
    <p role="alert" className="mb-4 rounded-md border border-border p-3 text-sm">
      Cannot reach the local server: {error.message}
    </p>
  ) : null;

  if (!data || data.state === "pending") {
    return (
      <>
        {notice}
        <RepoSkeleton />
      </>
    );
  }

  return (
    <>
      {notice}
      {data.groups.length === 0 ? (
        <p className="text-muted-foreground">No ship-it flows found.</p>
      ) : (
        <div className="space-y-6">
          {data.groups.map((group) => (
            <StageSection key={group.stage} group={group} repository={repository} />
          ))}
        </div>
      )}
    </>
  );
}

const StageSection = memo(function StageSection({ group, repository }: { group: StageGroup; repository: string }) {
  return (
    <section>
      <h2 className="mb-2 font-medium">{groupHeading(group)}</h2>
      <div className="grid gap-3 sm:grid-cols-2">
        {group.flows.map((flow) => (
          <FlowLink key={flow.slug} flow={flow} repository={repository} />
        ))}
      </div>
    </section>
  );
});

function FlowLink({ flow, repository }: { flow: FlowCard; repository: string }) {
  return (
    <Card className="p-4">
      <Link to={`/repos/${repository}/flows/${flow.slug}`} className="font-medium underline">
        {flow.slug}
      </Link>
      {flow.badges.length > 0 && (
        <p className="mt-2 flex flex-wrap gap-2">
          {flow.badges.map((badge) => (
            <Badge key={badge.text}>{badge.text}</Badge>
          ))}
        </p>
      )}
      {flow.readError && (
        <Banner variant="warning" className="mt-2">
          {flow.readError}
        </Banner>
      )}
    </Card>
  );
}
