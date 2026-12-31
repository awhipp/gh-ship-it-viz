import { useCallback } from "react";
import { useSearchParams } from "react-router";
import { STAGE_ORDER, type PipelineStage } from "../copy";

const validStages: ReadonlySet<string> = new Set(STAGE_ORDER);

function normalizeStage(raw: string | null): PipelineStage | "" {
  if (!raw || !validStages.has(raw)) {
    return "";
  }
  return raw as PipelineStage;
}

function parseHideMerged(raw: string | null): boolean {
  if (raw === null) {
    return true;
  }
  const lowered = raw.toLowerCase();
  return lowered !== "0" && lowered !== "false";
}

export interface FlowFilters {
  q: string;
  stage: PipelineStage | "";
  repo: string;
  hideMerged: boolean;
  showMerged: boolean;
  hasFilters: boolean;
  setQuery: (next: string) => void;
  setStage: (next: string) => void;
  toggleStage: (next: string) => void;
  setRepo: (next: string) => void;
  setHideMerged: (next: boolean) => void;
}

export function useFlowFilters({ includeRepo }: { includeRepo: boolean }): FlowFilters {
  const [searchParams, setSearchParams] = useSearchParams();

  const q = searchParams.get("q") ?? "";
  const stage = normalizeStage(searchParams.get("stage"));
  const repo = includeRepo ? (searchParams.get("repo") ?? "") : "";
  const hideMerged = parseHideMerged(searchParams.get("hideMerged"));
  const showMerged = !hideMerged || stage === "Merged/Closed";
  const hasFilters = q.length > 0 || stage !== "" || repo !== "";

  const updateParams = useCallback(
    (mutate: (next: URLSearchParams) => boolean) => {
      setSearchParams((prev) => {
        const next = new URLSearchParams(prev);
        return mutate(next) ? next : prev;
      });
    },
    [setSearchParams],
  );

  const setQuery = useCallback(
    (value: string) => {
      updateParams((next) => {
        if (value === "") {
          if (!next.has("q")) return false;
          next.delete("q");
          return true;
        }
        if (next.get("q") === value) return false;
        next.set("q", value);
        return true;
      });
    },
    [updateParams],
  );

  const setStage = useCallback(
    (value: string) => {
      const normalized = normalizeStage(value);
      updateParams((next) => {
        if (normalized === "") {
          if (!next.has("stage")) return false;
          next.delete("stage");
          return true;
        }
        if (next.get("stage") === normalized) return false;
        next.set("stage", normalized);
        return true;
      });
    },
    [updateParams],
  );

  const toggleStage = useCallback(
    (value: string) => {
      const normalized = normalizeStage(value);
      updateParams((next) => {
        if (normalized === "") {
          if (!next.has("stage")) return false;
          next.delete("stage");
          return true;
        }
        if (next.get("stage") === normalized) {
          next.delete("stage");
          return true;
        }
        next.set("stage", normalized);
        return true;
      });
    },
    [updateParams],
  );

  const setRepo = useCallback(
    (value: string) => {
      if (!includeRepo) return;
      updateParams((next) => {
        if (value === "") {
          if (!next.has("repo")) return false;
          next.delete("repo");
          return true;
        }
        if (next.get("repo") === value) return false;
        next.set("repo", value);
        return true;
      });
    },
    [includeRepo, updateParams],
  );

  const setHideMerged = useCallback(
    (value: boolean) => {
      updateParams((next) => {
        if (value) {
          if (!next.has("hideMerged")) return false;
          next.delete("hideMerged");
          return true;
        }
        if (next.get("hideMerged") === "0") return false;
        next.set("hideMerged", "0");
        return true;
      });
    },
    [updateParams],
  );

  return {
    q,
    stage,
    repo,
    hideMerged,
    showMerged,
    hasFilters,
    setQuery,
    setStage,
    toggleStage,
    setRepo,
    setHideMerged,
  };
}
