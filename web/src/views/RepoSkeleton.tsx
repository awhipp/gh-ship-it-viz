export function RepoSkeleton() {
  return (
    <div role="status" aria-label="Loading repository" aria-busy="true" className="space-y-4">
      <div className="flex flex-wrap items-end gap-3 rounded-lg border border-border bg-card p-3">
        <div className="h-9 min-w-[14rem] flex-1 animate-pulse rounded-md bg-muted" />
        <div className="h-9 w-36 animate-pulse rounded-md bg-muted" />
        <div className="h-6 w-36 animate-pulse rounded-md bg-muted" />
      </div>
      <div className="flex flex-col gap-3 lg:flex-row lg:items-start lg:overflow-x-auto">
        {Array.from({ length: 4 }, (_, i) => (
          <div
            key={i}
            className="space-y-3 rounded-lg border border-border bg-card p-3 lg:min-w-[15rem] lg:flex-1"
          >
            <div className="flex items-center justify-between gap-2">
              <div className="h-4 w-24 animate-pulse rounded bg-muted" />
              <div className="h-5 w-7 animate-pulse rounded-full bg-muted" />
            </div>
            <div className="h-24 animate-pulse rounded-lg bg-muted" />
            {i < 2 && <div className="h-20 animate-pulse rounded-lg bg-muted" />}
          </div>
        ))}
      </div>
    </div>
  );
}
