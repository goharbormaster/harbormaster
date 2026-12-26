/**
 * SPA navigation helpers for the query-string router (`?view=<id>` plus
 * per-view params). Every caller goes through these instead of poking
 * `history` directly, so view state is always reset consistently.
 */

/** Push a URL and notify the router (App listens for popstate). */
export function goTo(url: string): void {
  window.history.pushState(null, "", url);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

/** Switch to a top-level view, with optional per-view parameters. */
export function navigate(view: string, params?: Record<string, string>): void {
  const url = new URL(window.location.href);
  url.pathname = "/";
  url.search = "";
  url.searchParams.set("view", view);
  for (const [key, value] of Object.entries(params ?? {})) {
    url.searchParams.set(key, value);
  }
  goTo(url.toString());
}

/** Open a cluster's page (optionally on a namespace of the resources tab). */
export function openCluster(ref: string, namespace?: string): void {
  const params = new URLSearchParams({ name: ref });
  if (namespace) params.set("namespace", namespace);
  goTo(`/cluster?${params.toString()}`);
}

/** Open the Domains view, optionally on one domain's detail. */
export function openDomain(domain?: string): void {
  navigate("domains", domain ? { domain } : undefined);
}
