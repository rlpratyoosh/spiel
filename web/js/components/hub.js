import * as api from "../api.js";
import { createGameArtwork } from "../artwork.js";
import { clear, el, setText } from "../dom.js";
import { iconChevronRight, iconKeypad, iconUserPlus, iconUsers } from "../icons.js";

const PLACEHOLDER_CHARS = ["A", "B", "C", "D"];

function buildCodeEntry() {
  const slots = PLACEHOLDER_CHARS.map((ch) =>
    el("span", { class: "code-entry__slot", "aria-hidden": "true" }, ch),
  );

  const codeInput = el("input", {
    class: "code-entry__input",
    type: "text",
    name: "roomCode",
    maxlength: "4",
    autocomplete: "off",
    autocapitalize: "characters",
    spellcheck: "false",
    inputmode: "text",
    "aria-label": "Room code",
    placeholder: "ABCD",
  });

  const wrapper = el("div", { class: "code-entry" }, ...slots, codeInput);

  let prevCode = "";
  const sync = () => {
    const cleaned = codeInput.value
      .toUpperCase()
      .replace(/[^A-Z0-9]/g, "")
      .slice(0, 4);
    if (codeInput.value !== cleaned) {
      codeInput.value = cleaned;
    }
    const activeIdx = Math.min(cleaned.length, 3);
    for (let i = 0; i < 4; i += 1) {
      const char = cleaned[i];
      const prevChar = prevCode[i];
      slots[i].textContent = char || PLACEHOLDER_CHARS[i];
      slots[i].classList.toggle("code-entry__slot--filled", Boolean(char));
      slots[i].classList.toggle("code-entry__slot--active", i === activeIdx);
      if (char && char !== prevChar) {
        slots[i].classList.remove("code-entry__slot--pop");
        void slots[i].offsetWidth;
        slots[i].classList.add("code-entry__slot--pop");
      }
    }
    prevCode = cleaned;
  };

  codeInput.addEventListener("input", sync);
  codeInput.addEventListener("focus", () => {
    wrapper.classList.add("code-entry--focused");
    sync();
  });
  codeInput.addEventListener("blur", () => {
    wrapper.classList.remove("code-entry--focused");
    sync();
  });
  wrapper.addEventListener("click", () => {
    codeInput.focus();
  });

  sync();
  return { wrapper, codeInput };
}

export function renderHub(containerEl, { router, user, games = [], notify, audioCue }) {
  clear(containerEl);

  const displayName = (user?.display_name || user?.username || "player").toUpperCase();

  const createLabel = el("span", null, "Create room");
  const createBtn = el("button", {
    class: "btn btn--shimmer btn--block hub-create-btn",
    type: "button",
    onClick: async () => {
      if (audioCue) audioCue("click");
      createBtn.disabled = true;
      setText(createLabel, "Creating...");
      try {
        const res = await api.createRoom();
        if (res?.code) {
          router.navigate(`/room/${encodeURIComponent(res.code)}`);
        }
      } catch (err) {
        if (notify) notify(err?.message || "Failed to create room", "error");
      } finally {
        createBtn.disabled = false;
        setText(createLabel, "Create room");
      }
    },
  }, iconUserPlus(18), createLabel);

  const { wrapper: codeEntryEl, codeInput } = buildCodeEntry();

  const joinBtn = el("button", {
    class: "btn btn--shimmer hub-join-btn",
    type: "submit",
  }, "Join");

  const joinForm = el("form", {
    class: "hub-join-form",
    onSubmit: async (event) => {
      event.preventDefault();
      const code = codeInput.value.trim().toUpperCase();
      if (!code) {
        codeInput.focus();
        return;
      }
      if (audioCue) audioCue("click");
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
  }, codeEntryEl, joinBtn);

  const hero = el("section", { class: "hub-hero" },
    el("h1", { class: "hub-hero__title" },
      "Ready to play, ",
      el("span", { class: "hub-hero__name" }, `${displayName}?`),
    ),
    el("p", { class: "hub-hero__subtitle" }, "Host a private room with friends or launch a solo or daily run."),
  );

  const actions = el("section", { class: "hub-actions", "aria-label": "Multiplayer room actions" },
    el("div", { class: "cyber-panel cyber-panel--cyan" },
      el("div", { class: "cyber-panel__head" },
        iconUsers(20, "ui-icon cyber-panel__icon"),
        el("h2", { class: "cyber-panel__title" }, "Multiplayer room"),
      ),
      el("p", { class: "cyber-panel__desc" }, "Spin up a 4-character room code and play any game together."),
      createBtn,
    ),
    el("div", { class: "cyber-panel cyber-panel--indigo" },
      el("div", { class: "cyber-panel__head" },
        iconKeypad(19, "ui-icon cyber-panel__icon"),
        el("h2", { class: "cyber-panel__title" }, "Join with code"),
      ),
      el("p", { class: "cyber-panel__desc" }, "Enter a friend's room code to hop straight into the lobby."),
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
            class: "btn btn--shimmer game-btn-solo",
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
            class: "btn game-btn-daily",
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
        class: "game-btn-lb",
        type: "button",
        onClick: () => router.navigate(`/leaderboard/${encodeURIComponent(slug)}`),
      }, "Leaderboard", iconChevronRight(14));

      gamesGrid.appendChild(
        el("article", {
          class: "game-card",
          dataset: { game: slug },
        },
          el("div", { class: "game-art", "aria-hidden": "true" }, createGameArtwork(slug)),
          el("div", { class: "game-card__body" },
            el("div", { class: "game-card__header" },
              el("h3", { class: "game-card__title" }, meta.name || slug),
              el("span", { class: "game-card__players tabular-nums" }, `${meta.min_players || 1}-${meta.max_players || 16}p`),
            ),
            el("p", { class: "game-card__tagline" }, meta.tagline || ""),
            el("div", { class: "game-card__actions" }, soloBtn, dailyBtn),
            lbBtn,
          ),
        ),
      );
    }
  }

  containerEl.appendChild(hero);
  containerEl.appendChild(actions);
  containerEl.appendChild(gamesGrid);

  return () => clear(containerEl);
}
