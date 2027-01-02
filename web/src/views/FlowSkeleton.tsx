export function FlowSkeleton() {
  return (
    <div role="status" aria-label="Loading flow" aria-busy="true" className="space-y-6">
      <div className="space-y-4 rounded-lg border border-border bg-card p-4">
        <div className="flex flex-wrap items-baseline gap-3">
          <div className="h-7 w-40 animate-pulse rounded bg-muted" />
          <div className="h-4 w-28 animate-pulse rounded bg-muted" />
        </div>
        <div className="flex flex-wrap gap-x-3 gap-y-2">
          {Array.from({ length: 7 }, (_, i) => (
            <div key={i} className="h-6 w-20 animate-pulse rounded-full bg-muted" />
          ))}
        </div>
        <div className="h-4 w-72 max-w-full animate-pulse rounded bg-muted" />
        <div className="flex flex-wrap gap-x-3 gap-y-2">
          <div className="h-6 w-28 animate-pulse rounded-md bg-muted" />
          <div className="h-6 w-32 animate-pulse rounded-md bg-muted" />
          <div className="h-6 w-36 animate-pulse rounded-md bg-muted" />
        </div>
      </div>
      <div className="h-96 animate-pulse rounded-md bg-muted" />
      <div className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div className="h-5 w-16 animate-pulse rounded bg-muted" />
          <div className="h-5 w-24 animate-pulse rounded bg-muted" />
        </div>
        <div className="h-4 w-20 animate-pulse rounded bg-muted" />
        <div className="space-y-2">
          {Array.from({ length: 3 }, (_, i) => (
            <div key={i} className="h-14 animate-pulse rounded-md bg-muted" />
          ))}
        </div>
      </div>
    </div>
  );
}
