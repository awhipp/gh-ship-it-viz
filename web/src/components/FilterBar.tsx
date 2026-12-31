import { useEffect, useId, useRef } from "react";
import { FILTER_BAR, STAGE_ORDER } from "../copy";
import { Tooltip, TooltipContent, TooltipTrigger } from "./ui/tooltip";

const focusRing =
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background";

const controlClass =
  `rounded-md border border-border bg-background px-2.5 py-1.5 text-sm text-foreground ${focusRing}`;

export interface FilterBarProps {
  q: string;
  stage: string;
  repo?: string;
  hideMerged: boolean;
  repositories?: string[];
  stages?: readonly string[];
  onQueryChange: (q: string) => void;
  onStageChange: (stage: string) => void;
  onRepoChange?: (repo: string) => void;
  onHideMergedChange: (hideMerged: boolean) => void;
}

export function FilterBar({
  q,
  stage,
  repo = "",
  hideMerged,
  repositories,
  stages = STAGE_ORDER,
  onQueryChange,
  onStageChange,
  onRepoChange,
  onHideMergedChange,
}: FilterBarProps) {
  const searchRef = useRef<HTMLInputElement>(null);
  const searchId = useId();
  const stageId = useId();
  const repoId = useId();
  const hideMergedId = useId();

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key !== "/" || event.ctrlKey || event.metaKey || event.altKey) {
        return;
      }
      if (event.target instanceof HTMLElement) {
        if (
          event.target instanceof HTMLInputElement ||
          event.target instanceof HTMLTextAreaElement ||
          event.target instanceof HTMLSelectElement ||
          event.target.isContentEditable
        ) {
          return;
        }
      }
      event.preventDefault();
      searchRef.current?.focus();
    }

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, []);

  const repoOptions =
    repositories !== undefined && repo !== "" && !repositories.includes(repo)
      ? [repo, ...repositories]
      : repositories;

  return (
    <div
      role="search"
      aria-label={FILTER_BAR.label}
      className="flex flex-wrap items-end gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex min-w-[14rem] flex-1 flex-col gap-1">
        <label htmlFor={searchId} className="text-xs font-medium text-muted-foreground">
          {FILTER_BAR.searchLabel}
        </label>
        <Tooltip>
          <TooltipTrigger asChild>
            <input
              ref={searchRef}
              id={searchId}
              type="search"
              value={q}
              onChange={(event) => onQueryChange(event.target.value)}
              placeholder={FILTER_BAR.searchPlaceholder}
              className={`w-full placeholder:text-muted-foreground ${controlClass}`}
            />
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">{FILTER_BAR.searchTooltip}</TooltipContent>
        </Tooltip>
      </div>

      <div className="flex flex-col gap-1">
        <label htmlFor={stageId} className="text-xs font-medium text-muted-foreground">
          {FILTER_BAR.stageLabel}
        </label>
        <Tooltip>
          <TooltipTrigger asChild>
            <select
              id={stageId}
              value={stage}
              onChange={(event) => onStageChange(event.target.value)}
              className={controlClass}
            >
              <option value="">{FILTER_BAR.stageAllOption}</option>
              {stages.map((entry) => (
                <option key={entry} value={entry}>
                  {entry}
                </option>
              ))}
            </select>
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">{FILTER_BAR.stageTooltip}</TooltipContent>
        </Tooltip>
      </div>

      {repoOptions !== undefined && (
        <div className="flex flex-col gap-1">
          <label htmlFor={repoId} className="text-xs font-medium text-muted-foreground">
            {FILTER_BAR.repoLabel}
          </label>
          <Tooltip>
            <TooltipTrigger asChild>
              <select
                id={repoId}
                value={repo}
                onChange={(event) => onRepoChange?.(event.target.value)}
                className={controlClass}
              >
                <option value="">{FILTER_BAR.repoAllOption}</option>
                {repoOptions.map((entry) => (
                  <option key={entry} value={entry}>
                    {entry}
                  </option>
                ))}
              </select>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">{FILTER_BAR.repoTooltip}</TooltipContent>
          </Tooltip>
        </div>
      )}

      <div className="flex items-center pb-1.5">
        <Tooltip>
          <TooltipTrigger asChild>
            <input
              id={hideMergedId}
              type="checkbox"
              checked={hideMerged}
              onChange={(event) => onHideMergedChange(event.target.checked)}
              className={`h-4 w-4 rounded border-border accent-primary ${focusRing}`}
            />
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">{FILTER_BAR.hideMergedTooltip}</TooltipContent>
        </Tooltip>
        <label
          htmlFor={hideMergedId}
          className="cursor-pointer select-none pl-2 text-sm font-medium text-foreground"
        >
          {FILTER_BAR.hideMergedLabel}
        </label>
      </div>
    </div>
  );
}
