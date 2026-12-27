import * as api from "./api.js";
import { isMuted, playCue, setMuted } from "./audio.js";
import { avatarBadge, clear, el } from "./dom.js";
import { iconBrandMark, iconVolumeOff, iconVolumeOn } from "./icons.js";
import { Router } from "./router.js";
import { applyRouteMeta } from "./meta.js";
import { getState, setState } from "./store.js";
import { renderHub } from "./components/hub.js";
import { renderLeaderboard } from "./components/leaderboard.js";
import { renderLobby } from "./components/lobby.js";
import { renderLogin } from "./components/login.js";
import { renderStats } from "./components/stats.js";
import { showToast } from "./components/toast.js";

const appRoot = document.getElementById("app");
let activeCleanup = null;
let router = null;
let routeSeq = 0;
let pendingReturnPath = null;

function runCleanup() {
  if (typeof activeCleanup === "function") {
    try {
      activeCleanup();
    } catch {
      // Ignore view teardown errors.
    }
    activeCleanup = null;
  }
}

function updateMuteButton(btn, muted) {
  clear(btn);
  btn.appendChild(muted ? iconVolumeOff(18) : iconVolumeOn(18));
  btn.classList.toggle("topbar__icon-btn--muted", Boolean(muted));
  btn.setAttribute("aria-label", muted ? "Unmute sound effects" : "Mute sound effects");
  btn.setAttribute("title", muted ? "Unmute sound" : "Mute sound");
  btn.setAttribute("aria-pressed", muted ? "true" : "false");
}

function buildTopbar(activeName) {
  const { user, games, muted } = getState();
  const firstSlug = games[0]?.meta?.slug || "higherlower";

  const muteBtn = el("button", {
    class: "topbar__icon-btn",
    type: "button",
    onClick: () => {
      const next = setMuted(!isMuted());
      setState({ muted: next });
      updateMuteButton(muteBtn, next);
      if (!next) playCue("click");
    },
  });
  updateMuteButton(muteBtn, muted);

  const logoutBtn = el("button", {
    class: "nav-pill nav-pill--signout",
    type: "button",
    onClick: async () => {
      try {
        await api.logout();
      } catch {
        // Proceed to login even if session was already cleared.
      }
      setState({ user: null, room: null, gameState: null });
      router.navigate("/login", { replace: true });
    },
  }, "Sign out");

  return el("header", { class: "topbar" },
    el("button", {
      class: "topbar__brand",
      type: "button",
      onClick: () => router.navigate("/"),
    },
      el("span", { class: "topbar__logo-wrap", "aria-hidden": "true" }, iconBrandMark(34)),
      el("span", { class: "topbar__wordmark" }, "spiel"),
    ),
    el("nav", { class: "topbar__nav", "aria-label": "Main navigation" },
      el("div", { class: "topbar__group" },
        el("button", {
          class: `nav-pill${activeName === "hub" ? " nav-pill--active" : ""}`,
          type: "button",
          "aria-current": activeName === "hub" ? "page" : undefined,
          onClick: () => router.navigate("/"),
        }, "Games"),
        el("button", {
          class: `nav-pill${activeName === "stats" ? " nav-pill--active" : ""}`,
          type: "button",
          "aria-current": activeName === "stats" ? "page" : undefined,
          onClick: () => router.navigate("/stats"),
        }, "Stats"),
        el("button", {
          class: `nav-pill${activeName === "leaderboard" ? " nav-pill--active" : ""}`,
          type: "button",
          "aria-current": activeName === "leaderboard" ? "page" : undefined,
          onClick: () => router.navigate(`/leaderboard/${encodeURIComponent(firstSlug)}`),
        }, "Leaderboard"),
      ),
      el("span", { class: "topbar__divider", "aria-hidden": "true" }),
      el("div", { class: "topbar__actions" },
        muteBtn,
        user
          ? el("span", { class: "topbar__user" },
              avatarBadge(user.display_name || user.username, user.avatar_color, "avatar--sm"),
              el("span", { class: "topbar__username" }, user.display_name || user.username),
            )
          : null,
        logoutBtn,
      ),
    ),
  );
}

async function ensureGamesLoaded() {
  if (getState().games.length > 0) return getState().games;
  try {
    const data = await api.listGames();
    const games = Array.isArray(data?.games) ? data.games : [];
    setState({ games });
    return games;
  } catch (err) {
    showToast(err.message || "Failed to load games", "error");
    return [];
  }
}

async function renderRoute(route) {
  const mySeq = ++routeSeq;
  runCleanup();
  const { user } = getState();

  if (!user && route.name !== "login") {
    const currentPath = window.location.pathname + window.location.search;
    if (currentPath && currentPath !== "/login") {
      pendingReturnPath = currentPath;
    }
    router.navigate("/login", { replace: true });
    return;
  }
  if (user && route.name === "login") {
    const dest = pendingReturnPath || "/";
    pendingReturnPath = null;
    router.navigate(dest, { replace: true });
    return;
  }

  clear(appRoot);

  if (route.name === "login") {
    document.documentElement.removeAttribute("data-game");
    applyRouteMeta(route, getState().games);
    activeCleanup = renderLogin(appRoot, {
      onSuccess: async (loggedInUser) => {
        setState({ user: loggedInUser });
        await ensureGamesLoaded();
        if (mySeq !== routeSeq) return;
        const dest = pendingReturnPath || "/";
        pendingReturnPath = null;
        router.navigate(dest, { replace: true });
      },
    });
    return;
  }

  await ensureGamesLoaded();
  if (mySeq !== routeSeq) return;

  const wide = route.name === "room" || route.name === "solo";
  const mainEl = el("main", { class: wide ? "app-main app-main--wide" : "app-main" });
  appRoot.appendChild(buildTopbar(route.name));
  appRoot.appendChild(mainEl);

  const ctx = {
    router,
    user: getState().user,
    games: getState().games,
    notify: showToast,
    audioCue: playCue,
  };

  if (route.name === "login" || route.name === "hub" || route.name === "stats") {
    document.documentElement.removeAttribute("data-game");
  }

  applyRouteMeta(route, getState().games);

  if (route.name === "hub") {
    activeCleanup = renderHub(mainEl, ctx);
  } else if (route.name === "stats") {
    activeCleanup = renderStats(mainEl, ctx);
  } else if (route.name === "leaderboard") {
    activeCleanup = renderLeaderboard(mainEl, {
      ...ctx,
      slug: route.params.slug,
    });
  } else if (route.name === "room") {
    activeCleanup = renderLobby(mainEl, {
      ...ctx,
      roomCode: (route.params.code || "").toUpperCase(),
    });
  } else if (route.name === "solo") {
    activeCleanup = renderLobby(mainEl, {
      ...ctx,
      sessionId: route.params.sessionId || "",
    });
  } else {
    activeCleanup = renderHub(mainEl, ctx);
  }
}

async function bootstrap() {
  api.setUnauthorizedHandler(() => {
    setState({ user: null, room: null, gameState: null });
    if (router) {
      const currentPath = window.location.pathname + window.location.search;
      if (currentPath && currentPath !== "/login") {
        pendingReturnPath = currentPath;
      }
      router.navigate("/login", { replace: true });
    }
  });

  clear(appRoot);
  appRoot.appendChild(el("div", { class: "loading-state" }, "Loading spiel..."));

  try {
    const res = await api.me();
    if (res?.user) {
      setState({ user: res.user });
      await ensureGamesLoaded();
    }
  } catch {
    setState({ user: null });
  }

  router = new Router((route) => {
    renderRoute(route);
  });
  router.start();
}

bootstrap();
