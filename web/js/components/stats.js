import * as api from "../api.js";
import { clear, el } from "../dom.js";

function formatDate(iso) {
  if (!iso) return "";
  try {
    return new Date(iso).toLocaleString();
  } catch {
    return String(iso);
  }
}

export function renderStats(containerEl, { router, games = [] }) {
  clear(containerEl);
  let active = true;

  const header = el("section", { class: "section-header" },
    el("h1", { class: "section-header__title" }, "Your stats"),
    el("button", {
      class: "btn btn--sm",
      type: "button",
      onClick: () => router.navigate("/"),
    }, "Back to games"),
  );

  const content = el("div", { class: "loading-state" }, "Loading stats...");
  containerEl.appendChild(header);
  containerEl.appendChild(content);

  const nameBySlug = new Map(games.map((g) => [g.meta?.slug, g.meta?.name]));

  api.getMyStats(25)
    .then((data) => {
      if (!active) return;
      clear(content);

      const gameStats = Array.isArray(data?.games) ? data.games : [];
      const recent = Array.isArray(data?.recent_matches) ? data.recent_matches : [];

      const statsGrid = el("section", { class: "stats-grid" });
      if (gameStats.length === 0) {
        statsGrid.appendChild(el("div", { class: "card empty-state" }, "Play a match to start tracking stats."));
      } else {
        for (const row of gameStats) {
          const title = nameBySlug.get(row.game_slug) || row.game_slug;
          statsGrid.appendChild(
            el("article", { class: "card stat-card", dataset: { game: row.game_slug } },
              el("h2", { class: "stat-card__title" }, title),
              el("dl", { class: "stat-metrics" },
                el("div", null,
                  el("dt", { class: "stat-metric__label" }, "Played"),
                  el("dd", { class: "stat-metric__value tabular-nums" }, String(row.games_played ?? 0)),
                ),
                el("div", null,
                  el("dt", { class: "stat-metric__label" }, "Wins"),
                  el("dd", { class: "stat-metric__value tabular-nums" }, String(row.wins ?? 0)),
                ),
                el("div", null,
                  el("dt", { class: "stat-metric__label" }, "Best Score"),
                  el("dd", { class: "stat-metric__value tabular-nums" }, String(row.best_score ?? 0)),
                ),
                el("div", null,
                  el("dt", { class: "stat-metric__label" }, "Win Streak"),
                  el("dd", { class: "stat-metric__value tabular-nums" }, `${row.current_streak ?? 0} (best ${row.best_streak ?? 0})`),
                ),
                el("div", null,
                  el("dt", { class: "stat-metric__label" }, "Daily Streak"),
                  el("dd", { class: "stat-metric__value tabular-nums" }, `${row.daily_streak ?? 0} (best ${row.best_daily_streak ?? 0})`),
                ),
              ),
              row.daily_status
                ? el("span", { class: `badge ${row.daily_status === "finished" ? "badge--success" : "badge--accent"}` }, `Today: ${row.daily_status}`)
                : null,
            ),
          );
        }
      }

      const recentCard = el("section", { class: "card" },
        el("h2", { class: "lobby-panel__title" }, "Recent matches"),
        recent.length === 0
          ? el("p", { class: "muted" }, "No finished matches yet.")
          : el("div", { class: "table-wrap" },
              el("table", { class: "data-table" },
                el("thead", null,
                  el("tr", null,
                    el("th", null, "Game"),
                    el("th", null, "Mode"),
                    el("th", null, "Rank"),
                    el("th", null, "Score"),
                    el("th", null, "Result"),
                    el("th", null, "Finished"),
                  ),
                ),
                el("tbody", null,
                  recent.map((m) =>
                    el("tr", null,
                      el("td", null, nameBySlug.get(m.game_slug) || m.game_slug),
                      el("td", null, m.mode || ""),
                      el("td", { class: "tabular-nums" }, String(m.rank ?? 0)),
                      el("td", { class: "tabular-nums" }, String(m.score ?? 0)),
                      el("td", null,
                        el("span", { class: `badge ${m.won ? "badge--success" : ""}` }, m.won ? "Win" : "Played"),
                      ),
                      el("td", { class: "muted" }, formatDate(m.finished_at)),
                    ),
                  ),
                ),
              ),
            ),
      );

      content.className = "stats-layout";
      content.appendChild(statsGrid);
      content.appendChild(recentCard);
    })
    .catch((err) => {
      if (!active) return;
      clear(content);
      content.className = "error-banner";
      content.textContent = err?.message || "Failed to load stats.";
    });

  return () => {
    active = false;
    clear(containerEl);
  };
}
