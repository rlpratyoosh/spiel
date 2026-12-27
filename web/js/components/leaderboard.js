import * as api from "../api.js";
import { avatarBadge, clear, el } from "../dom.js";

export function renderLeaderboard(containerEl, { router, user, games = [], slug }) {
  clear(containerEl);
  let active = true;

  const activeSlug = slug || games[0]?.meta?.slug || "wordle";
  document.documentElement.setAttribute("data-game", activeSlug);

  const panelId = `leaderboard-panel-${activeSlug}`;
  const tabEls = games.map((g, idx) => {
    const s = g.meta?.slug || "";
    const isSelected = s === activeSlug;
    return el("button", {
      class: `btn btn--sm${isSelected ? " btn--active" : ""}`,
      type: "button",
      role: "tab",
      id: `leaderboard-tab-${s}`,
      "aria-selected": isSelected ? "true" : "false",
      "aria-controls": panelId,
      tabindex: isSelected ? "0" : "-1",
      onClick: () => router.navigate(`/leaderboard/${encodeURIComponent(s)}`),
      onKeydown: (evt) => {
        if (evt.key === "ArrowRight" || evt.key === "ArrowLeft") {
          evt.preventDefault();
          const dir = evt.key === "ArrowRight" ? 1 : -1;
          const next = (idx + dir + games.length) % games.length;
          const nextSlug = games[next]?.meta?.slug;
          if (nextSlug) {
            router.navigate(`/leaderboard/${encodeURIComponent(nextSlug)}`);
          }
        }
      },
    }, g.meta?.name || s);
  });

  const tabs = el("div", { class: "tab-strip", role: "tablist", "aria-label": "Game leaderboards" }, tabEls);

  const header = el("section", { class: "section-header" },
    el("h1", { class: "section-header__title" }, "Leaderboard"),
    tabs,
  );

  const panel = el("section", {
    class: "card",
    id: panelId,
    role: "tabpanel",
    "aria-labelledby": `leaderboard-tab-${activeSlug}`,
  },
    el("div", { class: "loading-state" }, "Loading leaderboard..."),
  );

  containerEl.appendChild(header);
  containerEl.appendChild(panel);

  api.getLeaderboard(activeSlug)
    .then((data) => {
      if (!active) return;
      clear(panel);

      const entries = Array.isArray(data?.entries) ? data.entries : [];
      if (entries.length === 0) {
        panel.appendChild(el("div", { class: "empty-state" }, "No scores recorded for this game yet."));
        return;
      }

      panel.appendChild(
        el("div", { class: "table-wrap" },
          el("table", { class: "data-table" },
            el("thead", null,
              el("tr", null,
                el("th", null, "Rank"),
                el("th", null, "Player"),
                el("th", null, "Best Score"),
                el("th", null, "Wins"),
                el("th", null, "Best Streak"),
                el("th", null, "Played"),
              ),
            ),
            el("tbody", null,
              entries.map((e) => {
                const isSelf = user && e.user_id === user.id;
                return el("tr", { class: isSelf ? "data-table__row--self" : "" },
                  el("td", { class: "tabular-nums" }, String(e.rank ?? 0)),
                  el("td", null,
                    el("span", { class: "data-table__player" },
                      avatarBadge(e.display_name || e.username, e.avatar_color, "avatar--sm"),
                      el("span", null, e.display_name || e.username),
                    ),
                  ),
                  el("td", { class: "tabular-nums" }, String(e.best_score ?? 0)),
                  el("td", { class: "tabular-nums" }, String(e.wins ?? 0)),
                  el("td", { class: "tabular-nums" }, String(e.best_streak ?? 0)),
                  el("td", { class: "tabular-nums" }, String(e.games_played ?? 0)),
                );
              }),
            ),
          ),
        ),
      );
    })
    .catch((err) => {
      if (!active) return;
      clear(panel);
      panel.appendChild(el("div", { class: "error-banner" }, err?.message || "Failed to load leaderboard."));
    });

  return () => {
    active = false;
    if (document.documentElement.getAttribute("data-game") === activeSlug) {
      document.documentElement.removeAttribute("data-game");
    }
    clear(containerEl);
  };
}
