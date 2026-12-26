import { avatarBadge, clear, el, setText } from "../dom.js";
import { mountGame } from "../game_host.js";
import { SpielSocket } from "../ws.js";
import { renderConfigForm } from "./config_form.js";
import { createScoreboard } from "./scoreboard.js";

export function renderLobby(containerEl, { router, user, games = [], roomCode, sessionId, notify, audioCue }) {
  clear(containerEl);

  const isSolo = Boolean(sessionId);
  const currentUserId = user?.id || "";

  let snapshot = null;
  let lastGameState = null;
  let lastMatchFinished = null;
  let mountedGame = null;
  let mountingSlug = null;
  let draftConfig = {};

  const scoreboard = createScoreboard({ currentUserId });

  const connDot = el("span", { class: "conn-status__dot", "aria-hidden": "true" });
  const connLabel = el("span", null, "Connecting");
  const connEl = el("span", { class: "conn-status" }, connDot, connLabel);

  const copyBtn = !isSolo && roomCode
    ? el("button", {
        class: "btn btn--ghost btn--sm",
        type: "button",
        onClick: async () => {
          try {
            await navigator.clipboard.writeText(window.location.href);
            if (notify) notify("Invite link copied", "success");
          } catch {
            if (notify) notify(`Room code: ${roomCode}`, "info");
          }
        },
      }, "Copy link")
    : null;

  const leaveBtn = el("button", {
    class: "btn btn--danger btn--sm",
    type: "button",
    onClick: () => {
      if (!isSolo) {
        socket.send("lobby.leave", {});
      }
      socket.close();
      router.navigate("/");
    },
  }, isSolo ? "Back to hub" : "Leave room");

  const headerEl = el("section", { class: "room-header" },
    el("div", { class: "room-header__info" },
      isSolo
        ? el("span", { class: "badge badge--accent" }, "Solo session")
        : el("span", { class: "room-code" }, roomCode),
      connEl,
    ),
    el("div", { class: "room-header__actions" },
      !isSolo ? scoreboard.toggleBtn : null,
      copyBtn,
      leaveBtn,
    ),
  );

  const bodyEl = el("div");
  containerEl.appendChild(headerEl);
  containerEl.appendChild(bodyEl);

  const socket = new SpielSocket(
    isSolo ? { solo: sessionId } : { room: roomCode },
    {
      onStatus(status) {
        connEl.className = `conn-status conn-status--${status}`;
        if (status === "connected") setText(connLabel, "Connected");
        else if (status === "reconnecting") setText(connLabel, "Reconnecting...");
        else if (status === "disconnected") setText(connLabel, "Disconnected");
        else setText(connLabel, "Connecting...");
      },
      onSnapshot(nextSnap) {
        snapshot = nextSnap;
        if (nextSnap.game_config && typeof nextSnap.game_config === "object") {
          draftConfig = { ...nextSnap.game_config };
        }
        if (nextSnap.game_state) {
          lastGameState = nextSnap.game_state;
        }
        if (nextSnap.status !== "finished") {
          lastMatchFinished = null;
        }
        scoreboard.update(nextSnap.players || [], nextSnap.session_scores || {});
        renderBody();
      },
      onGameState(viewState) {
        lastGameState = viewState;
        if (mountedGame) {
          mountedGame.update(viewState);
        }
      },
      onGameEvent(evt) {
        if (mountedGame) {
          mountedGame.event(evt);
        }
      },
      onMatchFinished(payload) {
        lastMatchFinished = payload;
        if (audioCue) audioCue("win");
        renderBody();
      },
      onError(errPayload) {
        if (notify) {
          notify(errPayload?.message || errPayload?.code || "Action rejected", "error");
        }
      },
      onForceClose(code) {
        if (notify) {
          notify(code === 4003 ? "You were removed from the room." : "Session ended.", "warning");
        }
        router.navigate(code === 4001 ? "/login" : "/", { replace: true });
      },
    },
  );

  function unmountActiveGame() {
    if (mountedGame) {
      try {
        mountedGame.unmount();
      } catch {
        // Ignore unmount errors.
      }
      mountedGame = null;
    }
    mountingSlug = null;
  }

  function findGameItem(slug) {
    return games.find((g) => g.meta?.slug === slug) || games[0] || null;
  }

  function renderLobbyView() {
    unmountActiveGame();
    clear(bodyEl);

    const players = snapshot.players || [];
    const me = players.find((p) => p.user_id === currentUserId);
    const isHost = Boolean(snapshot.host_id === currentUserId || me?.is_host);
    const selectedItem = findGameItem(snapshot.selected_game);
    const selectedSlug = selectedItem?.meta?.slug || snapshot.selected_game;

    const picker = el("div", { class: "game-picker" },
      games.map((item) => {
        const meta = item.meta || {};
        const selected = meta.slug === selectedSlug;
        return el("button", {
          class: `game-picker__item${selected ? " game-picker__item--selected" : ""}`,
          type: "button",
          dataset: { game: meta.slug },
          disabled: !isHost,
          onClick: () => {
            if (!isHost) return;
            if (audioCue) audioCue("click");
            socket.send("lobby.select_game", { game_slug: meta.slug, config: {} });
          },
        },
          el("span", { class: "game-picker__name" }, meta.name || meta.slug),
          el("span", { class: "game-picker__players tabular-nums" }, `${meta.min_players || 1}-${meta.max_players || 16} players`),
        );
      }),
    );

    const configForm = renderConfigForm({
      schema: selectedItem?.config_schema || [],
      values: draftConfig,
      disabled: !isHost,
      onChange: (nextCfg) => {
        draftConfig = nextCfg;
        if (isHost) {
          socket.send("lobby.select_game", { game_slug: selectedSlug, config: nextCfg });
        }
      },
    });

    const readyBtn = !isHost && me
      ? el("button", {
          class: `btn ${me.ready ? "" : "btn--primary"}`,
          type: "button",
          onClick: () => {
            socket.send("lobby.set_ready", { ready: !me.ready });
          },
        }, me.ready ? "Not ready" : "Ready up")
      : null;

    const startBtn = isHost
      ? el("button", {
          class: "btn btn--primary",
          type: "button",
          onClick: () => {
            if (audioCue) audioCue("start");
            socket.send("lobby.start", {});
          },
        }, "Start match")
      : null;

    const playerList = el("ul", { class: "player-list" },
      players.map((p) => {
        const disconnected = p.status === "disconnected";
        const rowCls = disconnected ? "player-row player-row--disconnected" : "player-row";
        const canKick = isHost && p.user_id !== currentUserId;
        return el("li", { class: rowCls },
          el("div", { class: "player-row__identity" },
            avatarBadge(p.display_name || p.username, p.avatar_color, "avatar--sm"),
            el("span", { class: "player-row__name" }, p.display_name || p.username),
            p.is_host ? el("span", { class: "badge badge--accent" }, "Host") : null,
          ),
          el("div", { class: "player-row__meta" },
            disconnected
              ? el("span", { class: "badge badge--warning" }, "Offline")
              : p.ready || p.is_host
                ? el("span", { class: "badge badge--success" }, "Ready")
                : el("span", { class: "badge" }, "Waiting"),
            canKick
              ? el("button", {
                  class: "btn btn--danger btn--sm",
                  type: "button",
                  onClick: () => socket.send("lobby.kick", { user_id: p.user_id }),
                }, "Kick")
              : null,
          ),
        );
      }),
    );

    const layout = el("div", { class: "lobby-layout" },
      el("div", { class: "lobby-main" },
        el("section", { class: "card" },
          el("h2", { class: "lobby-panel__title" }, "Choose a game"),
          picker,
        ),
        el("section", { class: "card" },
          el("h2", { class: "lobby-panel__title" }, "Match settings"),
          configForm,
        ),
        el("div", { class: "lobby-footer" }, startBtn, readyBtn),
      ),
      el("div", { class: "lobby-side" },
        el("section", { class: "card" },
          el("h2", { class: "lobby-panel__title" },
            el("span", null, "Players"),
            el("span", { class: "badge tabular-nums" }, `${players.length}`),
          ),
          playerList,
        ),
      ),
    );

    bodyEl.appendChild(layout);
  }

  function renderPlayingView() {
    const slug = snapshot.selected_game;
    const existingStage = bodyEl.querySelector(".game-stage");
    if (existingStage && mountedGame && mountedGame.slug === slug) {
      if (lastGameState) {
        mountedGame.update(lastGameState);
      }
      return;
    }

    unmountActiveGame();
    clear(bodyEl);

    const stageEl = el("section", { class: "game-stage", "aria-live": "polite" },
      el("div", { class: "loading-state" }, `Loading ${slug}...`),
    );

    const layout = isSolo
      ? stageEl
      : el("div", { class: "stage-layout" }, stageEl, scoreboard.panelEl);
    bodyEl.appendChild(layout);

    mountingSlug = slug;
    const ctx = {
      sendAction(type, payload = {}) {
        socket.send("game.action", { type, payload });
      },
      currentUser: user,
      isSpectator: false,
      roomMeta: snapshot,
      audioCue,
      serverNowMs: () => socket.serverNowMs(),
    };

    mountGame(stageEl, slug, ctx)
      .then((handle) => {
        if (mountingSlug !== slug) {
          handle.unmount();
          return;
        }
        mountedGame = handle;
        if (lastGameState) {
          mountedGame.update(lastGameState);
        }
      })
      .catch((err) => {
        clear(stageEl);
        stageEl.appendChild(el("div", { class: "error-banner" }, err?.message || "Failed to load game plugin."));
      });
  }

  function renderFinishedView() {
    unmountActiveGame();
    clear(bodyEl);

    const players = snapshot.players || [];
    const byId = new Map(players.map((p) => [p.user_id, p]));
    const isHost = Boolean(snapshot.host_id === currentUserId);
    const resultRows = Array.isArray(lastMatchFinished?.players)
      ? lastMatchFinished.players
      : Object.entries(snapshot.session_scores || {}).map(([id, score]) => ({
          user_id: id,
          score,
          rank: 0,
        }));

    const rowsSorted = [...resultRows].sort((a, b) => (b.score || 0) - (a.score || 0));

    const table = el("div", { class: "table-wrap" },
      el("table", { class: "data-table" },
        el("thead", null,
          el("tr", null,
            el("th", null, "Rank"),
            el("th", null, "Player"),
            el("th", null, "Score"),
          ),
        ),
        el("tbody", null,
          rowsSorted.map((row, idx) => {
            const p = byId.get(row.user_id) || {};
            const isSelf = row.user_id === currentUserId;
            return el("tr", { class: isSelf ? "data-table__row--self" : "" },
              el("td", { class: "tabular-nums" }, String(row.rank || idx + 1)),
              el("td", null,
                el("span", { class: "data-table__player" },
                  avatarBadge(p.display_name || p.username || "?", p.avatar_color, "avatar--sm"),
                  el("span", null, p.display_name || p.username || row.user_id),
                ),
              ),
              el("td", { class: "tabular-nums" }, String(row.score ?? 0)),
            );
          }),
        ),
      ),
    );

    const returnBtn = !isSolo && isHost
      ? el("button", {
          class: "btn btn--primary",
          type: "button",
          onClick: () => socket.send("lobby.return_to_lobby", {}),
        }, "Return to lobby")
      : null;

    const hubBtn = el("button", {
      class: "btn",
      type: "button",
      onClick: () => router.navigate("/"),
    }, "Back to games");

    const card = el("section", { class: "card finished-card" },
      el("h2", { class: "finished-card__title" }, "Match complete"),
      table,
      el("div", { class: "finished-card__actions" }, returnBtn, hubBtn),
    );

    bodyEl.appendChild(card);
  }

  function renderBody() {
    if (!snapshot) {
      clear(bodyEl);
      bodyEl.appendChild(el("div", { class: "loading-state" }, "Connecting to match..."));
      return;
    }
    if (snapshot.status === "lobby") {
      renderLobbyView();
    } else if (snapshot.status === "playing") {
      renderPlayingView();
    } else if (snapshot.status === "finished") {
      renderFinishedView();
    } else {
      renderLobbyView();
    }
  }

  renderBody();
  socket.connect();

  return () => {
    unmountActiveGame();
    socket.close();
    clear(containerEl);
  };
}
