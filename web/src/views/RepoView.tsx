import { memo } from "react";
import { Link, useParams } from "react-router";
import { isNotFound } from "../api/client";
import { useRepo } from "../api/repo";
import type { FlowCard, StageGroup } from "../api/types";
import { Banner } from "../components/Banner";
import { Badge } from "../components/ui/badge";
import { Card } from "../components/ui/card";
import { EnvelopeNotices } from "./EnvelopeNotices";
import { NotFoundView } from "./NotFoundView";
import { ProgressSteps, shouldShowProgress } from "./ProgressSteps";
import { RepoSkeleton } from "./RepoSkeleton";
import { groupHeading } from "./format";

export function RepoView() {
  const { owner = "", repo = "" } = useParams();
  const repository = `${owner}/${repo}`;
  const { data, error } = useRepo(owner, repo);

  if (error && isNotFound(error)) return <NotFoundView name={repository} />;

  const notice = error ? (
    <Banner variant="warning" role="alert" className="mb-4">
      Cannot reach the local server: {error.message}
    </Banner>
  ) : null;
  const notices = (
    <>
      {notice}
      {data && <EnvelopeNotices envelope={data} />}
    </>
  );

  const showProgress = shouldShowProgress(data);
  const progressBar = showProgress ? (
    <ProgressSteps progress={data?.progress ?? { phase: "idle", done: 0, total: 0 }} />
  ) : null;

  if (!data || data.state === "pending") {
    return (
      <>
        {notices}
        {progressBar}
        <RepoSkeleton />
      </>
    );
  }

  return (
    <>
      {notices}
      {progressBar}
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
  const loading = group.stage === "Loading";
  return (
    <section>
      <h2 className="mb-2 font-medium">{groupHeading(group)}</h2>
      <div className="grid gap-3 sm:grid-cols-2">
        {group.flows.map((flow) => (
          <FlowLink key={flow.slug} flow={flow} repository={repository} loading={loading} />
        ))}
      </div>
    </section>
  );
});

function FlowLink({ flow, repository, loading }: { flow: FlowCard; repository: string; loading: boolean }) {
  return (
    <Card className="p-4">
      <div className="flex flex-wrap items-center gap-2">
        <Link to={`/repos/${repository}/flows/${flow.slug}`} className="font-medium underline">
          {flow.slug}
        </Link>
        {!loading && flow.refreshing && (
          <Badge className="text-muted-foreground">refreshing</Badge>
        )}
      </div>
      {loading && (
        <p className="mt-2 text-sm text-muted-foreground">Loading flow details...</p>
      )}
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
