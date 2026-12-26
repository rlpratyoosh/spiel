import { avatarBadge, clear, el } from "../dom.js";

export function createScoreboard({ currentUserId } = {}) {
  let open = false;

  const listEl = el("ul", { class: "scoreboard-list" });
  const closeBtn = el("button", {
    class: "btn btn--ghost btn--sm scoreboard-close",
    type: "button",
    "aria-label": "Close scoreboard",
    onClick: () => setOpen(false),
  }, "Close");

  const panelEl = el("aside", {
    class: "scoreboard-panel",
    "aria-label": "Session scoreboard",
  },
    el("div", { class: "scoreboard-header" },
      el("h3", { class: "scoreboard-header__title" }, "Scoreboard"),
      closeBtn,
    ),
    listEl,
  );

  const toggleBtn = el("button", {
    class: "btn btn--sm scoreboard-toggle",
    type: "button",
    "aria-expanded": "false",
    onClick: () => setOpen(!open),
  }, "Scores");

  function setOpen(next) {
    open = Boolean(next);
    panelEl.classList.toggle("scoreboard-panel--open", open);
    toggleBtn.setAttribute("aria-expanded", open ? "true" : "false");
  }

  function update(players = [], sessionScores = {}) {
    clear(listEl);
    const rows = (players || []).map((p) => ({
      ...p,
      score: Number(sessionScores?.[p.user_id] ?? 0),
    }));
    rows.sort((a, b) => {
      if (b.score !== a.score) return b.score - a.score;
      return (a.join_seq || 0) - (b.join_seq || 0);
    });

    if (rows.length === 0) {
      listEl.appendChild(el("li", { class: "muted" }, "No players yet."));
      return;
    }

    rows.forEach((row, idx) => {
      const isSelf = currentUserId && row.user_id === currentUserId;
      const cls = isSelf ? "scoreboard-row scoreboard-row--self" : "scoreboard-row";
      listEl.appendChild(
        el("li", { class: cls },
          el("div", { class: "scoreboard-row__left" },
            el("span", { class: "scoreboard-row__rank tabular-nums" }, String(idx + 1)),
            avatarBadge(row.display_name || row.username, row.avatar_color, "avatar--sm"),
            el("span", { class: "scoreboard-row__name" }, row.display_name || row.username),
          ),
          el("span", { class: "scoreboard-row__score tabular-nums" }, String(row.score)),
        ),
      );
    });
  }

  return {
    panelEl,
    toggleBtn,
    update,
    setOpen,
  };
}
