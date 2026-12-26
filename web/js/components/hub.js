import * as api from "../api.js";
import { clear, el, setText } from "../dom.js";

export function renderHub(containerEl, { router, user, games = [], notify, audioCue }) {
  clear(containerEl);

  const displayName = user?.display_name || user?.username || "player";

  const createBtn = el("button", {
    class: "btn btn--primary",
    type: "button",
    onClick: async () => {
      if (audioCue) audioCue("click");
      createBtn.disabled = true;
      setText(createBtn, "Creating...");
      try {
        const res = await api.createRoom();
        if (res?.code) {
          router.navigate(`/room/${encodeURIComponent(res.code)}`);
        }
      } catch (err) {
        if (notify) notify(err?.message || "Failed to create room", "error");
      } finally {
        createBtn.disabled = false;
        setText(createBtn, "Create room");
      }
    },
  }, "Create room");

  const codeInput = el("input", {
    class: "input input--code",
    type: "text",
    name: "roomCode",
    maxlength: "4",
    placeholder: "ABCD",
    "aria-label": "Room code",
  });

  const joinBtn = el("button", {
    class: "btn",
    type: "submit",
  }, "Join");

  const joinForm = el("form", {
    class: "hub-join-form",
    onSubmit: async (event) => {
      event.preventDefault();
      const code = codeInput.value.trim().toUpperCase();
      if (!code) return;
      joinBtn.disabled = true;
      try {
        await api.getRoomPreview(code);
        router.navigate(`/room/${encodeURIComponent(code)}`);
      } catch (err) {
        if (notify) notify(err?.message || "Room not found", "error");
      } finally {
        joinBtn.disabled = false;
      }
    },
  }, codeInput, joinBtn);

  const hero = el("section", { class: "hub-hero" },
    el("div", null,
      el("h1", { class: "hub-hero__title" }, `Ready to play, ${displayName}?`),
      el("p", { class: "hub-hero__subtitle" }, "Host a private room with friends or launch a solo or daily run."),
    ),
  );

  const actions = el("section", { class: "hub-actions" },
    el("div", { class: "card hub-action-card" },
      el("h2", { class: "hub-action-card__title" }, "Multiplayer room"),
      el("p", { class: "muted" }, "Spin up a 4-character room code and play any game together."),
      createBtn,
    ),
    el("div", { class: "card hub-action-card" },
      el("h2", { class: "hub-action-card__title" }, "Join with code"),
      el("p", { class: "muted" }, "Enter a friend's room code to hop straight into the lobby."),
      joinForm,
    ),
  );

  const gamesGrid = el("section", { class: "games-grid", "aria-label": "Available games" });

  if (!games.length) {
    gamesGrid.appendChild(el("div", { class: "card empty-state" }, "No games available."));
  } else {
    for (const item of games) {
      const meta = item.meta || {};
      const slug = meta.slug || "";

      const soloBtn = meta.supports_solo
        ? el("button", {
            class: "btn btn--primary btn--sm",
            type: "button",
            onClick: async () => {
              if (audioCue) audioCue("click");
              soloBtn.disabled = true;
              try {
                const res = await api.startSolo(slug, "solo", {});
                if (res?.session_id) {
                  router.navigate(`/solo/${encodeURIComponent(res.session_id)}`);
                }
              } catch (err) {
                if (notify) notify(err?.message || "Failed to start solo game", "error");
              } finally {
                soloBtn.disabled = false;
              }
            },
          }, "Play solo")
        : null;

      const dailyBtn = meta.supports_daily
        ? el("button", {
            class: "btn btn--sm",
            type: "button",
            onClick: async () => {
              if (audioCue) audioCue("click");
              dailyBtn.disabled = true;
              try {
                const res = await api.startSolo(slug, "daily", {});
                if (res?.session_id) {
                  router.navigate(`/solo/${encodeURIComponent(res.session_id)}`);
                }
              } catch (err) {
                if (notify) notify(err?.message || "Failed to start daily challenge", "error");
              } finally {
                dailyBtn.disabled = false;
              }
            },
          }, "Daily")
        : null;

      const lbBtn = el("button", {
        class: "btn btn--ghost btn--sm",
        type: "button",
        onClick: () => router.navigate(`/leaderboard/${encodeURIComponent(slug)}`),
      }, "Leaderboard");

      gamesGrid.appendChild(
        el("article", {
          class: "card game-card",
          dataset: { game: slug },
        },
          el("div", { class: "game-card__header" },
            el("h3", { class: "game-card__title" }, meta.name || slug),
            el("span", { class: "badge tabular-nums" }, `${meta.min_players || 1}-${meta.max_players || 16}p`),
          ),
          el("p", { class: "game-card__tagline" }, meta.tagline || ""),
          el("div", { class: "game-card__meta" },
            meta.supports_solo ? el("span", { class: "badge badge--accent" }, "Solo") : null,
            meta.supports_daily ? el("span", { class: "badge badge--success" }, "Daily") : null,
          ),
          el("div", { class: "game-card__actions" }, soloBtn, dailyBtn, lbBtn),
        ),
      );
    }
  }

  containerEl.appendChild(hero);
  containerEl.appendChild(actions);
  containerEl.appendChild(gamesGrid);

  return () => clear(containerEl);
}
