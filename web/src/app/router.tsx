import { createBrowserRouter, Outlet, useParams } from "react-router";
import { SnapshotEventsProvider } from "../api/events";
import { TopBar } from "../shell/TopBar";
import { FlowView } from "../views/FlowView";
import { OverviewView } from "../views/OverviewView";
import { RepoView } from "../views/RepoView";

function Shell() {
  const { owner, repo, slug } = useParams();
  const activeQueryKey: readonly string[] =
    owner && repo && slug
      ? ["flow", owner, repo, slug]
      : owner && repo
        ? ["repo", owner, repo]
        : ["overview"];

  return (
    <SnapshotEventsProvider activeQueryKey={activeQueryKey}>
      <TopBar />
      <main className="mx-auto max-w-[90rem] p-4">
        <Outlet />
      </main>
    </SnapshotEventsProvider>
  );
}

export const router = createBrowserRouter([
  {
    path: "/",
    element: <Shell />,
    children: [
      { index: true, element: <OverviewView /> },
      { path: "repos/:owner/:repo", element: <RepoView /> },
      { path: "repos/:owner/:repo/flows/:slug", element: <FlowView /> },
    ],
  },
]);
