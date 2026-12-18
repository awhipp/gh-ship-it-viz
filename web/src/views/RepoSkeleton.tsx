export function RepoSkeleton() {
  return (
    <div role="status" aria-label="Loading repository" aria-busy="true" className="space-y-6">
      {Array.from({ length: 2 }, (_, i) => (
        <div key={i} className="space-y-3">
          <div className="h-5 w-32 animate-pulse rounded bg-muted" />
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="h-24 animate-pulse rounded-lg bg-muted" />
            <div className="h-24 animate-pulse rounded-lg bg-muted" />
          </div>
        </div>
      ))}
    </div>
  );
}
