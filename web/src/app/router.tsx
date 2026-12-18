import { createBrowserRouter, Outlet } from "react-router";
import { TopBar } from "../shell/TopBar";
import { OverviewView } from "../views/OverviewView";
import { RepoView } from "../views/RepoView";

function Shell() {
  return (
    <>
      <TopBar />
      <main className="mx-auto max-w-5xl p-4">
        <Outlet />
      </main>
    </>
  );
}

export const router = createBrowserRouter([
  {
    path: "/",
    element: <Shell />,
    children: [
      { index: true, element: <OverviewView /> },
      { path: "repos/:owner/:repo", element: <RepoView /> },
    ],
  },
]);
