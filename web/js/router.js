const routes = [
  { name: "login", pattern: /^\/login\/?$/ },
  { name: "hub", pattern: /^\/$/ },
  { name: "room", pattern: /^\/room\/([A-Za-z0-9]+)\/?$/, param: "code" },
  { name: "solo", pattern: /^\/solo\/([A-Za-z0-9-]+)\/?$/, param: "sessionId" },
  { name: "stats", pattern: /^\/stats\/?$/ },
  { name: "leaderboard", pattern: /^\/leaderboard\/([a-z0-9_-]+)\/?$/, param: "slug" },
];

export function matchRoute(pathname) {
  const clean = pathname || "/";
  for (const route of routes) {
    const m = route.pattern.exec(clean);
    if (m) {
      const params = {};
      if (route.param && m[1]) {
        params[route.param] = decodeURIComponent(m[1]);
      }
      return { name: route.name, params, path: clean };
    }
  }
  return { name: "hub", params: {}, path: clean };
}

export class Router {
  constructor(onRoute) {
    this.onRoute = onRoute;
    this._handlePop = () => this.resolve();
  }

  start() {
    window.addEventListener("popstate", this._handlePop);
    this.resolve();
  }

  stop() {
    window.removeEventListener("popstate", this._handlePop);
  }

  navigate(path, { replace = false } = {}) {
    if (replace) {
      window.history.replaceState({}, "", path);
    } else if (window.location.pathname !== path) {
      window.history.pushState({}, "", path);
    }
    this.resolve();
  }

  resolve() {
    const match = matchRoute(window.location.pathname);
    this.onRoute(match);
  }
}
